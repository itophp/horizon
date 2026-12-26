import { ChevronDown } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { CapabilityEvent, EventExecution } from "@/api/generated/models";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { formatMoment } from "@/lib/capability";

// Only the system adapter can produce this view. Runtime records cannot supply
// proof by declaring a field or a renderer in their own data.
export class EventProgress {
  readonly deliveries: CapabilityEvent["deliveries"];
  readonly executions: CapabilityEvent["executions"];
  readonly eventType: string;
  constructor(event: CapabilityEvent) {
    this.eventType = event.type;
    this.deliveries = event.deliveries;
    this.executions = event.executions;
  }
}

function briefResult(execution: EventExecution) {
  // A missing or mismatched run is projected without its invocations. Only
  // a matched run can establish that no brief was recorded by that run.
  if (
    (execution.status === "completed" || execution.status === "running") &&
    (!execution.runId || !execution.runStatus)
  )
    return "unknown";
  const calls = execution.invocations.filter(
    (i) => i.capability === "project.task.brief.record",
  );
  if (
    calls.some(
      (i) =>
        i.status === "succeeded" &&
        i.receipts.includes("project.task.brief.recorded"),
    )
  )
    return "written";
  if (calls.some((i) => i.issueReason === "assignmentSuperseded"))
    return "superseded";
  if (
    calls.some(
      (i) => i.status === "awaiting_approval" || i.status === "executing",
    )
  )
    return "pending";
  if (execution.reviewReason || calls.some((i) => i.status === "succeeded"))
    return "unknown";
  if (execution.runStatus === "awaiting_approval" && !calls.length)
    return "unknown";
  if (
    execution.status === "completed" ||
    execution.status === "failed" ||
    execution.status === "skipped"
  )
    return "absent";
  return "pending";
}

export function EventDetails({ progress }: { progress: EventProgress }) {
  const { t, i18n } = useTranslation("capability");
  const { executions, deliveries, eventType } = progress;
  if (!(executions.length || deliveries.length)) return null;
  const brief =
    eventType === "project.task.assigned"
      ? executions.find((x) => x.policy === "project-task-brief")
      : undefined;
  const state = (value: string) =>
    t(`events.progress.state.${value}`, {
      defaultValue: t("events.progress.unknown"),
    });
  return (
    <>
      {brief && (
        <strong className="capability-event-result">
          {t(`events.progress.brief.${briefResult(brief)}`)}
        </strong>
      )}
      <Collapsible className="capability-progress">
        <CollapsibleTrigger className="capability-progress-toggle">
          <ChevronDown aria-hidden size={13} />
          {t("events.progress.details", {
            total: executions.length + deliveries.length,
          })}
        </CollapsibleTrigger>
        <CollapsibleContent>
          {deliveries.map((d) => (
            <div className="capability-consumer" key={d.consumer}>
              <strong>
                {t("events.progress.component", {
                  name: d.consumer,
                  version: d.version,
                })}
              </strong>
              <small>
                {t("events.progress.delivery", {
                  status: state(d.status),
                  attempts: d.attempts,
                })}
              </small>
              {d.errorCode && (
                <small>
                  {t("events.progress.reason", { code: d.errorCode })}
                </small>
              )}
            </div>
          ))}
          {executions.map((x) => (
            <div className="capability-consumer" key={x.policy}>
              <strong>
                {t("events.progress.component", {
                  name: x.policy,
                  version: x.version,
                })}
              </strong>
              <small>
                {t("events.progress.delivery", {
                  status: state(x.status),
                  attempts: x.attempts,
                })}
              </small>
              {x.runId > 0 && (
                <small>
                  {t("events.progress.run", {
                    id: x.runId,
                    status: state(x.runStatus),
                  })}
                </small>
              )}
              {x.reviewReason ? (
                <small>
                  {t("events.progress.review", { code: x.reviewReason })}
                </small>
              ) : (
                x.errorCode && (
                  <small>
                    {t("events.progress.reason", { code: x.errorCode })}
                  </small>
                )
              )}
              {x.invocations.map((call) => (
                <div key={call.invocationId} className="capability-event-call">
                  <small>
                    {t("events.progress.ref", {
                      name: call.capability,
                      version: call.version,
                    })}
                  </small>
                  <small>
                    {t(`invocations.status.${call.status}`, {
                      defaultValue: t("events.progress.unknown"),
                    })}
                  </small>
                  {call.approvalId > 0 && (
                    <small>
                      {t("events.progress.approval", {
                        id: call.approvalId,
                        status: state(call.approvalStatus),
                      })}
                    </small>
                  )}
                  {call.approvalExpiresAt && (
                    <small>
                      {t("approvals.expires", {
                        time: formatMoment(
                          i18n.language,
                          call.approvalExpiresAt,
                        ),
                      })}
                    </small>
                  )}
                  {call.receipts.map((receipt, i) => (
                    <small key={i}>
                      {t("events.progress.receipt", { type: receipt })}
                    </small>
                  ))}
                  {call.errorCode && (
                    <small>
                      {t("events.progress.reason", { code: call.errorCode })}
                    </small>
                  )}
                </div>
              ))}
            </div>
          ))}
        </CollapsibleContent>
      </Collapsible>
    </>
  );
}
