import { useState, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { Pencil, Undo2 } from "lucide-react";
import type { AiConfigReadOutput } from "@/api/generated/capability-ai-config";
import { ApiError } from "@/api/client/request";
import { Alert } from "@/components/ui/alert";
import { Loading } from "@/components/shared/feedback";
import { errorText } from "@/lib/error-text";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  DataTable,
  EditorDialog,
  ListSearch,
  type AdminColumn,
} from "@/features/identity/shared";
import { useAiKey } from "@/features/ai/shared";
import { AgentVersionPicker } from "./ai-agent-version-picker";
import { AgentChangePreview, useSceneName } from "./ai-agent-preview";
import { SaveForm } from "./ai-model-settings-controls";
import type { ComponentRendererProps } from "./component-registry";

type Scene = NonNullable<AiConfigReadOutput["agentScenes"]>[number];
type SceneRow = Scene & {
  id: string;
  title: string;
  status: string;
  versionLabel: string;
};
type Draft = { scene: SceneRow; revision: number; ref: string };

function unboundStatus(scene: Scene) {
  if (scene.kind === "workbench") return "manual";
  if (scene.required) return "needsBinding";
  switch (scene.kind) {
    case "workflow":
      return "workflowStep";
    case "graph":
    case "knowledge":
      return "directModel";
    case "assistant":
      return scene.slot === "assistant:chat" ? "directModel" : "builtIn";
    case "event":
    case "automation":
      return "builtIn";
    default:
      return "original";
  }
}

