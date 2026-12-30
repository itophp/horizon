import { useState } from "react";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { AssignmentDiff, ApprovalPreview } from "./lifecycle-preview";
import { useTranslation } from "react-i18next";
import {
  CheckCircle2,
  ChevronRight,
  ClipboardCheck,
  Download,
  FileSearch,
  FileText,
  Send,
  XCircle,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Alert } from "@/components/ui/alert";
import { EntityAvatar } from "@/components/shared/controls";
import { EditorDialog, ShortDate } from "@/features/identity/shared";
import { downloadContent } from "@/features/governance/shared";
import {
  taskKeys,
  type Employee,
  type Change,
  type Decision,
} from "./lifecycle-contract";
import type { Actions } from "./runtime";
import { Departure } from "./departure";

function Certificate({ record, change }: { record: Employee; change: Change }) {
  const [open, setOpen] = useState(false);
  const { t } = useTranslation("hr");
  const body = t("lifecycle.certificateBody", {
    name: record.name,
    start: record.actualDate,
    end: change.effectiveDate,
    job: change.before.job,
  });
  return (
    <>
      <Button type="button" variant="outline" onClick={() => setOpen(true)}>
        <FileText />
        {t("lifecycle.certificate")}
      </Button>
      <EditorDialog
        open={open}
        title={t("lifecycle.certificate")}
        description={t("lifecycle.certificateHelp")}
        onOpenChange={setOpen}
      >
        <p className="whitespace-pre-wrap wrap-anywhere">{body}</p>
        <Button
          type="button"
          onClick={() =>
            downloadContent(
              t("lifecycle.certificate") + ".txt",
              "\ufeff" + body,
              "text/plain;charset=utf-8",
            )
          }
        >
          <Download />
          {t("lifecycle.download")}
        </Button>
      </EditorDialog>
    </>
  );
}

