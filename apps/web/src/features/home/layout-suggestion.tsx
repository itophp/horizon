import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Sparkles, Square } from "lucide-react";
import { AIComposer } from "@/components/shared/ai-composer";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import { InputGroupButton } from "@/components/ui/input-group";
import { Spinner } from "@/components/ui/spinner";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useAssistant } from "@/features/assistant/provider";
import { requestHomeProposal, type HomeLayout, type HomeSlot } from "./api";

export function LayoutSuggestion({
  layout,
  disabled,
  onPropose,
}: {
  layout?: HomeLayout;
  disabled: boolean;
  onPropose: (items: HomeSlot[]) => void;
}) {
  const { t } = useTranslation("ai");
  const { ready, configured } = useAssistant();
  const [open, setOpen] = useState(false);
  if (!ready || !configured) return null;
  const available = layout && layout.widgets.length > 0 && !disabled;
  return (
    <>
      <Button
        type="button"
        variant="outline"
        aria-haspopup="dialog"
        disabled={!available}
        onClick={() => setOpen(true)}
      >
        <Sparkles aria-hidden />
        {t("home.adjust")}
      </Button>
      {open && available && (
        <SuggestionDialog
          key={layout.revision}
          revision={layout.revision}
          onClose={() => setOpen(false)}
          onPropose={onPropose}
        />
      )}
    </>
  );
}

function SuggestionDialog({
  revision,
  onClose,
  onPropose,
}: {
  revision: string;
  onClose: () => void;
  onPropose: (items: HomeSlot[]) => void;
}) {
  const { t } = useTranslation("ai");
  const active = useRef<AbortController | null>(null);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [clarification, setClarification] = useState("");
  const visible = useWorkspaceActive();
  // Hide the portal and stop the request on a tab switch, keeping the draft.
  useLayoutEffect(() => {
    if (visible) return stop;
  }, [visible]);

  function stop() {
    active.current?.abort();
    active.current = null;
    setBusy(false);
  }
  const question = draft.trim();
  async function suggest() {
    if (!question || active.current) return;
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
      else {
        onPropose(proposal.items);
        onClose();
      }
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
    <EditorDialog
      open={visible}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
      title={t("home.adjust")}
      description={t("home.hint")}
    >
      {clarification && (
        <p role="status" className="whitespace-pre-wrap break-words">
          {clarification}
        </p>
      )}
      {error != null && <ErrorBanner error={error} />}
      {busy && (
        <p
          role="status"
          className="flex items-center gap-2 text-sm text-muted-foreground"
        >
          <Spinner aria-hidden />
          {t("home.generating")}
        </p>
      )}
      <AIComposer
        label={t("home.prompt")}
        placeholder={t("home.example")}
        hint={t("runtime:ai.generateHint")}
        maxLength={4000}
        value={draft}
        onChange={setDraft}
        allowAttachments={false}
        onFileChange={() => undefined}
        onSubmit={suggest}
        submitDisabled={!question || busy}
        disabled={busy}
        busy={busy}
        action={
          busy ? (
            <InputGroupButton
              type="button"
              size="icon-sm"
              variant="outline"
              aria-label={t("assistant:stop")}
              onClick={stop}
            >
              <Square />
            </InputGroupButton>
          ) : (
            <InputGroupButton
              type="button"
              size="sm"
              variant="default"
              disabled={!question}
              onClick={suggest}
            >
              <Sparkles aria-hidden />
              {t("home.suggest")}
            </InputGroupButton>
          )
        }
      />
    </EditorDialog>
  );
}