export function AIAgentBindings({
  data,
  props,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const workspace = data as AiConfigReadOutput | undefined;
  if (!workspace) return <Loading />;
  return (
    <BindingEditor
      workspace={workspace}
      canBind={!readOnly && props.canBind === true}
      emit={emit}
    />
  );
}

function BindingEditor({
  workspace,
  canBind,
  emit,
}: {
  workspace: AiConfigReadOutput;
  canBind: boolean;
  emit: ComponentRendererProps["emit"];
}) {
  const { t } = useTranslation("governance");
  const tr = (key: string) => t("aiSettings.agents." + key);
  const sceneName = useSceneName();
  const client = useQueryClient();
  const statusKey = useAiKey("status");
  const [params, setParams] = useSearchParams();
  const search = params.get("sceneQuery") ?? "";
  const [draft, setDraft] = useState<Draft>();
  const [error, setError] = useState<string | ApiError>();
  const agents = useMemo(
    () =>
      new Map((workspace.agents ?? []).map((a) => [a.id + "@" + a.version, a])),
    [workspace.agents],
  );
  const rows = useMemo(() => {
    const keyword = search.trim().toLocaleLowerCase();
    return (workspace.agentScenes ?? [])
      .map((scene, index) => {
        const agent = scene.ref ? agents.get(scene.ref) : undefined;
        const status = scene.ref
          ? !agent
            ? "invalid"
            : scene.fixed
              ? "fixed"
              : "pinned"
          : unboundStatus(scene);
        return {
          ...scene,
          id: String(index),
          title: sceneName(scene),
          status: t("aiSettings.agents." + status),
          versionLabel: agent
            ? t("aiSettings.agents.namedVersion", {
                name: agent.name || t("aiSettings.agents.unnamed"),
                version: agent.version,
              })
            : scene.ref
              ? t("aiSettings.agents.unavailableAgent")
              : "—",
        };
      })
      .filter((row) =>
        [row.title, row.status, row.versionLabel].some((item) =>
          item.toLocaleLowerCase().includes(keyword),
        ),
      );
  }, [agents, workspace.agentScenes, search, sceneName, t]);
  const columns = useMemo<AdminColumn<SceneRow>[]>(
    () => [
      {
        id: "scene",
        header: t("aiSettings.agents.slot"),
        cell: (scene) => <span className="font-medium">{scene.title}</span>,
      },
      {
        id: "status",
        header: t("aiSettings.agents.bindingStatus"),
        cell: (scene) => scene.status,
      },
      {
        id: "version",
        header: t("aiSettings.agents.version"),
        cell: (scene) => scene.versionLabel,
      },
      ...(canBind
        ? [
            {
              id: "actions",
              header: t("aiSettings.agents.actions"),
              cell: (scene: SceneRow) =>
                !scene.fixed && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setDraft({
                        scene,
                        ref: scene.ref ?? "",
                        revision: workspace.revision,
                      });
                      setError(undefined);
                    }}
                  >
                    <Pencil aria-hidden />
                    {t("aiSettings.agents.editBinding")}
                  </Button>
                ),
            },
          ]
        : []),
    ],
    [canBind, t, workspace.revision],
  );
  const scene = draft?.scene;
  const current = agents.get(scene?.ref ?? "");
  const selected = agents.get(draft?.ref ?? "");
  const rollback =
    !!selected &&
    selected.id === current?.id &&
    selected.version < current.version;
  const conflict = draft?.revision !== workspace.revision;
  const excluded = useMemo(
    () =>
      new Set(
        [...agents]
          .filter(([, a]) => scene?.kind === "workbench" && a.sceneOnly)
          .map(([ref]) => ref),
      ),
    [agents, scene?.kind],
  );
  const update = (ref: string) => {
    if (draft) setDraft({ ...draft, ref });
    setError(undefined);
  };
  async function save() {
    if (!draft || conflict || (draft.ref && !selected)) return false;
    if ((draft.scene.ref ?? "") === draft.ref) {
      setError("bindingUnchanged");
      return false;
    }
    setError(undefined);
    const result = await emit(
      "bind",
      { baseRevision: draft.revision, slot: draft.scene.slot, ref: draft.ref },
      {
        onError: (code, cause) =>
          setError(
            code === "conflict" && !cause?.issue
              ? "conflict"
              : (cause ?? new ApiError(code, 400)),
          ),
      },
    );
    if (result !== true) {
      setError((previous) => previous ?? "error");
      return false;
    }
    setDraft(undefined);
    await client.invalidateQueries({ queryKey: statusKey });
    return true;
  }
  return (
    <Card render={<section aria-label={tr("bindings")} />} variant="flush">
      <div className="table-toolbar flex-wrap">
        <h2 className="text-base font-semibold">{tr("bindings")}</h2>
        <ListSearch
          value={search}
          onChange={(value) =>
            setParams(
              (previous) => {
                const next = new URLSearchParams(previous);
                if (value) next.set("sceneQuery", value);
                else next.delete("sceneQuery");
                return next;
              },
              { replace: true },
            )
          }
        />
      </div>
      <DataTable
        key={search}
        rows={rows}
        columns={columns}
        emptyMessage={tr(search ? "noScenes" : "unbound")}
      />
      {draft && scene && canBind && (
        <EditorDialog
          open
          title={scene.title}
          description={tr("slotHint")}
          wide
          onOpenChange={(open) => {
            if (!open) setDraft(undefined);
          }}
        >
          <SaveForm
            disabled={conflict}
            submitLabel={tr(rollback ? "rollback" : "saveBinding")}
            submit={save}
          >
            <p className="text-sm">
              {t("aiSettings.agents.currentBinding", {
                version: scene.ref ? scene.versionLabel : scene.status,
              })}
            </p>
            <AgentVersionPicker
              value={draft.ref}
              onChange={update}
              excluded={excluded}
              knownLabel={
                selected
                  ? t("aiSettings.agents.namedVersion", {
                      name: selected.name || tr("unnamed"),
                      version: selected.version,
                    })
                  : undefined
              }
            />
            {draft.ref !== (scene.ref ?? "") &&
              (!draft.ref ? (
                <Alert>
                  {tr(
                    scene.kind === "workbench" ? "clearDefault" : "clearImpact",
                  )}
                </Alert>
              ) : selected ? (
                <>
                  <AgentChangePreview
                    before={current}
                    after={selected}
                    workspace={workspace}
                    sceneKind={scene.kind}
                  />
                  {rollback && (
                    <p className="flex gap-2 text-sm">
                      <Undo2 aria-hidden className="size-4" />
                      {tr("rollbackHint")}
                    </p>
                  )}
                </>
              ) : (
                <Alert variant="destructive">{tr("conflict")}</Alert>
              ))}
            {(error || conflict) && (
              <Alert variant="destructive">
                {conflict
                  ? tr("conflict")
                  : error instanceof ApiError
                    ? errorText(error, t)
                    : error && tr(error)}
              </Alert>
            )}
          </SaveForm>
        </EditorDialog>
      )}
    </Card>
  );
}
