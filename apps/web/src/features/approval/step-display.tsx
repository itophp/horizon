import { useEffect, useEffectEvent, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import type { RuntimeProps } from "./runtime-actions";
import type { Values } from "./application-fields";
import type { Choices } from "./approver-choices";
import { modes } from "./design";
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

const recipient = z.object({ id: z.number(), label: z.string() });
const result = z.object({
  computedValues: z.record(z.string(), z.unknown()).optional(),
  requiredKeys: z.array(z.string()),
  applicantName: z.string(),
  branchName: z.string().optional(),
  routeIssue: z.string().optional(),
  routeIssueDetail: z.string().optional(),
  ccIssue: z.string().optional(),
  routeNodes: z.array(
    stepMeta.extend({
      mode: z.enum(modes),
      selector: z.string(),
      names: z.array(z.string()),
      issue: z.string().optional(),
      issueDetail: z.string().optional(),
    }),
  ),
  templateCc: z.array(recipient),
  additionalCc: z.array(recipient),
  approverNodes: z
    .array(
      z.object({
        nodeId: z.string(),
        name: z.string(),
        step: z.number(),
        mode: z.enum(["any", "all", "single"]),
      }),
    )
    .optional(),
  candidates: z
    .array(z.object({ id: z.number(), label: z.string(), code: z.string() }))
    .optional(),
});
type State = {
  request: Record<string, unknown>;
  context: string;
  fields: string;
  response?: z.infer<typeof result>;
  approverScopes?: Map<string, string>;
  ccScope?: string;
  error?: unknown;
};

// Runtime permits one in-flight invocation per action. Serialize searches
// and restored selections with rule evaluation, dropping cancelled requests.
function evaluator(emit: RuntimeProps["emit"]) {
  let tail = Promise.resolve();
  return (payload: unknown, signal: AbortSignal) => {
    const work = tail.then(async () => {
      signal.throwIfAborted();
      let raw: unknown;
      let failure: unknown;
      await emit("evaluate", payload, {
        ephemeral: true,
        signal,
        onResult: (value) => {
          raw = value;
        },
        onError: (_, error) => {
          failure = error ?? true;
        },
      });
      signal.throwIfAborted();
      if (failure) throw failure;
      return result.parse(raw);
    });
    tail = work.then(
      () => undefined,
      () => undefined,
    );
    return work;
  };
}

export function useRequirements(
  { emit }: RuntimeProps,
  current: { templateCode: string; version: number } | undefined,
  departmentId: number | undefined,
  values: Values,
  approverChoices: Choices,
  additionalCcAccountIds: number[],
  allowed: boolean,
) {
  const [state, setState] = useState<State>();
  const evaluate = useMemo(() => evaluator(emit), [emit]);
  const selection =
    current && departmentId && allowed
      ? {
          templateCode: current.templateCode,
          version: current.version,
          departmentId,
        }
      : undefined;
  const context = JSON.stringify(selection);
  const fields = JSON.stringify(values);
  const key = selection
    ? JSON.stringify({
        ...selection,
        ...(approverChoices.length ? { approverChoices } : {}),
        ...(additionalCcAccountIds.length ? { additionalCcAccountIds } : {}),
        values,
      })
    : "";
  // Returning to a previous input still requires a new evaluation.
  const request = useMemo<Record<string, unknown> | undefined>(
    () => (key ? JSON.parse(key) : undefined),
    [key],
  );
  const display = request && state?.context === context ? state : undefined;
  const routingPending = !!request && display?.fields !== fields;
  const delay = useEffectEvent(() => (routingPending ? 220 : 0));
  useEffect(() => {
    if (!request) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(async () => {
      try {
        const response = await evaluate(request, signal);
        if (signal.aborted) return;
        const scope = crypto.randomUUID();
        setState((previous) => {
          // A selection does not change who can be picked for the same
          // assignment and step. Discard scopes for steps that stop matching.
          const retained =
            previous?.context === context &&
            previous.response?.branchName === response.branchName
              ? previous
              : undefined;
          return {
            request,
            context,
            fields,
            response,
            ccScope: retained?.ccScope ?? scope,
            approverScopes: new Map(
              response.approverNodes?.map(({ nodeId }) => [
                nodeId,
                retained?.approverScopes?.get(nodeId) ?? scope,
              ]),
            ),
          };
        });
      } catch (error) {
        if (!signal.aborted) setState({ request, context, fields, error });
      }
    }, delay());
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [request, context, fields, evaluate]);
  const last = state?.request === request ? state : undefined;
  const route = display?.response;
  return {
    computedValues: last?.response?.computedValues,
    keys: route?.requiredKeys ?? [],
    nodes: route?.approverNodes ?? [],
    route:
      !last && route?.additionalCc.length
        ? {
            ...route,
            additionalCc: route.additionalCc.filter(
              ({ id }, index) => additionalCcAccountIds[index] === id,
            ),
          }
        : route,
    source: (target: { nodeId: string } | { searchCc: true }) => ({
      permission: "authenticated",
      // Keep the form contents out of Query keys.
      source: JSON.stringify([
        "approval",
        "searchCc" in target
          ? display?.ccScope
          : display?.approverScopes?.get(target.nodeId),
        target,
      ]),
      load: async (
        input: { search: string; ids: number[] },
        signal: AbortSignal,
      ) => {
        const response = await evaluate(
          { ...request, ...target, ...input },
          signal,
        );
        return {
          data: {
            items: result.shape.candidates.unwrap().parse(response.candidates),
          },
        };
      },
    }),
    pending: !!request && !last,
    routingPending,
    error: last?.error,
    unavailable: !!current && !allowed,
  };
}

export type Evaluation = ReturnType<typeof useRequirements>;
