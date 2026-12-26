import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Check, LockKeyhole, Plus, X } from "lucide-react";
import { EntityAvatar } from "@/components/shared/controls";
import { Button } from "@/components/ui/button";
import { EditorDialog } from "@/features/identity/shared";
import {
  ApproverChoices,
  PeoplePicker,
  type Choices,
} from "./approver-choices";
import { ActionError } from "./runtime-actions";
import { StepTitle, type Evaluation } from "./step-display";

type Route = NonNullable<Evaluation["route"]>;

function Participant({ name, badge }: { name: string; badge?: ReactNode }) {
  const { t } = useTranslation("approval");
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-2">
      <EntityAvatar size="sm" name={name} seed={name.codePointAt(0)} />
      <span className="min-w-0 wrap-anywhere">
        {name || t("unknownPerson")}
      </span>
      {badge && (
        <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
          {badge}
        </span>
      )}
    </span>
  );
}

function TimelineStep({ children }: { children: ReactNode }) {
  return (
    <li className="relative ms-1.5 space-y-2 border-s ps-5 pb-5 last:border-transparent last:pb-0">
      <span
        aria-hidden="true"
        className="absolute start-[-5.5px] top-1.5 size-2.5 rounded-full bg-primary ring-4 ring-card"
      />
      {children}
    </li>
  );
}

function RouteIssue({ reason, detail }: { reason: string; detail?: string }) {
  const { t, i18n } = useTranslation("approval");
  const key = `admin:errors.issue.${reason}`;
  return (
    <p role="alert" className="text-sm text-destructive">
      {i18n.exists(key) ? t(key, { constraint: detail }) : t("invalid")}
    </p>
  );
}