export function ChangeDetails({
  change,
  record,
  api,
  open,
  readOnly,
  focused,
}: {
  change: Change;
  record: Employee;
  api: Actions;
  open: (decision: Decision) => void;
  readOnly: boolean;
  focused: boolean;
}) {
  const { t } = useTranslation("hr");
  const { status, kind, details, approval, tasks } = change;
  const editable = ["draft", "preview", "returned", "failed"].includes(status);
  const stale = change.stale && status !== "applied" && status !== "cancelled";
  const cancellable =
    editable || (stale && status === "ready") || change.recoverable;
  const taskStage = status === "ready" || status === "applied";
  const due = change.effectiveDate <= record.today;
  const mayPreview =
    editable &&
    api.can("preview", "hr.lifecycle.preview") &&
    api.can("options", "hr.directory.options");
  const maySubmit =
    status === "preview" &&
    approval.applicantId === api.accountId &&
    approval.previewId &&
    api.can("submit", "hr.lifecycle.submit");
  const outstanding = Object.values(change.tasks).filter(
    (task) => !task.result,
  ).length;
  const hasWork =
    status !== "cancelled" && (status !== "applied" || outstanding > 0);
  return (
    <Collapsible
      defaultOpen={hasWork || focused}
      className="grid min-w-0 gap-3 py-3"
    >
      <CollapsibleTrigger className="group flex min-w-0 flex-wrap items-center gap-3 text-start">
        <ChevronRight className="size-4 group-aria-expanded:rotate-90" />
        <span className="font-medium">{t("roster.kinds." + kind)}</span>
        <Badge variant="secondary">{t("roster.steps." + status)}</Badge>
        <span className="text-muted-foreground">
          {t("lifecycle.effectOn", { date: change.effectiveDate })}
        </span>
        {taskStage && outstanding > 0 && (
          <Badge variant="outline">
            {t("lifecycle.unfinished", { total: outstanding })}
          </Badge>
        )}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="grid min-w-0 gap-4">
          {(details.type || details.reason) && (
            <p className="whitespace-pre-wrap wrap-anywhere">
              {[details.type, details.reason].filter(Boolean).join(" · ")}
            </p>
          )}
          {kind === "transfer" && <AssignmentDiff change={change} />}
          {kind === "departure" && details.lastWorkingDay && (
            <p>
              {t("departure.lastWorkingDay")}{" "}
              <time dateTime={details.lastWorkingDay}>
                {details.lastWorkingDay}
              </time>
            </p>
          )}
          {approval.nodes?.length || approval.instanceId ? (
            <ApprovalPreview api={api} approval={approval} />
          ) : null}
          {stale && (
            <Alert variant="destructive">{t("lifecycle.outdated")}</Alert>
          )}
          {change.recoverable && (
            <p className="text-muted-foreground">
              {t("lifecycle.advice.recoverable")}
            </p>
          )}
          {!change.recoverable &&
            !stale &&
            ["unknown", "unverified", "returned", "failed"].includes(
              status,
            ) && (
              <p className="text-muted-foreground">
                {t("lifecycle.advice." + status)}
              </p>
            )}
          {!stale && status === "ready" && !due && (
            <p className="text-muted-foreground">
              {t("lifecycle.future", { date: change.effectiveDate })}
            </p>
          )}
          {kind === "departure" && taskStage && (
            <Departure api={api} change={change} record={record} />
          )}
          <div className="flex flex-wrap items-center gap-2 empty:hidden">
            {mayPreview && (
              <Button
                type="button"
                variant={maySubmit ? "outline" : "default"}
                disabled={!!api.busy || stale}
                onClick={() => open({ event: "preview", change })}
              >
                <FileSearch />
                {t("preview")}
              </Button>
            )}
            {maySubmit && (
              <Button
                type="button"
                disabled={!!api.busy || stale}
                onClick={() => open({ event: "submit", change })}
              >
                <Send />
                {t("lifecycle.action.submit")}
              </Button>
            )}
            {kind !== "departure" &&
              status === "ready" &&
              api.can("apply", "hr.lifecycle.apply") && (
                <Button
                  type="button"
                  disabled={!!api.busy || !due || stale}
                  onClick={() => open({ event: "apply", change })}
                >
                  <CheckCircle2 />
                  {t("lifecycle.action.apply")}
                </Button>
              )}
            {cancellable && api.can("cancelChange", "hr.lifecycle.cancel") && (
              <Button
                variant="ghost"
                type="button"
                disabled={!!api.busy}
                onClick={() => open({ event: "cancelChange", change })}
              >
                <XCircle />
                {t("lifecycle.action.cancelChange")}
              </Button>
            )}
            {!readOnly && status === "applied" && kind === "departure" && (
              <Certificate record={record} change={change} />
            )}
          </div>
          {taskStage && Object.keys(tasks).length > 0 && (
            <section className="grid gap-2">
              <h3 className="font-medium">{t("lifecycle.taskHeading")}</h3>
              <p className="text-muted-foreground">
                {t(
                  kind === "departure"
                    ? "departure.handoverHint"
                    : "lifecycle.manual",
                )}
              </p>
              <ul className="divide-y">
                {taskKeys.map((key) => {
                  const task = tasks[key];
                  if (!task || (key === "wecom" && change.wecom)) return null;
                  return (
                    <li
                      className="flex flex-wrap items-center justify-between gap-3 py-2"
                      key={key}
                    >
                      <div className="grid min-w-0 gap-1">
                        <p className="font-medium">
                          {t("lifecycle.tasks." + key)}
                        </p>
                        {(task.ownerName ||
                          task.successorName ||
                          task.dueDate) && (
                          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                            {[
                              ["owner", task.ownerName],
                              ["successor", task.successorName],
                            ].map(
                              ([role, name]) =>
                                name && (
                                  <span
                                    className="flex items-center gap-1"
                                    key={role}
                                  >
                                    {t("departure." + role)}
                                    <EntityAvatar
                                      name={name}
                                      size="sm"
                                      seed={name.codePointAt(0)}
                                    />
                                    {name}
                                  </span>
                                ),
                            )}
                            {task.dueDate && (
                              <span>
                                {t("departure.taskDue", { date: task.dueDate })}
                              </span>
                            )}
                          </div>
                        )}
                        {task.result && (
                          <>
                            <p className="whitespace-pre-wrap wrap-anywhere">
                              {task.result}
                            </p>
                            <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                              {task.actor && (
                                <>
                                  <EntityAvatar
                                    name={task.actor}
                                    size="sm"
                                    seed={task.actor.codePointAt(0)}
                                  />
                                  {task.actor}
                                </>
                              )}
                              {task.at && <ShortDate value={task.at} />}
                            </div>
                          </>
                        )}
                      </div>
                      {task.result ? (
                        <Badge variant="secondary">
                          {t("lifecycle.recorded")}
                        </Badge>
                      ) : api.can("task", "hr.lifecycle.task") &&
                        !(
                          kind === "departure" &&
                          key === "wecom" &&
                          change.settlementStage
                        ) ? (
                        <Button
                          type="button"
                          variant="outline"
                          disabled={!!api.busy || stale}
                          size="sm"
                          onClick={() => open({ event: "task", change, key })}
                        >
                          <ClipboardCheck />
                          {t("lifecycle.recordTask", {
                            task: t("lifecycle.tasks." + key),
                          })}
                        </Button>
                      ) : (
                        <Badge variant="outline">
                          {t("lifecycle.pending")}
                        </Badge>
                      )}
                    </li>
                  );
                })}
              </ul>
            </section>
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}
