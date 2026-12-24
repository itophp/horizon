import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import type {
  AiConfigReadOutput,
  AiConfigAgentPublishInput,
} from "@/api/generated/capability-ai-config";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useSession } from "@/features/identity/auth";
import { useAiKey } from "@/features/ai/shared";
import { runtimeRead } from "@/lib/capabilities";
import { capabilityLabel } from "@/lib/capability";
import { modelsFrom } from "./ai-model-settings-controls";

type Scene = NonNullable<AiConfigReadOutput["agentScenes"]>[number];
type Agent = NonNullable<AiConfigReadOutput["agents"]>[number];
type Settings = Omit<AiConfigAgentPublishInput, "baseRevision">;
const sceneKeys: Record<string, string> = {
  "workbench:default": "workbenchDefault",
  "assistant:browser": "browserAssistant",
  "assistant:chat": "chatAssistant",
  "knowledge:answer": "knowledgeAnswer",
  "component:table-column": "tableColumn",
  "component:detail-analysis": "detailAnalysis",
  "component:form-assistant": "formAssistant",
  "component:batch-import": "batchImport",
  "component:mail-analysis": "mailAnalysis",
};
export function useSceneName() {
  const { t } = useTranslation("governance");
  return useCallback(
    (scene: Scene) => {
      const key = sceneKeys[scene.slot];
      return key
        ? t("aiSettings.agents.scenes." + key)
        : scene.name && scene.name !== scene.slot
          ? scene.name
          : t("aiSettings.agents.unnamedScene");
    },
    [t],
  );
}

function ToolChanges({
  added,
  removed,
}: {
  added: string[];
  removed: string[];
}) {
  const { t, i18n } = useTranslation("governance");
  const session = useSession();
  const key = useAiKey(
    "agent-tools",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const catalog = useQuery({
    queryKey: [...key, "catalog"],
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.config.read",
        { toolSearch: {} },
        signal,
      )) as AiConfigReadOutput,
  });
  if (catalog.isError || catalog.isPending)
    return (
      <p>
        {t(
          catalog.isError
            ? "aiSettings.agents.lookupError"
            : "aiSettings.agents.lookupLoading",
        )}
      </p>
    );
  const options = new Map(
    catalog.data.agentToolOptions?.map((item) => [
      item.name + "@" + item.version,
      item,
    ]),
  );
  return (
    <>
      {[added, removed].map(
        (refs, index) =>
          refs.length > 0 && (
            <div key={index} className="space-y-1">
              <h4 className="font-medium">
                {t(
                  index === 0
                    ? "aiSettings.agents.addedTools"
                    : "aiSettings.agents.removedTools",
                )}
              </h4>
              <ul className="max-h-28 list-disc overflow-auto pl-5">
                {refs.map((ref, i) => {
                  const item = options.get(ref);
                  return (
                    <li key={ref}>
                      {item
                        ? capabilityLabel(i18n, item.name, item.title)
                        : t("aiSettings.agents.savedTool", { number: i + 1 })}
                    </li>
                  );
                })}
              </ul>
            </div>
          ),
      )}
    </>
  );
}

export function AgentChangePreview({
  before,
  after,
  workspace,
  sceneKind,
}: {
  before?: Agent;
  after: Settings;
  workspace: AiConfigReadOutput;
  sceneKind?: string;
}) {
  const { t } = useTranslation("governance");
  const tr = (key: string) => t("aiSettings.agents." + key);
  const sceneName = useSceneName();
  const models = modelsFrom(workspace.entries);
  const modelLabel = (profile: string) => {
    if (!profile) return tr("inherit");
    const model = models.find((item) => item.profile === profile);
    return model
      ? [
          model.name || tr("unavailableModel"),
          t("aiSettings.types." + model.type),
          !model.credential && t("aiSettings.missingKey"),
        ]
          .filter(Boolean)
          .join(" · ")
      : tr("unavailableModel");
  };
  function details(agent?: Settings) {
    if (!agent) return [];
    return [
      agent.name || tr("unnamed"),
      agent.sceneOnly ? tr("sceneOnly") : tr("workbenchEligible"),
      modelLabel(agent.modelProfile),
      agent.allTools
        ? tr("toolsAll")
        : agent.tools.length
          ? t("aiSettings.agents.toolsCount", { count: agent.tools.length })
          : tr("toolsNone"),
      agent.contextSources?.map(tr).join(" · ") || tr("toolsNone"),
      String(agent.maxIterations),
      agent.instruction,
    ];
  }
  const old = details(before),
    next = details(after);
  const keys = [
    "name",
    "visibility",
    "model",
    "tools",
    "context",
    "budget",
    "instruction",
  ];
  const added = after.tools.filter((ref) => !before?.tools.includes(ref));
  const removed =
    before?.tools.filter((ref) => !after.tools.includes(ref)) ?? [];
  const pinned =
    before && !sceneKind
      ? workspace.agentScenes?.filter(
          (scene) => scene.ref?.split("@")[0] === before.id,
        )
      : undefined;
  return (
    <section className="grid min-w-0 gap-2 rounded-md border p-3 text-sm">
      <h3 className="font-semibold">{tr("preview")}</h3>
      {!sceneKind && (
        <p className="text-muted-foreground">
          {tr(after.sceneOnly ? "sceneOnlyHint" : "publishImpact")}
        </p>
      )}
      {!!pinned?.length && (
        <p>
          {t("aiSettings.agents.stillPinned", {
            scenes: pinned.map(sceneName).join(" · "),
          })}
        </p>
      )}
      <Table className="table-fixed">
        <TableHeader>
          <TableRow>
            <TableHead className="w-1/4">{tr("setting")}</TableHead>
            {before && <TableHead>{tr("before")}</TableHead>}
            <TableHead>{tr("after")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {keys.map((key, i) => (
            <TableRow key={key}>
              <TableCell className="whitespace-normal text-muted-foreground">
                {tr(key)}
              </TableCell>
              {before && (
                <TableCell>
                  <div className="max-h-24 overflow-auto whitespace-pre-wrap break-words">
                    {old[i]}
                  </div>
                </TableCell>
              )}
              <TableCell>
                <div
                  className={
                    "max-h-24 overflow-auto whitespace-pre-wrap break-words" +
                    (before && old[i] !== next[i] ? " font-semibold" : "")
                  }
                >
                  {next[i]}
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {before?.allTools || after.allTools ? (
        <p>{tr("toolsAllHint")}</p>
      ) : (
        !!(added.length || removed.length) && (
          <ToolChanges added={added} removed={removed} />
        )
      )}
      {sceneKind && (
        <p className="text-muted-foreground">
          {tr(
            sceneKind === "knowledge" || sceneKind === "graph"
              ? "fixedGeneration"
              : sceneKind === "assistant"
                ? "assistantLimits"
                : sceneKind === "workflow"
                  ? "workflowLimits"
                  : "toolLimits",
          )}
        </p>
      )}
    </section>
  );
}
