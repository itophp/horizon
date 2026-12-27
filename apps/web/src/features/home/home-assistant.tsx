import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  ArrowUp,
  ArrowUpRight,
  LayoutDashboard,
  Sparkles,
  Square,
} from "lucide-react";
import { ApiError } from "@/api/client/request";
import { AIComposer } from "@/components/shared/ai-composer";
import { Alert } from "@/components/ui/alert";
import { buttonVariants } from "@/components/ui/button";
import { InputGroupButton } from "@/components/ui/input-group";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAssistant } from "@/features/assistant/provider";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { AssistantMessage } from "@/features/assistant/widget";
import { ErrorBanner } from "@/components/shared/feedback";
import { requestHomeProposal, type HomeLayout, type HomeSlot } from "./api";

interface HomeAssistantProps {
  layout?: HomeLayout;
  disabled: boolean;
  onPropose: (items: HomeSlot[]) => void;
}

export function HomeAssistant({
  layout,
  disabled,
  onPropose,
}: HomeAssistantProps) {
  const { t } = useTranslation("ai");
  const assistant = useAssistant();
  const [adjust, setAdjust] = useState(false);
  if (!assistant.ready || !assistant.configured) return null;
  const available = layout && layout.widgets.length > 0 && !disabled;
  const editing = available && adjust;
  return (
    <Tabs
      className="min-w-0 rounded-xl border bg-card p-3 text-card-foreground sm:p-4"
      value={editing ? "layout" : "chat"}
      onValueChange={(value) => setAdjust(value === "layout")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <TabsList aria-label={t("assistant:title")}>
          <TabsTrigger value="chat">
            <Sparkles />
            {t("home.chat")}
          </TabsTrigger>
          <TabsTrigger value="layout" disabled={!available}>
            <LayoutDashboard />
            {t("home.adjust")}
          </TabsTrigger>
        </TabsList>
        {!editing && assistant.sessionId && (
          <Link
            to={`/ai?session=${encodeURIComponent(assistant.sessionId)}`}
            className={buttonVariants({ variant: "ghost", size: "sm" })}
          >
            {t("home.continue")}
            <ArrowUpRight aria-hidden />
          </Link>
        )}
      </div>
      <TabsContent value="chat" keepMounted>
        <Chat />
      </TabsContent>
      <TabsContent value="layout">
        {editing && (
          <LayoutSuggestion
            key={layout.revision}
            revision={layout.revision}
            onPropose={onPropose}
          />
        )}
      </TabsContent>
    </Tabs>
  );
}

function Chat() {
  const { t } = useTranslation("assistant");
  const assistant = useAssistant();
  const log = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight;
  }, [assistant.messages, assistant.busy]);
  return (
    <div className="space-y-2">
      <div
        role="log"
        aria-label={t("title")}
        ref={log}
        className="grid max-h-56 gap-2 overflow-y-auto empty:hidden"
      >
        {assistant.historyLoading && <p role="status">{t("historyLoading")}</p>}
        {assistant.historyFailed && (
          <Alert variant="destructive">{t("historyFailed")}</Alert>
        )}
        {assistant.messages.map((turn) =>
          turn.role !== "tool" && turn.content ? (
            <AssistantMessage key={turn.id} turn={turn} />
          ) : null,
        )}
        {assistant.busy && <Pending text={t("thinking")} />}
        {assistant.error instanceof ApiError ? (
          <ErrorBanner error={assistant.error} />
        ) : (
          assistant.error && (
            <Alert variant="destructive">
              {t(`errors.${assistant.error}` as "errors.failed")}
            </Alert>
          )
        )}
      </div>
      <Composer
        busy={assistant.busy}
        disabled={assistant.historyLoading}
        onStop={assistant.stop}
        onSend={assistant.send}
      />
    </div>
  );
}

function LayoutSuggestion({
  revision,
  onPropose,
}: {
  revision: string;
  onPropose: HomeAssistantProps["onPropose"];
}) {
  const { t } = useTranslation("ai");
  const active = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [clarification, setClarification] = useState("");
  const visible = useWorkspaceActive();
  // Keep the prompt on a hidden tab but cancel the pending suggestion, just
  // as on a change of mode, identity or layout.
  useLayoutEffect(() => {
    if (visible) return stop;
  }, [visible]);

  function stop() {
    active.current?.abort();
    active.current = null;
    setBusy(false);
  }
  async function suggest(question: string) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setError(null);
    setClarification("");
    try {
      const proposal = await requestHomeProposal(
        question,
        revision,
        controller.signal,
      );
      if (controller.signal.aborted) return;
      if (proposal.clarification) setClarification(proposal.clarification);
      else onPropose(proposal.items);
    } catch (caught) {
      if (!controller.signal.aborted) setError(caught);
    } finally {
      if (!controller.signal.aborted) {
        active.current = null;
        setBusy(false);
      }
    }
  }

  return (
    <div className="grid gap-2">
      <p className="text-sm text-muted-foreground">{t("home.hint")}</p>
      {clarification && (
        <p role="status" className="whitespace-pre-wrap break-words">
          {clarification}
        </p>
      )}
      {error != null && <ErrorBanner error={error} />}
      {busy && <Pending text={t("home.generating")} />}
      <Composer layout busy={busy} onStop={stop} onSend={suggest} />
    </div>
  );
}

function Pending({ text }: { text: string }) {
  return (
    <p
      role="status"
      className="flex items-center gap-2 text-sm text-muted-foreground"
    >
      <Spinner aria-hidden />
      {text}
    </p>
  );
}

function Composer({
  layout = false,
  disabled = false,
  busy,
  onStop,
  onSend,
}: {
  layout?: boolean;
  disabled?: boolean;
  busy: boolean;
  onStop: () => void;
  onSend: (question: string) => Promise<void>;
}) {
  const { t } = useTranslation("ai");
  const [draft, setDraft] = useState("");
  const blocked = busy || disabled || !draft.trim();
  function submit() {
    if (blocked) return;
    void onSend(draft.trim());
    if (!layout) setDraft("");
  }
  return (
    <AIComposer
      label={layout ? t("home.prompt") : t("assistant:placeholder")}
      placeholder={layout ? t("home.example") : t("assistant:placeholder")}
      hint={layout ? t("runtime:ai.generateHint") : t("home.chatHint")}
      maxLength={layout ? 4000 : 2000}
      value={draft}
      onChange={setDraft}
      allowAttachments={false}
      onFileChange={() => undefined}
      onSubmit={submit}
      submitDisabled={blocked}
      disabled={disabled || (layout && busy)}
      busy={busy}
      action={
        busy ? (
          <InputGroupButton
            type="button"
            size="icon-sm"
            variant="outline"
            aria-label={t("assistant:stop")}
            onClick={onStop}
          >
            <Square />
          </InputGroupButton>
        ) : (
          <InputGroupButton
            type="button"
            size={layout ? "sm" : "icon-sm"}
            variant="default"
            aria-label={layout ? t("home.suggest") : t("assistant:send")}
            disabled={blocked}
            onClick={submit}
          >
            {layout ? (
              <>
                <Sparkles />
                {t("home.suggest")}
              </>
            ) : (
              <ArrowUp />
            )}
          </InputGroupButton>
        )
      }
    />
  );
}
