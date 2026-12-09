import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Check, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { EditorDialog, ErrorBanner } from "./shared";

export function useSubaccountSubmit(onSuccess: () => void) {
  const [error, setError] = useState<unknown>(null);
  const controller = useRef<AbortController | null>(null);
  const attempt = useRef<{ payload: string; key: string } | null>(null);
  const submitting = useRef(false);
  useEffect(() => {
    const operation = new AbortController();
    controller.current = operation;
    return () => operation.abort();
  }, []);

  const submit = async (
    payload: unknown,
    send: (key: string, signal: AbortSignal) => Promise<unknown>,
  ) => {
    const signal = controller.current?.signal;
    if (!signal || signal.aborted || submitting.current) return;
    submitting.current = true;
    setError(null);
    try {
      const encoded = new TextEncoder().encode(JSON.stringify(payload));
      const digest = new Uint8Array(
        await crypto.subtle.digest("SHA-256", encoded),
      );
      const fingerprint = digest.join(",");
      if (attempt.current?.payload !== fingerprint) {
        attempt.current = { payload: fingerprint, key: crypto.randomUUID() };
      }
      if (signal.aborted) return;
      await send(attempt.current.key, signal);
      if (!signal.aborted) onSuccess();
    } catch (cause) {
      if (!signal.aborted) setError(cause);
    } finally {
      submitting.current = false;
    }
  };
  return { error, submit };
}

export function SubaccountFormFooter({
  busy,
  close,
}: {
  busy: boolean;
  close: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="form-actions">
      <Button type="button" variant="outline" disabled={busy} onClick={close}>
        <X /> {t("common:actions.cancel")}
      </Button>
      <Button type="submit" disabled={busy}>
        <Check /> {t("common:actions.save")}
      </Button>
    </div>
  );
}

export function SubaccountFormDialog({
  title,
  description,
  busy,
  error,
  onClose,
  children,
}: {
  title: string;
  description: string;
  busy: boolean;
  error: unknown;
  onClose: () => void;
  children: ReactNode;
}) {
  return (
    <EditorDialog
      open
      title={title}
      description={description}
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
    >
      {!!error && <ErrorBanner error={error} />}
      {children}
    </EditorDialog>
  );
}
