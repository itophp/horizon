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
import { ArrowUp, Bot, Eraser, Loader2, Square, X } from "lucide-react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { useAssistant, type AssistantTurn } from "./provider";
import { AssistantApprovals } from "./secure-approvals";
import { approvalParentId } from "@/features/ai/approval-results";
import { AssistantRecordCards } from "@/features/ai/record-cards";
import "./assistant.css";

function Turn({ turn }: { turn: AssistantTurn }) {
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
      <div className="assistant-bubble">
        {mine ? (
          <p>{turn.content}</p>
        ) : turn.content ? (
          <div className="assistant-markdown">
            <Markdown remarkPlugins={[remarkGfm]}>{turn.content}</Markdown>
          </div>
        ) : turn.run?.status === "failed" ? (
          <p role="alert" className="text-sm text-destructive">
            {ai("approval.continuationFailed")}
          </p>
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
      </div>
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
          <span className="assistant-avatar" aria-hidden="true">
            <Bot size={16} />
          </span>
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
            <p className="assistant-error" role="alert">
              {t("historyFailed")}
            </p>
          )}
          {!assistant.messages.length &&
          !assistant.historyLoading &&
          !assistant.historyFailed ? (
            <div className="assistant-empty">
              <span className="assistant-avatar large" aria-hidden="true">
                <Bot size={20} />
              </span>
              <h3>{t("emptyTitle")}</h3>
              <p>{t("emptyHint")}</p>
              <small>{t("toolCount", { count: assistant.toolCount })}</small>
            </div>
          ) : (
            assistant.messages.map((turn) => (
              <div key={turn.id} className="contents">
                {(turn.content || turn.run?.status !== "running") && (
                  <Turn turn={turn} />
                )}
                {turn.role === "assistant" && (
                  <AssistantRecordCards
                    run={turn.run}
                    runId={turn.runId}
                    tools={turn.tools}
                  />
                )}
                {Boolean(turn.approvalIds?.length) && (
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
              <Loader2 size={14} className="assistant-spin" />
              {t("thinking")}
            </div>
          ) : null}
          {assistant.error ? (
            <p className="assistant-error" role="alert">
              {t(`errors.${assistant.error}` as "errors.failed")}
            </p>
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
