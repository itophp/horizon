import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import type { RuntimeProps } from "./runtime-actions";
import type { Values } from "./application-fields";
export const stepMeta = z.object({
  name: z.string().optional(),
  nodeId: z.string().optional(),
  conditional: z.boolean().optional(),
  part: z.number().optional(),
  parts: z.number().optional(),
});
export function StepTitle({
  step,
  index,
}: {
  step?: z.infer<typeof stepMeta>;
  index: number;
}) {
  const { t } = useTranslation("approval");
  return (
    <span className="break-words">
      {step?.name?.trim() || t("step", { index: index + 1 })}
      {!!step?.part && t("rule.part", { part: step.part, parts: step.parts })}
      {step?.conditional && (
        <span className="ms-2 rounded-md bg-primary/10 px-1.5 py-0.5 text-xs text-primary">
          {t("rule.matched")}
        </span>
      )}
    </span>
  );
}

const result = z.object({ requiredKeys: z.array(z.string()) });
type State = { key: string; keys: string[]; error?: unknown };
export function useRequirements(
  { emit }: RuntimeProps,
  current:
    | { conditional?: boolean; templateCode: string; version: number }
    | undefined,
  departmentId: number | undefined,
  values: Values,
  allowed: boolean,
) {
  const [state, setState] = useState<State>();
  const key =
    current?.conditional && departmentId && allowed
      ? JSON.stringify({
          templateCode: current.templateCode,
          version: current.version,
          departmentId,
          values,
        })
      : "";
  useEffect(() => {
    if (!key) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(async () => {
      let raw: unknown;
      let failure: unknown;
      try {
        await emit("evaluate", JSON.parse(key), {
          ephemeral: true,
          signal,
          onResult: (v) => {
            raw = v;
          },
          onError: (_, e) => {
            failure = e ?? true;
          },
        });
        if (signal.aborted) return;
        if (failure) throw failure;
        setState({ key, keys: result.parse(raw).requiredKeys });
      } catch (error) {
        if (!signal.aborted) setState({ key, keys: [], error });
      }
    }, 220);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [key, emit]);
  const last = key && state?.key === key ? state : undefined;
  return {
    keys: last?.keys ?? [],
    pending: !!key && !last,
    error: last?.error,
    unavailable: !!current?.conditional && !allowed,
  };
}
