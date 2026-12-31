import { createContext, useContext, useEffect, useRef, useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  useBeforeUnload,
  useBlocker,
  UNSAFE_DataRouterContext,
} from "react-router";
import { toast } from "sonner";
import { X } from "lucide-react";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ErrorBanner } from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ProtocolRuntimeContext } from "@/features/application-runtime/protocol/runtime-context";
import {
  useWorkspaceActive,
  useWorkspaceDraft,
} from "@/features/application-runtime/workspace";
import type { RuleRecord } from "./api";
import { RuleDialog, RuleRow } from "./controls";
import { RangePicker, RulePreview, useRuleScope } from "./directory";
import { fieldSection, firstIssue, submission, updateRule } from "./draft";
import { newRule, type CheckinRule, type RuleSectionProps } from "./model";
import {
  PunchMethods,
  OvertimeSettings,
  CorrectionSettings,
  MoreSettings,
} from "./options";
import { RuleTime } from "./time";
import "./editor.css";

const Draft = createContext<RuleSectionProps | null>(null);
const receipt = z.object({
  id: z.number().positive(),
  revision: z.number().positive(),
});

export function RuleSection({ props }: ComponentRendererProps) {
  const form = useContext(Draft);
  const { t } = useTranslation("attendanceEditor");
  if (!form) return null;
  const { value, onChange, readOnly } = form;
  switch (props.section) {
    case "time":
      return (
        <section className="cr-card" data-rule-section="time">
          <h2>{t("ruleSettings")}</h2>
          <div data-rule-section="name">
            <RuleRow label={t("name")} required>
              <Input
                className="cr-name"
                aria-label={t("name")}
                placeholder={t("namePlaceholder")}
                readOnly={readOnly}
                value={value.groupname}
                onChange={(e) => onChange({ groupname: e.target.value })}
              />
            </RuleRow>
          </div>
          <div data-rule-section="range">
            <RuleRow label={t("range")} required help={t("help.range")}>
              <RangePicker
                title={t("range")}
                value={value.range}
                readOnly={readOnly}
                onChange={(range) => onChange({ range })}
              />
            </RuleRow>
          </div>
          <RuleTime {...form} />
        </section>
      );
    case "method":
      return <PunchMethods {...form} />;
    case "overtime":
      return <OvertimeSettings {...form} />;
    case "correction":
      return <CorrectionSettings {...form} />;
    case "more":
      return <MoreSettings {...form} />;
    default:
      return null;
  }
}
function ConfirmLeave({
  onCancel,
  onLeave,
}: {
  onCancel: () => void;
  onLeave: () => void;
}) {
  const { t } = useTranslation("attendanceEditor");
  return (
    <RuleDialog
      title={t("discardTitle")}
      open
      width={400}
      onClose={onCancel}
      onSave={onLeave}
      saveLabel={t("discard")}
    >
      {t("discardHint")}
    </RuleDialog>
  );
}
function RouteGuard({
  busy,
  shouldBlock,
}: {
  busy: boolean;
  shouldBlock: () => boolean;
}) {
  const blocker = useBlocker(shouldBlock);
  if (blocker.state !== "blocked" || busy) return null;
  return <ConfirmLeave onLeave={blocker.proceed} onCancel={blocker.reset} />;
}

