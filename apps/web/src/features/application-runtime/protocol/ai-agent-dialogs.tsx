import { ApiError } from "@/api/client/request";
import { errorText } from "@/lib/error-text";
import { useId, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useAiKey } from "@/features/ai/shared";
import { AgentChangePreview } from "./ai-agent-preview";
import { ChartColumn } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import type {
  AiConfigAgentPublishInput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";
import { Alert } from "@/components/ui/alert";
import { buttonVariants } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { AgentToolScope, type ToolScope } from "./ai-agent-tool-picker";
import { AgentTeamEditor, AgentTeamDetails } from "./ai-agent-team";
import { teamInput, useAgentTeam } from "./ai-agent-team-form";
import { Choice, SaveForm } from "./ai-model-settings-controls";

type Agent = NonNullable<AiConfigReadOutput["agents"]>[number];

export function AgentPublishForm({
  agent,
  workspace,
  agents,
  models,
  publish,
  close,
}: {
  agent?: Agent;
  workspace: AiConfigReadOutput;
  agents: Agent[];
  models: { id: string; label: string }[];
  publish: (
    input: Omit<AiConfigAgentPublishInput, "baseRevision">,
    onError: (code: string, error?: ApiError) => void,
  ) => void | Promise<boolean | void>;
  close: () => void;
}) {
  const { t } = useTranslation("governance");
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const id = useId();
  const statusKey = useAiKey("status");
  const client = useQueryClient();
  const [name, setName] = useState(agent?.name ?? "");
  const [instruction, setInstruction] = useState(agent?.instruction ?? "");
  const [maxIterations, setMaxIterations] = useState(
    String(agent?.maxIterations ?? 5),
  );
  const [sources, setSources] = useState(agent?.contextSources ?? []);
  const [sceneOnly, setSceneOnly] = useState(agent?.sceneOnly ?? false);
  const [model, setModel] = useState(agent?.modelProfile ?? "");
  const [tools, setTools] = useState(agent?.tools ?? []);
  const [mode, setMode] = useState<ToolScope>(
    agent?.allTools ? "all" : agent?.tools.length ? "selected" : "none",
  );
  const [error, setError] = useState<string | ApiError>();
  const team = useAgentTeam(agent);

  const draft: Omit<AiConfigAgentPublishInput, "baseRevision"> = {
    ...(agent ? { id: agent.id } : {}),
    name: name.trim(),
    instruction: instruction.trim(),
    tools: mode === "selected" ? tools : [],
    allTools: mode === "all",
    modelProfile: model,
    contextSources: sources,
    maxIterations: Number(maxIterations),
    sceneOnly,
  };
  async function submit() {
    if (!draft.name || !draft.instruction) {
      setError("requiredFields");
      return false;
    }
    if (mode === "selected" && tools.length === 0) {
      setError("chooseRequired");
      return false;
    }
    const assignment = teamInput(team.getValues());
    if (typeof assignment === "string") {
      setError(assignment);
      return false;
    }
    setError(undefined);
    const result = await publish({ ...draft, ...assignment }, (code, cause) =>
      setError(
        code === "conflict" && !cause?.issue
          ? "conflict"
          : (cause ?? new ApiError(code, 400)),
      ),
    );
    if (result === true) {
      close();
      await client.invalidateQueries({ queryKey: statusKey });
    } else setError((previous) => previous ?? "error");
    return result === true;
  }

  return (
    <SaveForm disabled={false} submitLabel={tr("publish")} submit={submit}>
      <div className="grid gap-2">
        <Label htmlFor={`${id}-name`}>{tr("name")}</Label>
        <Input
          id={`${id}-name`}
          name="name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          required
          maxLength={100}
        />
      </div>
      <div className="grid gap-2">
        <Label htmlFor={`${id}-instruction`}>{tr("instruction")}</Label>
        <Textarea
          id={`${id}-instruction`}
          name="instruction"
          value={instruction}
          onChange={(e) => setInstruction(e.target.value)}
          required
          maxLength={4000}
          rows={4}
        />
      </div>
      <div className="grid gap-1">
        <div className="flex items-center gap-2">
          <Checkbox
            id={id + "-scene"}
            checked={sceneOnly}
            onCheckedChange={setSceneOnly}
          />
          <Label htmlFor={id + "-scene"}>{tr("sceneOnly")}</Label>
        </div>
        <p className="text-xs text-muted-foreground">{tr("sceneOnlyHint")}</p>
      </div>
      <Choice
        label={tr("model")}
        selected={model}
        options={[{ id: "", label: tr("inherit") }, ...models]}
        onChange={setModel}
      />
      <AgentToolScope
        mode={mode}
        onModeChange={setMode}
        selected={tools}
        onChange={setTools}
      />
      <fieldset className="grid gap-2">
        <legend className="text-sm font-medium">{tr("context")}</legend>
        {(["workspace", "entities", "memory"] as const).map((source) => (
          <div key={source} className="flex items-center gap-2 text-sm">
            <Checkbox
              id={`${id}-${source}`}
              name={source}
              value="on"
              checked={sources.includes(source)}
              onCheckedChange={(checked) =>
                setSources((prev) =>
                  checked
                    ? [...prev, source]
                    : prev.filter((item) => item !== source),
                )
              }
            />
            <Label htmlFor={`${id}-${source}`}>{tr(source)}</Label>
          </div>
        ))}
      </fieldset>
      <div className="grid gap-2">
        <Label htmlFor={`${id}-budget`}>{tr("budget")}</Label>
        <Input
          id={`${id}-budget`}
          name="maxIterations"
          type="number"
          min={1}
          max={12}
          required
          value={maxIterations}
          onChange={(e) => setMaxIterations(e.target.value)}
        />
      </div>
      <AgentTeamEditor
        form={team}
        agents={agents}
        owner={agent?.id}
        tools={mode === "selected" ? tools : []}
      />
      <AgentChangePreview before={agent} after={draft} workspace={workspace} />
      {error && (
        <Alert variant="destructive">
          {error instanceof ApiError ? errorText(error, t) : tr(error)}
        </Alert>
      )}
    </SaveForm>
  );
}

export function AgentVersionDetails({
  history,
  agents,
  modelLabel,
  canReadUsage,
}: {
  history: Agent[];
  agents: Agent[];
  modelLabel: (profile: string) => string;
  canReadUsage: boolean;
}) {
  const { t } = useTranslation(["governance", "ai"]);
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const [selectedVersion, setSelectedVersion] = useState<number>();
  const version =
    history.find((agent) => agent.version === selectedVersion) ?? history[0];
  if (!version) return null;

  return (
    <div className="grid gap-4">
      <Choice
        label={tr("version")}
        selected={String(version.version)}
        options={history.map((agent) => ({
          id: String(agent.version),
          label: t("aiSettings.agents.versionNumber", {
            version: agent.version,
          }),
        }))}
        onChange={(value) => setSelectedVersion(Number(value))}
      />
      <dl className="grid gap-3 text-sm">
        <div>
          <dt className="text-muted-foreground">{tr("name")}</dt>
          <dd>{version.name || tr("unnamed")}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{tr("visibility")}</dt>
          <dd>{tr(version.sceneOnly ? "sceneOnly" : "workbenchEligible")}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{tr("instruction")}</dt>
          <dd className="max-h-56 overflow-auto whitespace-pre-wrap break-words">
            {version.instruction}
          </dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{tr("model")}</dt>
          <dd>{modelLabel(version.modelProfile)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{tr("budget")}</dt>
          <dd>{version.maxIterations}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{tr("context")}</dt>
          <dd>
            {version.contextSources?.length ? (
              <ul className="grid gap-1">
                {version.contextSources.map((source) => (
                  <li key={source}>{tr(source)}</li>
                ))}
              </ul>
            ) : (
              tr("toolsNone")
            )}
          </dd>
        </div>
      </dl>
      {version.collaboration && (
        <AgentTeamDetails agent={version} agents={agents} />
      )}
      <AgentToolScope
        mode={
          version.allTools ? "all" : version.tools.length ? "selected" : "none"
        }
        selected={version.tools}
        readOnly
      />
      {canReadUsage && (
        <div>
          <Link
            className={buttonVariants({ variant: "outline" })}
            to={
              "/ai/usage?" +
              new URLSearchParams({
                agent: version.id,
                agentVersion: String(version.version),
              })
            }
          >
            <ChartColumn aria-hidden /> {t("ai:usage.manageLink")}
          </Link>
        </div>
      )}
    </div>
  );
}
