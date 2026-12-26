import { useEffect, useEffectEvent, useRef, useState } from "react";
import { useInvalidateApprovalPages } from "./runtime-actions";
import { z } from "zod";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import {
  blankDesign,
  designSchema,
  publicationIssues,
  type Design,
} from "./design";

const draft = z.object({ design: designSchema, revision: z.number() });
const saved = z.object({ templateCode: z.string(), revision: z.number() });
const publication = z.object({
  templateCode: z.string().optional(),
  revision: z.number().optional(),
  version: z.number().optional(),
  targets: z
    .array(
      z.object({
        status: z.enum(["active", "failed", "unknown"]),
        organizationId: z.number().optional(),
        reason: z.string().optional(),
        channelError: z
          .object({
            stage: z.enum([
              "getToken",
              "createTemplate",
              "updateTemplate",
              "getTemplate",
            ]),
            code: z.int(),
          })
          .optional(),
      }),
    )
    .min(1),
});
type Notice = {
  targets?: z.infer<typeof publication>["targets"];
  key: "saved" | "failed" | "unknown" | "active" | "invalid";
  revision?: number;
  version?: number;
};
type Event = "create" | "update" | "get" | "publish";

export function useTemplateEvents(
  { events, emit, readOnly }: ComponentRendererProps,
  reset: (design: Design) => void,
  initialCode?: string,
) {
  const invalidate = useInvalidateApprovalPages();
  const can = (action: string) => !readOnly && !!events?.includes(action);
  const [record, setRecord] = useState<z.infer<typeof saved>>();
  const [notice, setNotice] = useState<Notice>();
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [showPublishIssues, setShowPublishIssues] = useState(false);
  const attempt = useRef<{ payload: string; id: string } | null>(null);
  const pending = useRef<AbortController | null>(null);
  const openInitial = useEffectEvent(
    (templateCode: string) => void run("get", { templateCode }),
  );
  useEffect(() => {
    // Let StrictMode tear down its first mount before reserving the Runtime
    // action. A cancelled in-flight get would block the next mount's read.
    let active = true;
    if (initialCode)
      queueMicrotask(() => {
        if (active) openInitial(initialCode);
      });
    return () => {
      active = false;
      pending.current?.abort();
      pending.current = null;
    };
  }, [initialCode]);
  function clear() {
    setShowPublishIssues(false);
    setRecord(undefined);
    setNotice(undefined);
    setError(undefined);
    attempt.current = null;
  }
  async function run(event: Event, payload: Record<string, unknown>) {
    if (!can(event) || pending.current) return;
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setShowPublishIssues(false);
    setError(undefined);
    setNotice(undefined);
    if (event !== "get") {
      const key = JSON.stringify([event, payload]);
      if (attempt.current?.payload !== key)
        attempt.current = { payload: key, id: crypto.randomUUID() };
      payload.requestId = attempt.current.id;
    }
    let refresh = false;
    try {
      const succeeded = await emit(event, payload, {
        ephemeral: true,
        signal: controller.signal,
        onError: (_, reason) => {
          if (!controller.signal.aborted) setError(reason ?? true);
        },
        onResult: (data) => {
          if (controller.signal.aborted) return;
          if (event === "get") {
            const result = draft.parse(data);
            if (result.design.templateCode !== payload.templateCode)
              throw new Error("runtime_context_invalid");
            clear();
            setRecord({
              templateCode: result.design.templateCode,
              revision: result.revision,
            });
            reset(result.design);
          } else if (event === "publish") {
            const { targets, version, templateCode, revision } =
              publication.parse(data);
            if (templateCode && revision) {
              setRecord({ templateCode, revision });
              reset({ ...designSchema.parse(payload.design), templateCode });
              refresh = true;
            }
            const detail = targets.filter(
              (target) => target.organizationId !== undefined,
            );
            if (targets.some((item) => item.status === "unknown"))
              setNotice({ key: "unknown", targets: detail });
            else if (targets.some((item) => item.status === "failed"))
              setNotice({ key: "failed", targets: detail });
            else if (version) setNotice({ key: "active", version });
            else setNotice({ key: "invalid" });
          } else {
            const result = saved.parse(data);
            setRecord(result);
            reset({
              ...designSchema.parse(payload.design),
              templateCode: result.templateCode,
            });
            setNotice({ key: "saved", revision: result.revision });
            attempt.current = null;
            refresh = true;
          }
        },
      });
      if (event === "get" && succeeded === false && !controller.signal.aborted)
        setError((reason: unknown) => reason ?? true);
      if (refresh && !controller.signal.aborted) {
        invalidate();
        if (can("refresh")) await emit("refresh");
      }
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause);
    } finally {
      if (pending.current === controller) pending.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  const saveAction = record ? "update" : "create";
  return {
    can,
    record,
    notice,
    showPublishIssues,
    error,
    busy,
    saveAction,
    open: (templateCode: string) => void run("get", { templateCode }),
    start: () => {
      clear();
      reset(blankDesign());
    },
    submit: (design: Design, publish: boolean) => {
      if (publish && publicationIssues(design).length) {
        setError(undefined);
        setNotice(undefined);
        setShowPublishIssues(true);
        return;
      }
      void run(publish ? "publish" : saveAction, {
        design,
        ...(record ? { expectedRevision: record.revision } : {}),
      });
    },
  };
}
