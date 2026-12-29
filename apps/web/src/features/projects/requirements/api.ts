import { useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import {
  documentSchema,
  emptyDocument,
  type RequirementDocument,
} from "./model";

const planSchema = z.object({ id: z.number(), title: z.string() });
export type Plan = z.infer<typeof planSchema>;
const plans = z.object({ items: z.array(planSchema) });
const decode = (value: string) => documentSchema.parse(JSON.parse(value));
const workspaceSchema = z
  .object({
    revision: z.number(),
    document: z.string(),
    baselines: z.array(
      z.object({
        id: z.number(),
        revision: z.number(),
        confirmedBy: z.number(),
        confirmedAt: z.string(),
        document: z.string().transform(decode),
      }),
    ),
  })
  .transform((s) => ({
    ...s,
    document: s.revision === 0 ? emptyDocument() : decode(s.document),
  }));
export type Workspace = z.infer<typeof workspaceSchema>;
type Context = { emit: ComponentRendererProps["emit"]; scope: string };
type Operation = {
  action: "save" | "confirm";
  revision: number;
  planId: number;
  document: RequirementDocument;
};

export async function invoke(
  emit: Context["emit"],
  event: string,
  input: object,
  signal?: AbortSignal,
) {
  // StrictMode can cancel and resubscribe before Runtime releases its per-action lock.
  if (signal) {
    await Promise.resolve();
    signal.throwIfAborted();
  }
  let output: unknown;
  let failure = new ApiError("unavailable", 503);
  const ok = await emit(event, input, {
    ephemeral: true,
    signal,
    onResult: (data) => {
      output = data;
    },
    onError: (code, cause) => {
      failure = cause ?? new ApiError(code, 400);
    },
  });
  if (!ok) throw failure;
  return output;
}
const privateQuery = {
  gcTime: 0,
  retry: false,
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
} as const;
export function usePlans({ emit, scope }: Context, query: string) {
  return useQuery({
    ...privateQuery,
    queryKey: ["requirements", scope, "plans", query],
    queryFn: async ({ signal }) =>
      plans.parse(await invoke(emit, "plans", { query }, signal)).items,
  });
}
const key = (scope: string, id: number | undefined) => [
  "requirements",
  scope,
  "document",
  id,
];
export function useWorkspace({ scope, emit }: Context, planId?: number) {
  return useQuery({
    ...privateQuery,
    enabled: planId !== undefined,
    queryKey: key(scope, planId),
    queryFn: async ({ signal }) =>
      workspaceSchema.parse(await invoke(emit, "load", { planId }, signal)),
  });
}

export function useWrite(
  { scope, emit }: Context,
  onSaved: (operation: Operation, revision: number) => void,
) {
  const client = useQueryClient();
  const previous = useRef<{ input: string; operationKey: string } | undefined>(
    undefined,
  );
  return useMutation({
    retry: false,
    gcTime: 0,
    mutationFn: async ({ action, planId, revision, document }: Operation) => {
      const input = {
        planId,
        expectedRevision: revision,
        ...(action === "save" ? { document: JSON.stringify(document) } : {}),
      };
      const encoded = JSON.stringify(input);
      if (previous.current?.input !== encoded)
        previous.current = {
          input: encoded,
          operationKey: crypto.randomUUID(),
        };
      const response = await invoke(emit, action, {
        ...input,
        operationKey: previous.current.operationKey,
      });
      return z.object({ revision: z.number() }).parse(response);
    },
    onSuccess: async ({ revision }, op) => {
      previous.current = undefined;
      const queryKey = key(scope, op.planId);
      if (op.action === "save") {
        client.setQueryData<Workspace>(
          queryKey,
          (old) => old && { ...old, revision, document: op.document },
        );
        onSaved(op, revision);
      } else await client.invalidateQueries({ queryKey });
    },
    onError: async (error, op) => {
      if (error instanceof ApiError && error.code === "conflict")
        await client.invalidateQueries({ queryKey: key(scope, op.planId) });
    },
  });
}
