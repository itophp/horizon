import { useTranslation } from "react-i18next";
import { ArrowUp, ListChecks, Network, Square } from "lucide-react";
import {
  AIComposer,
  invalidAIAttachment,
} from "@/components/shared/ai-composer";
import { InputGroupButton } from "@/components/ui/input-group";
import { Button } from "@/components/ui/button";
import { ChoiceSelect } from "@/components/shared/choice-select";
import type { AIWorkbenchAgent } from "@/api/generated/models";

export function PromptInput({
  draft,
  onChange,
  file,
  onFileChange,
  busy,
  blocked,
  agents,
  agentRef,
  agentSelectionChanged,
  onAgentChange,
  onSend,
  onBackground,
  submittingJob,
  onStop,
}: {
  draft: string;
  onChange: (value: string) => void;
  file?: File;
  onFileChange: (file: File | undefined) => void;
  busy: boolean;
  blocked: boolean;
  agents?: AIWorkbenchAgent[];
  agentRef: string | null;
  agentSelectionChanged: boolean;
  onAgentChange: (ref: string) => void;
  onSend: (value: string) => void;
  onBackground: () => void;
  submittingJob: boolean;
  onStop: () => void;
}) {
  const { t } = useTranslation("ai");
  const collaboration = agents?.find(
    (agent) => agent.ref === agentRef,
  )?.collaboration;
  const submitDisabled =
    busy ||
    submittingJob ||
    blocked ||
    !agentRef ||
    (!draft.trim() && !file) ||
    invalidAIAttachment(file);
  const submit = () => {
    if (!submitDisabled) onSend(draft);
  };
  return (
    <form
      className="ai-session-composer shrink-0 border-t p-3"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <AIComposer
        value={draft}
        onChange={onChange}
        label={t("workbench.ask")}
        placeholder={t("workbench.placeholder")}
        maxLength={2000}
        allowAttachmentPaste
        file={file}
        onFileChange={onFileChange}
        disabled={blocked || submittingJob}
        busy={busy}
        hint={t("workbench.inputHint")}
        onSubmit={submit}
        submitDisabled={submitDisabled}
        action={
          <div className="flex min-w-0 max-w-[65%] items-center gap-2">
            <ChoiceSelect
              className="max-w-56"
              aria-label={t("workbench.agent")}
              value={agentRef}
              placeholder={
                !agents?.length
                  ? t(
                      agents
                        ? "workbench.noPublishedAgents"
                        : "workbench.agent",
                    )
                  : agentSelectionChanged
                    ? t("workbench.chooseAgentAgain")
                    : t("workbench.chooseAgent")
              }
              disabled={busy || submittingJob || !agents?.length}
              onChange={onAgentChange}
              options={(agents ?? []).map((agent) => {
                const name =
                  agent.name && agent.name !== agent.ref.split("@")[0]
                    ? agent.name
                    : t("workbench.unnamedAgent");
                return {
                  value: agent.ref,
                  label: t(
                    agent.isDefault
                      ? "workbench.defaultVersion"
                      : "workbench.agentVersion",
                    {
                      name: agent.collaboration
                        ? t("team.option", { name })
                        : name,
                      version: agent.version,
                    },
                  ),
                };
              })}
            />
            {busy ? (
              <InputGroupButton
                size="icon-sm"
                className="shrink-0"
                variant="outline"
                onClick={onStop}
                aria-label={t("workbench.stop")}
              >
                <Square className="size-3.5" />
              </InputGroupButton>
            ) : (
              <InputGroupButton
                type="submit"
                size="icon-sm"
                className="shrink-0"
                variant="default"
                disabled={submitDisabled}
                aria-label={t("workbench.send")}
              >
                <ArrowUp />
              </InputGroupButton>
            )}
          </div>
        }
      />
      {collaboration && (
        <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Network aria-hidden className="size-3.5" />
            {t(`team.mode.${collaboration}`)}
          </span>
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={onBackground}
            disabled={submitDisabled || Boolean(file)}
            title={file ? t("jobs.noAttachments") : t("jobs.help")}
          >
            <ListChecks aria-hidden />
            {t(submittingJob ? "jobs.submitting" : "jobs.submit")}
          </Button>
        </div>
      )}
    </form>
  );
}