export function RuleDraft(props: ComponentRendererProps) {
  const scope = useRuleScope();
  const active = useWorkspaceActive();
  const { t } = useTranslation("attendanceEditor");
  // The workspace caches recently visited routes. Release the form after a
  // confirmed departure so revisiting /new cannot restore a submitted draft.
  if (!active) return null;
  const mode = String(props.props.mode);
  const record = props.data as RuleRecord | undefined;
  if (mode !== "create" && !record?.config)
    return <p>{t(props.dataUnavailable ? "loadFailed" : "loading")}</p>;
  return (
    <Editor
      key={[
        scope,
        mode,
        record?.id,
        mode === "edit" ? "" : record?.revision,
      ].join("/")}
      {...props}
      mode={mode}
      record={record}
    />
  );
}
type EditorProps = ComponentRendererProps & {
  mode: string;
  record?: RuleRecord;
};
function Editor({
  mode,
  record,
  children,
  readOnly: preview,
  events,
  emit,
}: EditorProps) {
  const { t } = useTranslation();
  const session = useSession();
  const runtime = useContext(ProtocolRuntimeContext);
  const router = useContext(UNSAFE_DataRouterContext);
  const client = useQueryClient();
  const [initial] = useState(() => record);
  const form = useForm<{ config: CheckinRule }>({
    defaultValues: { config: initial?.config ?? newRule() },
  });
  const value = useWatch({ control: form.control, name: "config" });
  const dirty = form.formState.isDirty;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [message, setMessage] = useState("");
  const [confirm, setConfirm] = useState(false);
  const controller = useRef<AbortController | null>(null);
  const attempt = useRef<{ body: string; requestId: string } | null>(null);
  const exiting = useRef(false);
  const surface = useRef<HTMLDivElement>(null);
  const writable =
    !preview &&
    (mode === "create" || mode === "edit") &&
    !!events?.includes("save") &&
    session.permissions.includes("attendance.checkinRule.save");
  useWorkspaceDraft(dirty || busy);
  useBeforeUnload((event) => {
    if ((dirty || busy) && !exiting.current) {
      event.preventDefault();
      event.returnValue = true;
    }
  });
  useEffect(() => () => controller.current?.abort(), []);
  const change = (patch: Partial<CheckinRule>) => {
    if (!writable || controller.current) return;
    form.setValue("config", updateRule(form.getValues("config"), patch), {
      shouldDirty: true,
    });
    setMessage("");
    setError(undefined);
  };
  function back() {
    exiting.current = true;
    setConfirm(false);
    void emit("back");
  }
  function cancel() {
    if (busy || preview) return;
    if (dirty) setConfirm(true);
    else back();
  }
  function locate(section: string) {
    const area = surface.current?.querySelector(
      '[data-rule-section="' + section + '"]',
    );
    area?.scrollIntoView?.({ block: "center" });
    area
      ?.querySelector<HTMLElement>(
        "input:not([disabled]),button:not([disabled])",
      )
      ?.focus({ preventScroll: true });
  }
  async function save() {
    if (controller.current || !writable || exiting.current) return;
    setError(undefined);
    const config = submission(form.getValues("config"));
    const issue = firstIssue(config, t);
    if (issue) {
      setMessage(issue.message);
      locate(issue.section);
      return;
    }
    setMessage("");
    const input = {
      config,
      ...(initial && { id: initial.id, expectedRevision: initial.revision }),
    };
    const body = JSON.stringify(input);
    if (attempt.current?.body !== body)
      attempt.current = { body, requestId: crypto.randomUUID() };
    const request = new AbortController();
    controller.current = request;
    setBusy(true);
    try {
      let result: unknown, problem: unknown;
      await emit(
        "save",
        { ...input, requestId: attempt.current.requestId },
        {
          signal: request.signal,
          ephemeral: true,
          onResult: (data) => {
            result = data;
          },
          onError: (code, cause) => {
            problem = cause ?? new ApiError(code, 400);
          },
        },
      );
      request.signal.throwIfAborted();
      if (problem) throw problem;
      const ack = receipt.safeParse(result);
      if (
        !ack.success ||
        (initial &&
          (ack.data.id !== initial.id ||
            ack.data.revision !== initial.revision + 1))
      ) {
        setMessage(t("attendanceEditor:saveFailed"));
        return;
      }
      attempt.current = null;
      if (runtime) {
        const key = ["protocol-v3", runtime.identity];
        // A hidden workspace tab can keep its previous detail provider alive.
        // Replace the saved head only. Historical queries always keep their own revision.
        if (initial) {
          client.setQueriesData<RuleRecord>(
            {
              queryKey: key,
              predicate: (query) => {
                const input = query.meta?.runtimeInput as
                  { id?: number; revision?: number } | undefined;
                return (
                  query.meta?.runtimeProvider ===
                    "attendance.checkinRule.get" &&
                  input?.id === initial.id &&
                  input.revision === undefined
                );
              },
            },
            (current) =>
              current && current.revision <= ack.data.revision
                ? { ...ack.data, config }
                : current,
          );
        }
        await client.invalidateQueries({
          queryKey: key,
          refetchType: "none",
        });
      }
      request.signal.throwIfAborted();
      toast.success(t("attendanceEditor:status"));
      back();
    } catch (cause) {
      if (!request.signal.aborted) {
        if (
          cause instanceof ApiError &&
          cause.status >= 400 &&
          cause.status < 500
        )
          attempt.current = null;
        if (cause instanceof ApiError && cause.issue?.field)
          locate(fieldSection(cause.issue.field));
        setError(cause);
      }
    } finally {
      if (!request.signal.aborted) {
        setBusy(false);
        controller.current = null;
      }
    }
  }
  const section = {
    value,
    onChange: change,
    readOnly: !writable || busy,
    timezoneLocked: !!initial,
  };
  const content = (
    <RulePreview.Provider value={preview}>
      <Draft.Provider value={section}>{children}</Draft.Provider>
    </RulePreview.Provider>
  );
  const title = t("attendanceEditor:" + mode);
  if (preview)
    return (
      <div className="cr-inline-preview">
        <h1>{title}</h1>
        {content}
      </div>
    );
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) cancel();
      }}
    >
      <DialogContent
        className="cr-editor"
        ref={surface}
        showCloseButton={false}
        showOverlay={false}
        aria-describedby={undefined}
      >
        <header className="cr-top">
          <Button
            className="cr-btn"
            type="button"
            variant="outline"
            disabled={busy}
            onClick={cancel}
          >
            <X />
            {t(writable ? "attendanceEditor:cancel" : "attendanceEditor:close")}
          </Button>
          <DialogTitle>{title}</DialogTitle>
        </header>
        <div className="cr-scroll">
          <div className="cr-main">{content}</div>
        </div>
        <footer className="cr-bottom">
          {message && (
            <div role="alert" className="cr-error">
              {message}
            </div>
          )}
          {!!error && <ErrorBanner error={error} />}
          {writable && (
            <Button
              type="button"
              className="cr-primary"
              disabled={busy}
              onClick={() => void save()}
            >
              {t("attendanceEditor:saveRule")}
            </Button>
          )}
        </footer>
        {confirm && (
          <ConfirmLeave onCancel={() => setConfirm(false)} onLeave={back} />
        )}
        {router && (
          <RouteGuard
            busy={busy}
            shouldBlock={() => !exiting.current && (busy || dirty)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
