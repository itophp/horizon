import { useContext, useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import { useSession } from "@/features/identity/auth";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ProtocolRuntimeContext } from "@/features/application-runtime/protocol/runtime-context";
import { observeAIResult } from "@/features/application-runtime/protocol/ai-feedback";

export type RuntimeProps = ComponentRendererProps;
const references = z.object({
  items: z.array(
    z.object({
      id: z.number(),
      code: z.string(),
      label: z.string(),
      active: z.boolean().optional(),
      weightBps: z.number().optional(),
    }),
  ),
});

export function useScopeKey() {
  const s = useSession();
  return JSON.stringify([
    s.tenantId,
    s.account.id,
    s.identityBindingId,
    s.authorizationVersion,
  ]);
}
export function useHR({ readOnly, emit, events }: RuntimeProps) {
  const s = useSession();
  const { t } = useTranslation("hr");
  const runtime = useContext(ProtocolRuntimeContext);
  const query = useQueryClient();
  const [busy, setBusy] = useState("");
  const [error, setError] = useState<unknown>();
  const current = useRef<AbortController | null>(null);
  const pending = useRef(new Map<string, { data: string; key: string }>());
  useEffect(() => () => current.current?.abort(), []);
  function can(event: string, permission: string) {
    return (
      !readOnly &&
      !!events?.includes(event) &&
      s.permissions.includes(permission)
    );
  }
  async function run(
    name: string,
    task: (signal: AbortSignal) => Promise<void>,
  ) {
    if (readOnly || current.current) return;
    const controller = new AbortController();
    current.current = controller;
    setBusy(name);
    setError(undefined);
    try {
      await task(controller.signal);
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause);
    } finally {
      if (!controller.signal.aborted) {
        setBusy("");
        current.current = null;
      }
    }
  }
  async function request<T extends z.ZodType>(
    event: string,
    input: Record<string, unknown>,
    schema: T,
    signal: AbortSignal,
    write = false,
  ): Promise<z.output<T>> {
    if (readOnly || signal.aborted || !events?.includes(event))
      throw new ApiError("forbidden", 403);
    let payload = input;
    if (write) {
      const data = JSON.stringify(input);
      const last = pending.current.get(event);
      const key = last?.data === data ? last.key : crypto.randomUUID();
      pending.current.set(event, { data, key });
      payload = { ...input, requestId: key };
    }
    let value: unknown, issue: unknown, invocation: string | undefined;
    await emit(event, payload, {
      ephemeral: true,
      signal,
      onResult: (result, ref) => {
        value = result;
        invocation = ref?.invocationId;
      },
      onError: (code, err) => {
        issue = err ?? new ApiError(code, 400);
      },
    });
    signal.throwIfAborted();
    if (issue) {
      if (
        issue instanceof ApiError &&
        issue.status >= 400 &&
        issue.status < 500
      )
        pending.current.delete(event);
      throw issue;
    }
    const result = schema.parse(value);
    if (write) {
      pending.current.delete(event);
      if (runtime)
        await query.invalidateQueries({
          queryKey: ["protocol-v3", runtime.identity],
          refetchType: "none",
        });
    }
    if (event === "extract" || event === "review" || event === "recognize")
      observeAIResult(invocation, "displayed");
    return result;
  }
  // The host admits one request per capability at a time. Two visible
  // selectors can request their existing labels together.
  const lookups = useRef(Promise.resolve());
  function directory(
    source:
      | "departments"
      | "accounts"
      | "assignments"
      | "job"
      | "grade"
      | "payer"
      | "indicator",
  ) {
    const catalog =
      source === "job" ||
      source === "grade" ||
      source === "payer" ||
      source === "indicator";
    const event = catalog ? source + "Options" : "options";
    const permission = catalog
      ? "hr." + source + ".options"
      : "hr.directory.options";
    return {
      permission,
      allowed: can(event, permission),
      source: "hr-" + source,
      load: (input: { search: string; ids: number[] }, signal: AbortSignal) => {
        const job = lookups.current.then(async () => {
          const data = await request(
            event,
            catalog ? input : { source, ...input },
            references,
            signal,
          );
          if (catalog && input.ids.length)
            for (const item of data.items)
              if (item.active === false)
                item.label = t("catalogPicker.inactive", { name: item.label });
          return { data };
        });
        lookups.current = job.then(
          () => undefined,
          () => undefined,
        );
        return job;
      },
    };
  }
  return {
    can,
    request,
    run,
    directory,
    busy,
    error,
    emit,
    clear: () => setError(undefined),
    accountId: s.account.id,
    ai: s.permissions.includes("assistant:use"),
    permissions: s.permissions,
  };
}
export type Actions = ReturnType<typeof useHR>;
