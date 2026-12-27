import { ApiError } from "@/api/client/request";
import { errorText } from "@/lib/error-text";
import { Alert } from "@/components/ui/alert";
import { Bubble, BubbleContent } from "@/components/ui/bubble";
import { Empty } from "@/components/ui/empty";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Spinner } from "@/components/ui/spinner";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import { Button } from "@/components/ui/button";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { useTranslation } from "react-i18next";
import { ArrowUp, Bot, Eraser, Network, Square, X } from "lucide-react";
import { Link } from "react-router";
import { useAssistant, type AssistantTurn } from "./provider";
import { AssistantApprovals } from "./secure-approvals";
import { RunAnswer, approvalParentId } from "@/features/ai/approval-results";
import { AssistantRecordCards } from "@/features/ai/record-cards";
import "./assistant.css";

export function AssistantMessage({ turn }: { turn: AssistantTurn }) {
  const { t } = useTranslation("assistant");
  const { t: ai } = useTranslation("ai");
  if (turn.role === "tool") {
    return (
      <div
        className={`assistant-tool ${turn.status === "failed" ? "is-failed" : ""}`}
      >
        <span className="assistant-tool-name">{turn.toolName}</span>
        <code>{turn.content}</code>
        <span className="sr-only">{t("toolResult")}</span>
      </div>
    );
  }
  const mine = turn.role === "user";
  return (
    <div className={`assistant-turn ${mine ? "is-user" : "is-assistant"}`}>
      <Bubble
        variant={mine ? "default" : "outline"}
        align={mine ? "end" : "start"}
        className="max-w-[88%]"
      >
        <BubbleContent className="assistant-bubble">
          {mine ? (
            <p>{turn.content}</p>
          ) : turn.content ? (
            <div className="assistant-markdown">
              <RunAnswer run={turn.run} content={turn.content} />
            </div>
          ) : turn.run?.status === "failed" ? (
            <Alert variant="destructive" className="text-sm text-destructive">
              {ai("approval.continuationFailed")}
            </Alert>
          ) : turn.run?.status === "cancelled" ? (
            <p role="status" className="text-sm text-muted-foreground">
              {ai("approval.continuationCancelled")}
            </p>
          ) : null}
          {turn.toolCalls?.length ? (
            <ul className="assistant-calls">
              {turn.toolCalls.map((call) => (
                <li key={call.id}>{t("toolRunning", { name: call.name })}</li>
              ))}
            </ul>
          ) : null}
          {turn.tools?.length ? (
            <ul className="assistant-calls">
              {turn.tools.map((name) => (
                <li key={name}>{t("toolRunning", { name })}</li>
              ))}
            </ul>
          ) : null}
        </BubbleContent>
      </Bubble>
    </div>
  );
}

