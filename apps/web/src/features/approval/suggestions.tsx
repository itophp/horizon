import { useEffect, useRef, useState } from "react";
import { Check, Sparkles, X } from "lucide-react";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import { AIComposer } from "@/components/shared/ai-composer";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { InputGroupButton } from "@/components/ui/input-group";
import { ErrorBanner } from "@/features/identity/shared";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import {
  observeAIResult,
  sendAISignal,
} from "@/features/application-runtime/protocol/ai-feedback";
import { designSchema, type Design } from "./design";

const suggestion = z.object({
  design: designSchema,
  unresolved: z.array(z.string()).optional(),
});
type Preview = z.infer<typeof suggestion> & {
  invocationId?: string;
  original: string;
  scope: string;
};
export function Suggestions({
  design,
  emit,
  apply,
  disabled,
}: {
  design: Design;
  emit: ComponentRendererProps["emit"];
  apply: (next: Design) => void;
  disabled: boolean;
}) {
  const { t, i18n } = useTranslation("approval");
  const [text, setText] = useState("");
  const [target, setTarget] = useState("entire");
  const [busy, setBusy] = useState(false);
  const [preview, setPreview] = useState<Preview>();
  const [error, setError] = useState<unknown>();
  const pending = useRef<AbortController | null>(null);
  useEffect(() => () => pending.current?.abort(), []);
  const options = [
    { value: "entire", label: t("entire") },
    { value: "fields", label: t("fieldList") },
    ...design.branches.map(({ id }, i) => ({
      value: `branch:${id}`,
      label: t("path", { index: i + 1 }),
    })),
  ];
  const scope = options.some((o) => o.value === target) ? target : "entire";
  const branchId = scope.startsWith("branch:") ? scope.slice(7) : undefined;
  const original = JSON.stringify(design);
  const stale =
    preview && (preview.original !== original || preview.scope !== scope);
  const badInput = disabled || busy || !text.trim();
  async function generate() {
    if (badInput || pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setPreview(undefined);
    setError(undefined);
    try {
      await emit(
        "suggest",
        {
          sourceText: text.trim(),
          locale: i18n.language,
          design,
          branchId: branchId ?? "",
        },
        {
          ephemeral: true,
          signal: controller.signal,
          onError: (_, reason) => {
            if (!controller.signal.aborted) setError(reason ?? true);
          },
          onResult: (data, reference) => {
            if (controller.signal.aborted) return;
            const result = suggestion.safeParse(data);
            if (
              !result.success ||
              (branchId &&
                !result.data.design.branches.some((b) => b.id === branchId))
            ) {
              setError(true);
              return;
            }
            const invocationId = reference?.invocationId;
            setPreview({ ...result.data, original, scope, invocationId });
            observeAIResult(invocationId, "displayed");
          },
        },
      );
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause);
    } finally {
      pending.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  function accept() {
    if (disabled || stale || !preview) return;
    const next = preview.design;
    if (branchId) {
      const branch = next.branches.find((b) => b.id === branchId);
      if (!branch) return;
      apply({
        ...design,
        branches: design.branches.map((b) => (b.id === branchId ? branch : b)),
      });
    } else if (scope === "fields") {
      apply({ ...design, fields: next.fields });
    } else apply(next);
    if (preview.invocationId)
      sendAISignal({
        invocationId: preview.invocationId,
        signal: "applied",
        fields: [
          {
            field: branchId
              ? "branches"
              : scope === "fields"
                ? "fields"
                : "design",
            outcome: "manual",
          },
        ],
      });
    setPreview(undefined);
  }
  return (
    <div className="ai-form-assistant space-y-2">
      <AIComposer
        value={text}
        onChange={(value) => {
          setText(value);
          setPreview(undefined);
        }}
        label={t("source")}
        placeholder={t("example")}
        maxLength={2000}
        allowAttachments={false}
        onFileChange={() => {}}
        onSubmit={() => void generate()}
        submitDisabled={badInput}
        disabled={disabled || busy}
        busy={busy}
        hint={t("hint")}
        action={
          <>
            <ChoiceSelect
              aria-label={t("scope")}
              size="sm"
              disabled={disabled || busy}
              value={scope}
              options={options}
              onChange={(value) => {
                setTarget(value);
                setPreview(undefined);
              }}
            />
            <InputGroupButton
              type="button"
              variant="outline"
              className="ai-action"
              size="sm"
              disabled={badInput}
              onClick={() => void generate()}
            >
              <Sparkles />
              {t("generate")}
            </InputGroupButton>
          </>
        }
      />
      {busy && <p role="status">{t("busy")}</p>}
      {!!error && (
        <>
          <p role="alert">{t("aiFailed")}</p>
          {error instanceof Error && <ErrorBanner error={error} />}
        </>
      )}
      {stale && <p role="status">{t("stale")}</p>}
      {preview && !stale && (
        <div className="ai-form-suggestion space-y-2">
          {scope === "entire" && (
            <p className="font-medium">{preview.design.title}</p>
          )}
          {!branchId && (
            <p>
              {preview.design.fields
                .map((field) =>
                  [
                    field.label,
                    t(`fields.${field.type}`),
                    field.required ? t("required") : "",
                    field.type === "table"
                      ? field.children.map((column) => column.label).join(" / ")
                      : "",
                  ]
                    .filter(Boolean)
                    .join(" · "),
                )
                .join(" ｜ ")}
            </p>
          )}
          {scope !== "fields" &&
            preview.design.branches
              .filter((b) => !branchId || b.id === branchId)
              .map((b, i) => (
                <p key={b.id}>
                  {[
                    t("path", {
                      index: branchId
                        ? design.branches.findIndex(
                            (item) => item.id === branchId,
                          ) + 1
                        : i + 1,
                    }),
                    b.nodes
                      .map((n) =>
                        n.selector === "iam_role"
                          ? [
                              t("selectors.iam_role"),
                              t(`modes.${n.mode}`),
                            ].join(" · ")
                          : t(`selectors.${n.selector}`),
                      )
                      .join(" → "),
                    t("ccCount", { count: b.cc.length }),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              ))}
          {!!preview.unresolved?.length && (
            <div>
              <p>{t("unresolved")}</p>
              <ul className="list-disc ps-5">
                {preview.unresolved.map((message, index) => (
                  <li key={index}>{message}</li>
                ))}
              </ul>
            </div>
          )}
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              disabled={disabled}
              onClick={accept}
            >
              <Check />
              {t("apply")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => setPreview(undefined)}
            >
              <X />
              {t("ignore")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