function CopyRecipients({
  route,
  evaluation,
  disabled,
  onAdd,
}: {
  route: Route;
  evaluation: Evaluation;
  disabled: boolean;
  onAdd: (ids: number[]) => void;
}) {
  const { t } = useTranslation("approval");
  const [pending, setPending] = useState<number[]>();
  const hasRecipients = !!(
    route.templateCc.length || route.additionalCc.length
  );
  const close = () => setPending(undefined);
  return (
    <section
      className="space-y-3 border-t pt-4 text-sm"
      aria-label={t("route.copies")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-semibold">{t("route.copies")}</h3>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={disabled || !route.routeNodes.length}
          onClick={() => setPending([])}
        >
          <Plus />
          {t("addCC")}
        </Button>
      </div>
      {hasRecipients && (
        <div className="flex flex-wrap gap-x-6 gap-y-3">
          {route.templateCc.map((person, index) => (
            <Participant
              key={`template-${index}-${person.id}`}
              name={person.label}
              badge={
                <>
                  <LockKeyhole className="size-3" />
                  {t("route.preset")}
                </>
              }
            />
          ))}
          {route.additionalCc.map((person, index) => (
            <Participant
              key={`additional-${index}-${person.id}`}
              name={person.label}
              badge={t("route.added")}
            />
          ))}
        </div>
      )}
      {route.ccIssue === "inactiveParticipant" ? (
        <p role="alert" className="text-sm text-destructive">
          {t("route.inactiveCopy")}
        </p>
      ) : route.ccIssue ? (
        <RouteIssue reason={route.ccIssue} />
      ) : (
        <p className="text-xs text-muted-foreground">
          {t(hasRecipients ? "route.notify" : "route.none")}
        </p>
      )}
      <EditorDialog
        open={pending !== undefined}
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={t("addCC")}
        description={t("route.confirmHint")}
      >
        {pending && (
          <>
            <PeoplePicker
              selected={pending}
              label={t("route.select")}
              addLabel={t("route.another")}
              source={evaluation.source({ searchCc: true })}
              disabled={disabled}
              onChange={setPending}
            />
            <div className="flex flex-wrap justify-end gap-2">
              <Button type="button" variant="outline" onClick={close}>
                <X />
                {t("common:actions.cancel")}
              </Button>
              <Button
                type="button"
                disabled={disabled || !pending.length}
                onClick={() => {
                  onAdd(pending);
                  close();
                }}
              >
                <Check />
                {t("route.confirm")}
              </Button>
            </div>
          </>
        )}
      </EditorDialog>
    </section>
  );
}

export function ApplicationRoute({
  department,
  evaluation,
  requiresChoices,
  allSkipped,
  disabled,
  choices,
  onChoose,
  onAdd,
}: {
  department?: string;
  evaluation: Evaluation;
  requiresChoices?: boolean;
  allSkipped: boolean;
  disabled: boolean;
  choices: Choices;
  onChoose: (choices: Choices) => void;
  onAdd: (ids: number[]) => void;
}) {
  const { t } = useTranslation("approval");
  const { route } = evaluation;
  const flow = useRef<HTMLDivElement>(null);
  // Changing assignment must immediately remove the previous people. Keep
  // only the measured height until the new route or an error arrives.
  useLayoutEffect(() => {
    const element = flow.current;
    if (element && route && !evaluation.pending) {
      element.style.setProperty("--flow-height", `${element.offsetHeight}px`);
    }
  }, [route, evaluation.pending]);
  return (
    <div
      ref={flow}
      className="space-y-4"
      style={{
        minHeight:
          evaluation.pending && !route ? "var(--flow-height)" : undefined,
      }}
    >
      <section
        aria-label={t("route.title")}
        aria-busy={evaluation.pending}
        className="space-y-4 border-t pt-4 text-sm"
      >
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-semibold">{t("route.title")}</h3>
          {evaluation.pending && (
            <span
              role="status"
              className={route ? "sr-only" : "text-xs text-muted-foreground"}
            >
              {t("route.evaluating")}
            </span>
          )}
          {route?.branchName && (
            <span className="wrap-anywhere text-muted-foreground">
              {route.branchName}
            </span>
          )}
        </div>
        {!department && <p role="status">{t("route.department")}</p>}
        <ActionError error={evaluation.error} />
        {evaluation.unavailable && (
          <p role={requiresChoices ? "alert" : "status"}>
            {t(requiresChoices ? "choiceUnavailable" : "route.unavailable")}
          </p>
        )}
        {route && (
          <ol>
            <TimelineStep>
              <p className="font-medium">{t("applicant")}</p>
              <Participant name={route.applicantName} badge={department} />
            </TimelineStep>
            {route.routeNodes.map((node, index) => {
              const choice = evaluation.nodes.find(
                (item) => item.nodeId === node.nodeId,
              );
              return (
                <TimelineStep
                  key={
                    node.nodeId
                      ? JSON.stringify([node.nodeId, node.part])
                      : index
                  }
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">
                      <StepTitle step={node} index={index} />
                    </span>
                    <span className="text-xs text-muted-foreground">
                      {t(`selectors.${node.selector}`)}
                    </span>
                    <span className="rounded-md bg-muted px-2 py-0.5 text-xs">
                      {t(`modes.${node.mode}`)}
                    </span>
                    {choice?.mode === "single" ? (
                      <span className="text-xs text-muted-foreground">
                        {t(
                          choices.some(
                            (item) =>
                              item.nodeId === choice.nodeId &&
                              item.accountIds.length,
                          )
                            ? "route.manual"
                            : "route.skipped",
                        )}
                      </span>
                    ) : (
                      choice && (
                        <span className="text-xs text-destructive">
                          {t("required")}
                        </span>
                      )
                    )}
                  </div>
                  {choice ? (
                    <ApproverChoices
                      evaluation={evaluation}
                      node={choice}
                      choices={choices}
                      onChange={onChoose}
                      disabled={disabled || evaluation.routingPending}
                    />
                  ) : (
                    <div className="flex flex-wrap gap-x-5 gap-y-2">
                      {node.names.map((name, i) => (
                        <Participant key={i} name={name} />
                      ))}
                    </div>
                  )}
                  {node.issue && (
                    <RouteIssue reason={node.issue} detail={node.issueDetail} />
                  )}
                </TimelineStep>
              );
            })}
            {!!route.routeNodes.length && (
              <TimelineStep>
                <span className="text-muted-foreground">{t("end")}</span>
              </TimelineStep>
            )}
          </ol>
        )}
        {route?.routeIssue && (
          <div>
            {["noMatchingBranch", "emptyApprovalPath"].includes(
              route.routeIssue,
            ) && <p>{t("route.complete")}</p>}
            <RouteIssue
              reason={route.routeIssue}
              detail={route.routeIssueDetail}
            />
          </div>
        )}
        {allSkipped && (
          <p role="alert" className="text-sm text-destructive">
            {t("route.needsApprover")}
          </p>
        )}
      </section>
      {route && (
        <CopyRecipients
          route={route}
          evaluation={evaluation}
          disabled={disabled || evaluation.pending}
          onAdd={onAdd}
        />
      )}
    </div>
  );
}
