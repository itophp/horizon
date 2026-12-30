import { Alert } from "@/components/ui/alert";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  ListChecks,
  Maximize2,
  Sparkles,
  ShieldCheck,
  SquarePen,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardHeader, CardContent } from "@/components/ui/card";
import { Empty, EmptyHeader, EmptyDescription } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { ErrorBanner } from "@/components/shared/feedback";
import { ApiError } from "@/api/client/request";
import { capabilityLabel, formatMoment } from "@/lib/capability";
import { ApprovalCard } from "./shared";
import { useWorkbench } from "./use-workbench";
import { ChatFeed } from "./chat-feed";
import { PromptInput } from "./prompt-input";
import { ApprovalResultMessage } from "./approval-results";

export function Workbench(props: {
  embedded?: boolean;
  onNew: () => void;
  sessionId?: string | null;
  active?: boolean;
  onTurnComplete?: () => void;
  onRunState?: (sessionId: string, title: string, running: boolean) => void;
}) {
  const { t, i18n } = useTranslation("ai");
  const state = useWorkbench(props);
  const {
    snapshot,
    blocked,
    messages,
    busy,
    pending,
    deciding,
    approval,
    error,
  } = state;
  const approvalCard = approval && (
    <div key={approval.invocationId} id={`approval-${approval.invocationId}`}>
      <ApprovalCard
        approval={approval}
        busy={deciding}
        onDecide={state.decide}
      />
    </div>
  );
  const approvalInConversation =
    approval &&
    messages.some((turn) =>
      turn.run?.invocations.some(
        (item) => item.invocationId === approval.invocationId,
      ),
    );
  return (
    <div className="ai-session-layout">
      {state.delivery}
      <Card className="min-h-0 min-w-0 gap-0 py-0">
        <CardHeader className="flex shrink-0 flex-row items-center gap-3 border-b p-3">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-xl bg-muted">
            <Sparkles className="size-4" />
          </span>
          <div className="min-w-0 flex-1">
            <h2 className="text-sm font-semibold">
              {t(props.embedded ? "home.conversation" : "workbench.title")}
            </h2>
            {!props.embedded && (
              <p className="mt-1 text-xs text-muted-foreground">
                {snapshot
                  ? t("workbench.runtime", {
                      model: snapshot.model || t("workbench.noModel"),
                      capabilities: snapshot.capabilityCount,
                    })
                  : t("workbench.loadingRuntime")}
              </p>
            )}
          </div>
          {props.embedded && (
            <div className="flex items-center gap-1">
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                title={t("home.newChat")}
                aria-label={t("home.newChat")}
                onClick={props.onNew}
              >
                <SquarePen aria-hidden />
              </Button>
              <Link
                className={buttonVariants({
                  variant: "ghost",
                  size: "icon-sm",
                })}
                title={t("home.expand")}
                aria-label={t("home.expand")}
                to={
                  props.sessionId
                    ? `/ai?session=${encodeURIComponent(props.sessionId)}`
                    : "/ai"
                }
              >
                <Maximize2 aria-hidden />
              </Link>
            </div>
          )}
          {snapshot && !snapshot.configured && (
            <Badge variant="outline">{t("workbench.notConfigured")}</Badge>
          )}
        </CardHeader>
        <ChatFeed
          active={props.active}
          messages={messages}
          busy={busy}
          loading={Boolean(props.sessionId && state.history.isPending)}
          onSuggestion={state.setDraft}
          onContinuation={state.appendContinuation}
          approval={
            approvalInConversation
              ? { invocationId: approval.invocationId, card: approvalCard }
              : undefined
          }
        />
        <div className="ai-session-notices space-y-3 px-3 empty:hidden">
          {props.embedded && state.approvals.isError && (
            <ErrorBanner
              error={state.approvals.error}
              onRetry={() => void state.approvals.refetch()}
            />
          )}
          {state.job.error && <ErrorBanner error={state.job.error} />}
          {state.job.data && (
            <div
              role="status"
              className="flex flex-wrap items-center gap-2 text-sm"
            >
              {t("jobs.accepted")}
              <Button
                variant="link"
                size="sm"
                nativeButton={false}
                render={
                  <Link
                    to={{
                      search: new URLSearchParams({
                        view: "jobs",
                        job: String(state.job.data.jobId),
                        session: state.job.variables.input.sessionId,
                      }).toString(),
                    }}
                  />
                }
              >
                <ListChecks aria-hidden />
                {t("jobs.view")}
              </Button>
            </div>
          )}
          {state.history.isError && (
            <ErrorBanner
              error={state.history.error}
              onRetry={() => void state.history.refetch()}
            />
          )}
          {state.status.isError && (
            <ErrorBanner
              error={state.status.error}
              onRetry={() => void state.status.refetch()}
            />
          )}
          {blocked && (
            <p className="ai-empty-note" role="status">
              {t("workbench.disabled")}{" "}
              <Link to="/ai-settings?tab=general">
                {t("workbench.openAISettings")}
              </Link>
            </p>
          )}
          {error instanceof ApiError &&
          error.code === "ai_workbench_default_changed" ? (
            <Alert variant="destructive">{t("workbench.defaultChanged")}</Alert>
          ) : error instanceof ApiError &&
            (error.code === "ai_attachment_invalid" ||
              error.code === "ai_pdf_unavailable") ? (
            <Alert variant="destructive" className="text-sm text-destructive">
              {t(
                error.code === "ai_pdf_unavailable"
                  ? "runtime:ai.pdfUnavailable"
                  : "runtime:ai.attachmentInvalid",
              )}
            </Alert>
          ) : (
            !!error && <ErrorBanner error={error} />
          )}
          {error instanceof ApiError && error.code === "unavailable" && (
            <p className="ai-empty-note" role="status">
              {t("workbench.modelFailed")}
            </p>
          )}
          {state.stopped && (
            <p className="pb-3 text-xs text-muted-foreground" role="status">
              {t("workbench.stopped")}
            </p>
          )}
          {!approvalInConversation && approvalCard}
          {state.detachedResult && (
            <ApprovalResultMessage
              active={props.active}
              reference={state.detachedResult}
            />
          )}
        </div>
        <PromptInput
          draft={state.draft}
          onChange={state.setDraft}
          file={state.file}
          onFileChange={state.setFile}
          busy={busy}
          blocked={blocked}
          agents={state.agents}
          agentRef={state.agentRef}
          agentSelectionChanged={state.agentSelectionChanged}
          onAgentChange={state.setAgentRef}
          onSend={(value) => void state.send(value)}
          onBackground={state.submitJob}
          submittingJob={state.job.isPending}
          onStop={state.stop}
        />
      </Card>
      {!props.embedded && (
        <Card className="ai-session-approvals min-w-0">
          <CardHeader>
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold">
                {t("workbench.pending")}
              </h2>
              <Badge variant="secondary">{pending.length}</Badge>
            </div>
          </CardHeader>
          <CardContent>
            {state.approvals.isPending ? (
              <Skeleton className="h-16 w-full" />
            ) : state.approvals.isError ? (
              <ErrorBanner
                error={state.approvals.error}
                onRetry={() => void state.approvals.refetch()}
              />
            ) : !pending.length ? (
              <Empty className="border-0 p-4">
                <EmptyHeader>
                  <ShieldCheck className="mx-auto size-5 text-muted-foreground" />
                  <EmptyDescription>
                    {t("workbench.noPending")}
                  </EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <ul className="space-y-3">
                {pending.map((item) => (
                  <li key={item.id} className="space-y-3 rounded-lg border p-3">
                    <div>
                      <p className="text-sm font-medium">
                        {capabilityLabel(i18n, item.capability)}
                      </p>
                      <p className="mt-1 text-xs text-muted-foreground">
                        {formatMoment(i18n.language, item.requestedAt)}
                      </p>
                    </div>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={deciding}
                      onClick={() => {
                        state.setApprovalId(item.id);
                        requestAnimationFrame(() => {
                          document
                            .getElementById(`approval-${item.invocationId}`)
                            ?.scrollIntoView?.({ block: "nearest" });
                        });
                      }}
                    >
                      {t("workbench.review")}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
            <dl className="ai-side-meta">
              <div>
                <dt>{t("workbench.registry")}</dt>
                <dd>{snapshot?.registryVersion ?? "—"}</dd>
              </div>
            </dl>
          </CardContent>
        </Card>
      )}
    </div>
  );
}