export function AssistantLauncher() {
  const { t } = useTranslation("assistant");
  const assistant = useAssistant();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const launcher = useRef<HTMLButtonElement>(null);
  const composer = useRef<HTMLTextAreaElement>(null);
  const log = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const element = log.current;
    if (element) element.scrollTop = element.scrollHeight;
  }, [open, assistant.messages, assistant.busy]);

  // The switch lives in the admin settings; without it the assistant stays hidden.
  if (!assistant.ready) return null;

  const submit = () => {
    const text = draft.trim();
    if (
      !text ||
      assistant.busy ||
      assistant.historyLoading ||
      !assistant.configured
    )
      return;
    setDraft("");
    void assistant.send(text);
  };
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      submit();
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      modal={false}
      disablePointerDismissal
    >
      <DialogContent
        className="assistant-panel"
        showOverlay={false}
        showCloseButton={false}
        initialFocus={composer}
        finalFocus={launcher}
      >
        <header className="assistant-header">
          <Avatar className="assistant-avatar" aria-hidden="true">
            <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
              <Bot size={16} />
            </AvatarFallback>
          </Avatar>
          <div className="assistant-heading">
            <DialogTitle>{t("title")}</DialogTitle>
            <small>
              {assistant.model
                ? t("subtitle", { model: assistant.model })
                : t("subtitleUnknown")}
            </small>
          </div>
          <Button
            variant="ghost"
            nativeButton={false}
            render={
              <Link
                to={
                  assistant.sessionId
                    ? `/ai?session=${encodeURIComponent(assistant.sessionId)}`
                    : "/ai"
                }
              />
            }
            className="assistant-icon-button"
            onClick={() => setOpen(false)}
            aria-label={t("teamWorkbench")}
            title={t("teamWorkbench")}
          >
            <Network aria-hidden size={15} />
          </Button>
          <Button
            variant="ghost"
            type="button"
            className="assistant-icon-button"
            onClick={assistant.clear}
            aria-label={t("clear")}
            title={t("clear")}
            disabled={!assistant.messages.length && !assistant.historyFailed}
          >
            <Eraser size={15} />
          </Button>
          <DialogClose
            render={
              <Button variant="ghost" className="assistant-icon-button" />
            }
            aria-label={t("close")}
            title={t("close")}
          >
            <X size={15} />
          </DialogClose>
        </header>

        <div className="assistant-log" ref={log}>
          {!assistant.configured ? (
            <p className="assistant-notice">{t("notConfigured")}</p>
          ) : null}
          {assistant.historyLoading && (
            <p className="assistant-notice" role="status">
              {t("historyLoading")}
            </p>
          )}
          {assistant.historyFailed && (
            <Alert variant="destructive" className="assistant-error">
              {t("historyFailed")}
            </Alert>
          )}
          {!assistant.messages.length &&
          !assistant.historyLoading &&
          !assistant.historyFailed ? (
            <Empty className="assistant-empty">
              <Avatar className="assistant-avatar large" aria-hidden="true">
                <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
                  <Bot size={20} />
                </AvatarFallback>
              </Avatar>
              <h3>{t("emptyTitle")}</h3>
              <p>{t("emptyHint")}</p>
              <small>{t("toolCount", { count: assistant.toolCount })}</small>
            </Empty>
          ) : (
            assistant.messages.map((turn) => (
              <div key={turn.id} className="contents">
                {(turn.content || turn.run?.status !== "running") && (
                  <AssistantMessage turn={turn} />
                )}
                {turn.role === "assistant" && (
                  <AssistantRecordCards
                    run={turn.run}
                    runId={turn.runId}
                    tools={turn.tools}
                  />
                )}
                {Boolean(
                  turn.approvalIds?.length ||
                  turn.tools?.includes("ai.task.request") ||
                  turn.run?.invocations?.some(
                    (item) =>
                      item.capability === "ai.task.request" &&
                      item.status === "succeeded",
                  ),
                ) && (
                  <AssistantApprovals
                    ids={turn.approvalIds ?? []}
                    run={turn.run}
                    runId={turn.runId}
                    followUp={
                      assistant.messages.find((message) => {
                        const parentId = turn.run?.id ?? turn.runId;
                        return (
                          parentId && approvalParentId(message.run) === parentId
                        );
                      })?.run
                    }
                    onContinuation={assistant.appendContinuation}
                  />
                )}
              </div>
            ))
          )}
          {assistant.busy ? (
            <div className="assistant-thinking">
              <Spinner aria-hidden className="size-[14px] assistant-spin" />
              {t("thinking")}
            </div>
          ) : null}
          {assistant.error ? (
            <Alert variant="destructive" className="assistant-error">
              {assistant.error instanceof ApiError
                ? errorText(assistant.error, t)
                : t(`errors.${assistant.error}` as "errors.failed")}
            </Alert>
          ) : null}
        </div>

        <footer className="assistant-composer">
          <Textarea
            ref={composer}
            value={draft}
            rows={2}
            placeholder={t("placeholder")}
            aria-label={t("placeholder")}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={onKeyDown}
          />
          {assistant.busy ? (
            <Button
              variant="ghost"
              type="button"
              className="assistant-send is-stop"
              onClick={assistant.stop}
              aria-label={t("stop")}
              title={t("stop")}
            >
              <Square size={14} />
            </Button>
          ) : (
            <Button
              variant="ghost"
              type="button"
              className="assistant-send"
              onClick={submit}
              disabled={
                !draft.trim() ||
                !assistant.configured ||
                assistant.historyLoading
              }
              aria-label={t("send")}
              title={t("send")}
            >
              <ArrowUp size={16} />
            </Button>
          )}
        </footer>
      </DialogContent>
      <div className="assistant-root">
        <DialogTrigger
          render={
            <Button
              variant="ghost"
              ref={launcher}
              className={`assistant-launcher ${open ? "is-open" : ""}`}
            />
          }
          aria-label={open ? t("minimize") : t("open")}
          title={open ? t("minimize") : t("open")}
        >
          {open ? <X size={20} /> : <Bot size={22} />}
        </DialogTrigger>
      </div>
    </Dialog>
  );
}
