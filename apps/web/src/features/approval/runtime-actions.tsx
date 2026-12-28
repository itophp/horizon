import { useQueryClient } from "@tanstack/react-query";
import { ProtocolRuntimeContext } from "@/features/application-runtime/protocol/runtime-context";
import { useContext, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Sparkles } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner } from "@/features/identity/shared";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { observeAIResult } from "@/features/application-runtime/protocol/ai-feedback";

export type RuntimeProps = ComponentRendererProps;
export function useWorkspaceKey(props: RuntimeProps) {
  const s = useSession();
  return JSON.stringify([
    s.tenantId,
    s.account.id,
    s.identityBindingId,
    s.authorizationVersion,
    props.readOnly,
  ]);
}

// Ephemeral commands skip the Runtime's normal query invalidation. Other
// approval routes must read fresh data when the user returns to them.
export function useInvalidateApprovalPages() {
  const client = useQueryClient();
  const runtime = useContext(ProtocolRuntimeContext);
  return () => {
    if (!runtime) return;
    const { identity, application } = runtime;
    void client.invalidateQueries({
      queryKey: ["protocol-v3", identity, application.id, application.version],
      refetchType: "none",
    });
  };
}

// Keep approval data out of the global action history. One outstanding command per panel.
export function useActions({ events, emit, readOnly }: RuntimeProps) {
  const session = useSession();
  const invalidate = useInvalidateApprovalPages();
  const can = (event: string, permission: string, ai = false) =>
    !readOnly &&
    !!events?.includes(event) &&
    session.permissions.includes(permission) &&
    (!ai || session.permissions.includes("assistant:use"));
  const [busy, setBusy] = useState("");
  const [error, setError] = useState<unknown>();
  const controller = useRef<AbortController | null>(null);
  const keys = useRef(new Map<string, { intent: string; id: string }>());
  useEffect(() => () => controller.current?.abort(), []);
  async function run(
    event: string,
    task: (signal: AbortSignal) => Promise<void>,
  ) {
    if (readOnly || controller.current) return;
    const c = new AbortController();
    controller.current = c;
    setBusy(event);
    setError(undefined);
    try {
      await task(c.signal);
    } catch (e) {
      if (!c.signal.aborted) setError(e);
    } finally {
      if (!c.signal.aborted) {
        controller.current = null;
        setBusy("");
      }
    }
  }
  async function request<S extends z.ZodType>(
    event: string,
    payload: Record<string, unknown>,
    schema: S,
    signal: AbortSignal,
    write = false,
  ): Promise<z.output<S>> {
    if (readOnly || signal.aborted || !events?.includes(event))
      throw new Error();
    let value: unknown, reason: unknown, invocationId: string | undefined;
    if (write) {
      const intent = JSON.stringify(payload);
      let key = keys.current.get(event);
      if (!key || key.intent !== intent) {
        key = { intent, id: crypto.randomUUID() };
        keys.current.set(event, key);
      }
      payload = { ...payload, requestId: key.id };
    }
    await emit(event, payload, {
      ephemeral: true,
      signal,
      onResult: (raw, ref) => {
        value = raw;
        invocationId = ref?.invocationId;
      },
      onError: (_, e) => {
        reason = e ?? true;
      },
    });
    if (signal.aborted || reason) throw reason ?? new Error();
    const result = schema.parse(value);
    if (write) {
      keys.current.delete(event);
      if (event === "submit" || event === "refresh" || event === "save")
        invalidate();
    }
    if (["describe", "summarize", "explain", "suggest"].includes(event))
      observeAIResult(invocationId, "displayed");
    return result;
  }
  return {
    can,
    run,
    request,
    busy,
    error,
    clearError: () => setError(undefined),
  };
}
export function ActionError({ error }: { error: unknown }) {
  const { t } = useTranslation("approval");
  if (!error) return null;
  return error instanceof z.ZodError || error === true ? (
    <p role="alert">{t("invalid")}</p>
  ) : (
    <ErrorBanner error={error} />
  );
}

const explanation = z.object({
  text: z.string(),
  evidence: z.array(z.string()).optional(),
});
export function Explanation({
  runtime,
  event,
  permission,
  payload,
}: {
  runtime: RuntimeProps;
  event: "describe" | "explain" | "summarize";
  permission: string;
  payload: Record<string, unknown>;
}) {
  const { t, i18n } = useTranslation("approval");
  const { can, busy, run, request, error } = useActions(runtime);
  const [result, setResult] = useState<z.infer<typeof explanation>>();
  if (!can(event, permission, true)) return null;
  return (
    <div className="space-y-2">
      <Button
        size="sm"
        variant="outline"
        type="button"
        disabled={!!busy}
        onClick={() =>
          void run(event, async (signal) => {
            setResult(
              await request(
                event,
                { ...payload, locale: i18n.language },
                explanation,
                signal,
              ),
            );
          })
        }
      >
        <Sparkles />
        {t(busy ? "busy" : event)}
      </Button>
      {result && (
        <div className="whitespace-pre-wrap rounded-lg bg-muted/40 p-3 text-sm">
          {result.text}
          {!!result.evidence?.length && (
            <ul className="mt-2 flex flex-wrap gap-2 text-xs">
              {result.evidence.map((item, i) => {
                const step = /^nodes\[(\d+)\]$/.exec(item);
                if (!step && item !== "status") return null;
                return (
                  <li key={i}>
                    <a
                      className="text-primary underline underline-offset-2"
                      href={
                        step ? "#approval-step-" + step[1] : "#approval-status"
                      }
                    >
                      {step
                        ? t("step", { index: Number(step[1]) + 1 })
                        : t("requestStatus")}
                    </a>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}
      {!!error && (
        <p role="alert" className="text-sm text-muted-foreground">
          {t("aiFailed")}
        </p>
      )}
    </div>
  );
}
