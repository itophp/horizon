import { lazy, Suspense, useMemo, useState } from "react";
import { GitBranch, Plus, Workflow } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { AddRequest } from "@/features/orchestration/draft";
import type { Diagram, DiagramNode } from "@/features/orchestration/graph";
import "@/features/orchestration/orchestration.css";
import type { Edge, Flow, RequirementDocument, Step } from "../model";
import { useStudio } from "./i18n";
import type { Action } from "./node-dialog";

const WorkflowGraph = lazy(async () => ({
  default: (await import("@/features/orchestration/graph")).WorkflowGraph,
}));

// Keep the document's explicit links, including loops and distinct conditions
// leading to the same step. A handoff is a navigable exit in this flow.
export function projectFlow(
  { steps, flows, apps }: Pick<RequirementDocument, "steps" | "flows" | "apps">,
  flow: Flow,
) {
  const byId = new Map(steps.map((s) => [s.id, s]));
  const local = steps.filter((s) => s.flowId === flow.id);
  const exits = new Set<Step>();
  const links = new Map<string, { step: Step; edge: Edge; target: Step }>();
  const edges: Diagram["edges"] = [];
  for (const step of local) {
    for (const edge of step.edges) {
      const target = byId.get(edge.to)!;
      if (target.flowId !== flow.id) exits.add(target);
      const id = JSON.stringify([step.id, edge.id]);
      links.set(id, { step, edge, target });
      edges.push({
        from: step.id,
        to: edge.to,
        kind: edge.condition ? "branch" : "control",
        display: { id, label: edge.condition },
      });
    }
  }
  const nodes = [...local, ...exits].map((step): DiagramNode => {
    const external = exits.has(step);
    const app = apps.find((a) => a.id === step.appId);
    return {
      id: step.id,
      kind: external ? "end" : "step",
      compiled: true,
      display: {
        title: step.name,
        badge: external ? "↗" : step.role,
        subtitle: external
          ? flows.find((f) => f.id === step.flowId)!.name
          : [app?.name, step.description].filter(Boolean).join(" · "),
      },
    };
  });
  const diagram: Diagram = {
    name: flow.name,
    version: flow.version,
    hash: flow.id,
    nodes,
    edges,
  };
  return { diagram, links, byId };
}

interface FlowDiagramProps {
  doc: RequirementDocument;
  flow: Flow;
  selectedId: string;
  selectedEdge?: string;
  onPick: (stepId: string, edgeId?: string) => void;
  onAction?: (action: Action) => void;
  onStart?: () => void;
}

export function FlowDiagram({
  doc: { steps, flows, apps },
  flow,
  selectedId,
  selectedEdge,
  onPick,
  onAction,
  onStart,
}: FlowDiagramProps) {
  const t = useStudio();
  const [direction, setDirection] = useState<"LR" | "TB">("LR");
  const { diagram, links, byId } = useMemo(
    () => projectFlow({ steps, flows, apps }, flow),
    [steps, flows, apps, flow],
  );
  const step = byId.get(selectedId);
  const link = selectedEdge && links.get(selectedEdge);
  function add(request: AddRequest) {
    if (request.kind === "sibling") {
      onAction?.({
        type: "add",
        step: byId.get(request.nodeId)!,
        side: request.side,
      });
    } else {
      const { step, edge } = links.get(request.edgeId)!;
      onAction?.({ type: "insert", step, edgeId: edge.id });
    }
  }
  return (
    <Card
      size="sm"
      variant="flush"
      render={<section />}
      className="workflow-workbench oa-flow-diagram"
      aria-label={t("diagramHeading")}
    >
      <div className="oa-bar">
        <Workflow aria-hidden="true" />
        <strong>{t("diagramHeading")}</strong>
        {link && (
          <small className="oa-link-label" title={link.edge.condition}>
            {t("diagramLink", { from: link.step.name, to: link.target.name })}{" "}
            {link.edge.condition}
          </small>
        )}
        {step && onAction && (
          <Button
            variant="ghost"
            size="sm"
            type="button"
            className="oa-action oa-end"
            onClick={() =>
              onAction({
                type: "edit",
                step,
                edgeId: link ? link.edge.id : undefined,
              })
            }
          >
            <GitBranch />
            {t("branches")}
          </Button>
        )}
      </div>
      {diagram.nodes.length ? (
        <Suspense
          fallback={
            <div className="oa-empty" role="status">
              {t("diagramLoading")}
            </div>
          }
        >
          <WorkflowGraph
            diagram={diagram}
            ariaLabel={t("diagramCanvas", { flow: flow.name })}
            direction={direction}
            onDirectionChange={setDirection}
            selected={selectedId}
            revealSelection
            selectedEdge={selectedEdge}
            onSelect={onPick}
            onSelectEdge={(id) => onPick(links.get(id)!.step.id, id)}
            onAdd={onAction && add}
            onRemove={
              onAction &&
              ((id) => onAction({ type: "delete", step: byId.get(id)! }))
            }
          />
        </Suspense>
      ) : (
        <div className="oa-empty">
          {t("diagramEmpty")}
          {onStart && (
            <Button type="button" size="xs" variant="outline" onClick={onStart}>
              <Plus />
              {t("diagramStart")}
            </Button>
          )}
        </div>
      )}
    </Card>
  );
}
