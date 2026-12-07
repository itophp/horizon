import { FieldError } from "@/components/ui/field";
import { useRef, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ApiError } from "@/api/client/request";
import { errorText } from "@/features/identity/shared";
import type { ComponentRendererProps } from "./component-registry";

export function FileReviewForm({
  props,
  children,
  readOnly,
  emit,
}: ComponentRendererProps) {
  const { t, i18n } = useTranslation();
  const [file, setFile] = useState<File>();
  const [busy, setBusy] = useState(false);
  const [reviewed, setReviewed] = useState<{
    content: string;
    format: string;
  }>();
  const [error, setError] = useState<unknown>();
  const operationKey = useRef<string | null>(null);
  const pending = useRef(false);
  if (readOnly) return null;

  async function review() {
    if (!file || pending.current) return;
    setReviewed(undefined);
    setError(undefined);
    const format = file.name.split(".").pop()?.toLowerCase() ?? "";
    if (!(props.formats as string[]).includes(format)) {
      setError(
        new ApiError("invalid", 400, {
          reason: "enum",
          field: "format",
          constraint: (props.formats as string[]).join(", "),
        }),
      );
      return;
    }
    if (file.size > Number(props.maxBytes)) {
      setError(
        new ApiError("invalid", 400, {
          reason: "maxBytes",
          field: "file",
          constraint: String(props.maxBytes),
        }),
      );
      return;
    }
    pending.current = true;
    setBusy(true);
    try {
      const content = await file.text().catch(() => {
        throw new ApiError("file_read_failed", 0);
      });
      if (
        (await emit("review", { content, format }, { ephemeral: true })) ===
        true
      )
        setReviewed({ content, format });
    } catch (cause) {
      setError(cause);
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!reviewed || props.reviewAccepted !== true || pending.current) return;
    const reason = String(
      new FormData(event.currentTarget).get("reason") ?? "",
    ).trim();
    if (reason.length < 5) {
      setError(
        new ApiError("invalid", 400, {
          reason: "minLength",
          field: "reason",
          constraint: "5",
        }),
      );
      return;
    }
    pending.current = true;
    setBusy(true);
    setError(undefined);
    operationKey.current ??= crypto.randomUUID();
    try {
      if (
        (await emit(
          "submit",
          { ...reviewed, reason, operationKey: operationKey.current },
          { ephemeral: true },
        )) === true
      )
        await emit("success");
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  const detail = error instanceof ApiError ? error.issue : undefined;
  const messageKey =
    detail?.reason === "minLength"
      ? props.invalidReasonKey
      : detail?.reason === "maxBytes"
        ? props.invalidFileKey
        : undefined;
  const message =
    error === undefined
      ? undefined
      : typeof messageKey === "string" && i18n.exists(messageKey)
        ? t(messageKey, {
            field: detail?.field,
            constraint: detail?.constraint,
          })
        : errorText(error, t);
  return (
    <form className="admin-form" onSubmit={(event) => void submit(event)}>
      <label>
        <span>{t(String(props.fileKey))}</span>
        <Input
          type="file"
          accept={(props.formats as string[]).map((ext) => "." + ext).join(",")}
          disabled={busy}
          onChange={(event) => {
            setFile(event.target.files?.[0]);
            setReviewed(undefined);
            setError(undefined);
            operationKey.current = null;
          }}
        />
      </label>
      <Button
        type="button"
        variant="outline"
        disabled={!file || busy}
        onClick={() => void review()}
      >
        {t(String(props.reviewKey))}
      </Button>
      {reviewed && children}
      <label>
        <span>{t(String(props.reasonKey))}</span>
        <Input
          name="reason"
          required
          minLength={5}
          maxLength={500}
          disabled={busy}
          onChange={() => {
            operationKey.current = null;
          }}
        />
      </label>
      {error !== undefined && (
        <FieldError className="field-error">{message}</FieldError>
      )}
      <div className="form-actions">
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() => void emit("cancel")}
        >
          {t(String(props.cancelKey))}
        </Button>
        <Button
          type="submit"
          disabled={!reviewed || props.reviewAccepted !== true || busy}
        >
          {t(String(props.submitKey))}
        </Button>
      </div>
    </form>
  );
}
