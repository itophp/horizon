import { useCallback, useContext, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { ChartColumn, History, Plus } from "lucide-react";
import type { AiConfigReadOutput } from "@/api/generated/capability-ai-config";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  DataTable,
  EditorDialog,
  ListSearch,
  Loading,
  RowActions,
  type AdminColumn,
} from "@/features/identity/shared";
import { AgentPublishForm, AgentVersionDetails } from "./ai-agent-dialogs";
import { modelsFrom } from "./ai-model-settings-controls";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "./component-registry";

type Agent = NonNullable<AiConfigReadOutput["agents"]>[number];

type Editor =
  | { action: "view"; id: string }
  | { action: "publish"; revision: number; agent?: Agent };

export function AIAgentSettings({
  data,
  props,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const workspace = data as AiConfigReadOutput | undefined;
  if (!workspace) return <Loading />;
  return (
    <AgentList
      workspace={workspace}
      canPublish={!readOnly && props.canPublish === true}
      emit={emit}
    />
  );
}

function AgentList({
  workspace,
  canPublish,
  emit,
}: {
  workspace: AiConfigReadOutput;
  canPublish: boolean;
  emit: ComponentRendererProps["emit"];
}) {
  const { t } = useTranslation(["governance", "ai", "admin"]);
  const permissions = useContext(PresentationPermissions);
  const canReadUsage = permissions.includes("ai.usage.summary");
  const tr = (key: string) => t(`aiSettings.agents.${key}`);
  const [params, setParams] = useSearchParams();
  const [editor, setEditor] = useState<Editor>();
  const search = params.get("agentQuery") ?? "";
  const keyword = search.trim().toLocaleLowerCase();
  const agents = useMemo(
    () =>
      [...(workspace.agents ?? [])].sort(
        (a, b) => a.id.localeCompare(b.id) || b.version - a.version,
      ),
    [workspace.agents],
  );
  const current = useMemo(() => {
    const latest = new Map<string, Agent>();
    for (const agent of agents) {
      if (!latest.has(agent.id)) latest.set(agent.id, agent);
    }
    return [...latest.values()].sort((a, b) =>
      (a.name ?? "").localeCompare(b.name ?? ""),
    );
  }, [agents]);
  const rows = useMemo(
    () =>
      current.filter((agent) =>
        (agent.name ?? "").toLocaleLowerCase().includes(keyword),
      ),
    [current, keyword],
  );
  const models = useMemo(
    () =>
      modelsFrom(workspace.entries)
        .filter((item) => item.type !== "embedding")
        .map((item) => ({
          id: item.profile,
          label: item.name || t("aiSettings.agents.unavailableModel"),
        })),
    [workspace.entries, t],
  );
  const modelLabel = useCallback(
    (profile: string) =>
      profile
        ? (models.find((model) => model.id === profile)?.label ??
          t("aiSettings.agents.unavailableModel"))
        : t("aiSettings.agents.inherit"),
    [models, t],
  );
  const revision = workspace.revision;
  const columns = useMemo<AdminColumn<Agent>[]>(
    () => [
      {
        id: "name",
        header: t("aiSettings.agents.name"),
        cell: (agent) => (
          <span className="font-medium">
            {agent.name || t("aiSettings.agents.unnamed")}
          </span>
        ),
      },
      {
        id: "version",
        header: t("aiSettings.agents.latestVersion"),
        cell: (agent) =>
          t("aiSettings.agents.versionNumber", { version: agent.version }),
      },
      {
        id: "visibility",
        header: t("aiSettings.agents.visibility"),
        cell: (agent) =>
          t(
            agent.sceneOnly
              ? "aiSettings.agents.sceneOnly"
              : "aiSettings.agents.workbenchEligible",
          ),
      },
      {
        id: "collaboration",
        header: t("aiSettings.agents.team.mode"),
        cell: (agent) =>
          t(`aiSettings.agents.team.${agent.collaboration ?? "solo"}`),
      },
      {
        id: "model",
        header: t("aiSettings.agents.model"),
        cell: (agent) => modelLabel(agent.modelProfile),
      },
      {
        id: "tools",
        header: t("aiSettings.agents.tools"),
        cell: (agent) =>
          agent.allTools
            ? t("aiSettings.agents.toolsAll")
            : agent.tools.length
              ? t("aiSettings.agents.toolsCount", { count: agent.tools.length })
              : t("aiSettings.agents.toolsNone"),
      },
      {
        id: "actions",
        header: t("admin:fields.actions"),
        cell: (agent) => (
          <RowActions
            actions={[
              {
                label: t("aiSettings.agents.versions"),
                icon: <History size={16} aria-hidden />,
                onClick: () => {
                  setEditor({ action: "view", id: agent.id });
                },
              },
              ...(canPublish
                ? [
                    {
                      label: t("aiSettings.agents.nextVersion"),
                      icon: <Plus size={16} aria-hidden />,
                      onClick: () =>
                        setEditor({ action: "publish", revision, agent }),
                    },
                  ]
                : []),
            ]}
          />
        ),
      },
    ],
    [canPublish, modelLabel, revision, t],
  );
  const history =
    editor?.action === "view"
      ? agents.filter((agent) => agent.id === editor.id)
      : [];
  const publishTitle =
    editor?.action === "publish" && editor.agent
      ? tr("nextVersion")
      : tr("newVersion");

  return (
    <Card render={<section aria-label={tr("listTitle")} />} variant="flush">
      {(current.length > 0 || search || canReadUsage || canPublish) && (
        <div className="table-toolbar flex-wrap">
          {(current.length > 0 || search) && (
            <ListSearch
              value={search}
              onChange={(value) =>
                setParams(
                  (previous) => {
                    const next = new URLSearchParams(previous);
                    if (value) next.set("agentQuery", value);
                    else next.delete("agentQuery");
                    return next;
                  },
                  { replace: true },
                )
              }
            />
          )}
          {(canReadUsage || canPublish) && (
            <div className="toolbar-right ml-auto flex-wrap">
              {canReadUsage && (
                <Link
                  className={buttonVariants({ variant: "outline" })}
                  to="/ai/usage"
                >
                  <ChartColumn aria-hidden /> {t("ai:usage.manageLink")}
                </Link>
              )}
              {canPublish && (
                <Button
                  type="button"
                  onClick={() => setEditor({ action: "publish", revision })}
                >
                  <Plus aria-hidden /> {tr("newVersion")}
                </Button>
              )}
            </div>
          )}
        </div>
      )}
      <DataTable
        key={keyword}
        rows={rows}
        columns={columns}
        emptyMessage={tr(current.length === 0 ? "empty" : "noAgentsFound")}
      />
      {editor && (
        <EditorDialog
          open
          onOpenChange={(open) => {
            if (!open) setEditor(undefined);
          }}
          title={editor.action === "view" ? tr("versions") : publishTitle}
          description={
            editor.action === "view" ? tr("versionsHint") : tr("publishHint")
          }
          wide
        >
          {editor.action === "view" && (
            <AgentVersionDetails
              history={history}
              agents={agents}
              modelLabel={modelLabel}
              canReadUsage={canReadUsage}
            />
          )}
          {editor.action === "publish" && (
            <AgentPublishForm
              workspace={workspace}
              agent={editor.agent}
              agents={agents}
              models={models}
              publish={(input, onError) =>
                emit(
                  "publish",
                  { ...input, baseRevision: editor.revision },
                  { onError },
                )
              }
              close={() => setEditor(undefined)}
            />
          )}
        </EditorDialog>
      )}
    </Card>
  );
}
