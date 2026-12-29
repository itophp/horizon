import { useState, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { Expand, Shrink } from "lucide-react";
import { GraphSurface } from "./graph-surface";
import { flowScene } from "./graph-canvas";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { projectGraph, type GraphMode, type Projection } from "./graph-model";
import type { GraphProps } from "./model";

export function RequirementGraph(props: GraphProps) {
  const { t } = useTranslation("projects");
  const [mode, setMode] = useState<GraphMode>("steps");
  const { doc, steps, highlightIds, selectedId, full, onFull } = props;
  const model = useMemo(
    () => projectGraph({ doc, steps, highlightIds, selectedId }, mode),
    [doc, steps, highlightIds, selectedId, mode],
  );
  const expand = full ? t("graph.split") : t("graph.full");
  return (
    <section className="requirement-graph" aria-label={t("graph.title")}>
      <header>
        {(["steps", "apps", "flows"] as const).map((tab) => (
          <Button
            key={tab}
            type="button"
            variant={mode === tab ? "secondary" : "ghost"}
            size="xs"
            aria-pressed={mode === tab}
            onClick={() => setMode(tab)}
          >
            {t("graph." + tab)}
          </Button>
        ))}
        <Button
          type="button"
          className="ml-auto"
          size="icon-sm"
          variant="ghost"
          aria-label={expand}
          title={expand}
          onClick={onFull}
        >
          {full ? <Shrink /> : <Expand />}
        </Button>
      </header>
      {model.nodes.length ? (
        <Diagram key={model.topology} model={model} mode={mode} {...props} />
      ) : (
        <p className="requirement-graph-status" role="status">
          {t("graph.empty")}
        </p>
      )}
    </section>
  );
}

function Diagram({
  model,
  mode,
  highlightIds,
  onSelect,
  onApp,
  onFlow,
  onEdit,
  full,
}: GraphProps & { model: Projection; mode: GraphMode }) {
  const { t } = useTranslation("projects");
  const [branchKey, setBranchKey] = useState<string>();
  const link = model.edges.find((edge) => edge.key === branchKey);
  const scene = useMemo(() => flowScene(model, mode, t), [model, mode, t]);

  function edit(id: string) {
    setBranchKey(undefined);
    onEdit(id, "edges");
  }
  function activate(key: string) {
    const node = model.nodes.find((node) => node.key === key);
    if (node) {
      const choose =
        mode === "steps" ? onSelect : mode === "apps" ? onApp : onFlow;
      choose(node.id);
      return;
    }
    const edge = model.edges.find((edge) => edge.key === key);
    if (!edge) return;
    if (edge.branches.length === 1) edit(edge.branches[0].from.id);
    else setBranchKey(key);
  }
  return (
    <>
      <GraphSurface model={scene} activate={activate} full={full} />
      <footer>
        {highlightIds.length === 0 ? (
          <span>{t("graph.noMatches")}</span>
        ) : (
          <>
            <span className="is-selected">{t("graph.selected")}</span>
            <span className="is-related">{t("graph.related")}</span>
            {model.edges.some((edge) => edge.crossFlow) && (
              <span className="is-cross">{t("graph.crossFlow")}</span>
            )}
          </>
        )}
      </footer>
      {link && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setBranchKey(undefined);
          }}
        >
          <DialogContent>
            <DialogTitle>{t("graph.choices")}</DialogTitle>
            <DialogDescription>
              {t("graph.handoffs", { total: link.branches.length })}
            </DialogDescription>
            <div className="grid max-h-[50vh] gap-2 overflow-auto p-1">
              {link.branches.map(({ from, to, edge }) => (
                <Button
                  type="button"
                  variant="outline"
                  key={JSON.stringify([from.id, edge.id])}
                  onClick={() => edit(from.id)}
                  className="h-auto flex-col items-start py-2 text-left whitespace-normal"
                >
                  <span>
                    {t("graph.branch", { from: from.name, to: to.name })}
                  </span>
                  {edge.condition && (
                    <span className="text-xs text-muted-foreground">
                      {edge.condition}
                    </span>
                  )}
                </Button>
              ))}
            </div>
          </DialogContent>
        </Dialog>
      )}
    </>
  );
}
