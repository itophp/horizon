import { Alert } from "@/components/ui/alert";
import { Spinner } from "@/components/ui/spinner";
import { useTranslation } from "react-i18next";
import type { ReactNode } from "react";
import { ArrowDown, Sparkles } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Bubble, BubbleContent } from "@/components/ui/bubble";
import {
  Message,
  MessageContent,
  MessageFooter,
} from "@/components/ui/message";
import {
  MessageScrollerProvider,
  MessageScroller,
  MessageScrollerViewport,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerButton,
} from "@/components/ui/message-scroller";
import {
  Empty,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
  EmptyDescription,
  EmptyContent,
} from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { formatMoment } from "@/lib/capability";
import { RunFailure, RunStatusBadge, RunTrace } from "./shared";
import type { Turn } from "./use-workbench";
import { RunProgress } from "./run-progress";
import { TeamTrace, WorkbenchCalls } from "./team-trace";
import { MessageAttachment } from "./message-attachment";
import { RestoredMessageAttachment } from "./restored-message-attachment";
import { AIRecordCards } from "./record-cards";
import {
  RunAnswer,
  approvalParentId,
  ApprovalResultMessages,
} from "./approval-results";
import type { AIRun } from "@/api/generated/models";

export function ChatFeed({
  messages,
  busy,
  loading,
  onSuggestion,
  onContinuation,
  approval,
  active = true,
}: {
  messages: Turn[];
  busy: boolean;
  loading: boolean;
  onSuggestion: (value: string) => void;
  onContinuation?: (run: AIRun) => void;
  approval?: { invocationId: string; card: ReactNode };
  active?: boolean;
}) {
  const { t, i18n } = useTranslation("ai");
  return (
    <MessageScrollerProvider autoScroll>
      <MessageScroller className="h-auto flex-1">
        <MessageScrollerViewport
          role="log"
          aria-label={t("workbench.conversation")}
          aria-live="polite"
          aria-busy={loading}
        >
          <MessageScrollerContent className="p-4 sm:p-6">
            {loading ? (
              <div
                className="space-y-5"
                aria-label={t("workbench.loadingHistory")}
              >
                <Skeleton className="ml-auto h-12 w-2/3" />
                <Skeleton className="h-24 w-4/5" />
                <span className="sr-only">{t("workbench.loadingHistory")}</span>
              </div>
            ) : (
              !messages.length && (
                <Empty className="min-h-64 border-0">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <Sparkles />
                    </EmptyMedia>
                    <EmptyTitle>{t("workbench.welcome")}</EmptyTitle>
                    <EmptyDescription>{t("workbench.intro")}</EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent className="max-w-lg">
                    {(["one", "two", "three"] as const).map((key) => (
                      <Button
                        key={key}
                        type="button"
                        variant="outline"
                        className="h-auto w-full justify-start py-2 text-left text-xs whitespace-normal"
                        onClick={() =>
                          onSuggestion(t(`workbench.suggestion.${key}`))
                        }
                      >
                        {t(`workbench.suggestion.${key}`)}
                      </Button>
                    ))}
                  </EmptyContent>
                </Empty>
              )
            )}
            {messages.map((turn, index) => (
              <MessageScrollerItem
                key={turn.id}
                messageId={turn.id}
                scrollAnchor={turn.role === "user"}
              >
                <Message align={turn.role === "user" ? "end" : "start"}>
                  <MessageContent>
                    <span className="sr-only">
                      {t(
                        turn.role === "user"
                          ? "workbench.you"
                          : "workbench.assistant",
                      )}
                    </span>
                    {active &&
                      turn.role === "assistant" &&
                      turn.run?.collaboration && (
                        <TeamTrace
                          runId={turn.run.id}
                          status={turn.run.status}
                          workbench={turn.run.origin === "human-ui"}
                          defaultOpen={
                            index === messages.length - 1 ||
                            turn.run.status === "running" ||
                            turn.run.status === "awaiting_approval"
                          }
                        />
                      )}
                    {turn.role === "assistant" &&
                      (turn.run &&
                      turn.run.status !== "running" &&
                      turn.run.invocations.length > 0 ? (
                        <RunTrace run={turn.run} />
                      ) : (
                        <RunProgress events={turn.progress ?? []} />
                      ))}
                    {active &&
                      turn.role === "assistant" &&
                      turn.run?.origin === "human-ui" &&
                      !approvalParentId(turn.run) &&
                      turn.run.status !== "running" && (
                        <div>
                          <WorkbenchCalls task={turn.run} />
                        </div>
                      )}
                    {busy &&
                      index === messages.length - 1 &&
                      turn.role === "assistant" &&
                      !turn.content && (
                        <div
                          className="flex items-center gap-2 text-sm text-muted-foreground"
                          role="status"
                        >
                          <Spinner
                            className="size-4 animate-spin motion-reduce:animate-none"
                            aria-hidden="true"
                          />
                          {t("workbench.thinking")}
                        </div>
                      )}
                    {turn.content && (
                      <Bubble
                        variant={turn.role === "user" ? "muted" : "ghost"}
                        align={turn.role === "user" ? "end" : "start"}
                        className={
                          turn.role === "assistant" ? "w-full" : undefined
                        }
                      >
                        <BubbleContent>
                          {turn.role === "user" ? (
                            <div className="space-y-2">
                              {turn.attachment && (
                                <MessageAttachment file={turn.attachment} />
                              )}
                              {turn.attachmentRunId !== undefined && (
                                <RestoredMessageAttachment
                                  runId={turn.attachmentRunId}
                                />
                              )}
                              <p className="whitespace-pre-wrap">
                                {turn.content}
                              </p>
                            </div>
                          ) : (
                            <div className="ai-markdown">
                              <RunAnswer
                                run={turn.run}
                                content={turn.content}
                              />
                            </div>
                          )}
                        </BubbleContent>
                      </Bubble>
                    )}
                    {turn.role === "assistant" && turn.run && (
                      <>
                        <RunFailure run={turn.run} />
                        <AIRecordCards run={turn.run} />
                      </>
                    )}
                    {approvalParentId(turn.run) &&
                      !turn.run?.issue &&
                      turn.run?.status === "failed" && (
                        <Alert
                          variant="destructive"
                          className="text-sm text-destructive"
                        >
                          {t("approval.continuationFailed")}
                        </Alert>
                      )}
                    {approvalParentId(turn.run) &&
                      turn.run?.status === "cancelled" && (
                        <p
                          role="status"
                          className="text-sm text-muted-foreground"
                        >
                          {t("approval.continuationCancelled")}
                        </p>
                      )}
                    {turn.run?.invocations.some(
                      (item) =>
                        item.approvalId > 0 ||
                        (item.capability === "ai.task.request" &&
                          item.status === "succeeded"),
                    ) && (
                      <ApprovalResultMessages
                        active={active}
                        run={turn.run}
                        followUp={
                          messages.find(
                            (message) =>
                              approvalParentId(message.run) === turn.run?.id,
                          )?.run
                        }
                        onContinuation={onContinuation}
                      />
                    )}
                    {approval &&
                      turn.run?.invocations.some(
                        (item) => item.invocationId === approval.invocationId,
                      ) &&
                      approval.card}
                    {turn.run && !(busy && index === messages.length - 1) && (
                      <>
                        <MessageFooter className="flex-wrap gap-3">
                          <RunStatusBadge status={turn.run.status} />
                          <span>
                            {formatMoment(i18n.language, turn.run.createdAt)}
                          </span>
                        </MessageFooter>
                      </>
                    )}
                  </MessageContent>
                </Message>
              </MessageScrollerItem>
            ))}
          </MessageScrollerContent>
        </MessageScrollerViewport>
        <MessageScrollerButton aria-label={t("workbench.latest")}>
          <ArrowDown />
          <span className="sr-only">{t("workbench.latest")}</span>
        </MessageScrollerButton>
      </MessageScroller>
    </MessageScrollerProvider>
  );
}
