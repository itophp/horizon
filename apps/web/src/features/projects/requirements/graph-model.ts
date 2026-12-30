import type { Edge, GraphProps, Step } from "./model";

export type GraphMode = "steps" | "apps" | "flows";

export interface GraphNode {
  key: string;
  id: string;
  name: string;
  detail: string;
  steps: Step[];
  dependency: boolean;
  selected: boolean;
  related: boolean;
  muted: boolean;
}

interface Branch {
  from: Step;
  to: Step;
  edge: Edge;
}

export interface GraphLink {
  key: string;
  source: string;
  target: string;
  branches: Branch[];
  selected: boolean;
  muted: boolean;
  crossFlow: boolean;
}

export type Projection = ReturnType<typeof projectGraph>;

// Only saved transitions define paths. Related stories affect highlighting, never connectivity.
export function projectGraph(
  {
    doc,
    steps,
    highlightIds,
    selectedId,
  }: Pick<GraphProps, "doc" | "steps" | "highlightIds" | "selectedId">,
  mode: GraphMode,
) {
  const allSteps = new Map(doc.steps.map((step) => [step.id, step]));
  const apps = new Map(doc.apps.map((app) => [app.id, app]));
  const flows = new Map(doc.flows.map((flow) => [flow.id, flow]));
  const matches = new Set(highlightIds);
  const stories = new Set(allSteps.get(selectedId)?.storyIds);
  const byRecord = new Map<string, GraphNode>();
  const links = new Map<string, GraphLink>();

  function include(step: Step, dependency: boolean) {
    const app = apps.get(step.appId);
    const record =
      mode === "steps" ? step : mode === "apps" ? app : flows.get(step.flowId);
    if (!record) return;
    const existing = byRecord.get(record.id);
    if (existing) {
      if (!dependency) existing.steps.push(step);
      return existing;
    }
    const node: GraphNode = {
      key: "n" + byRecord.size,
      id: record.id,
      name: record.name,
      detail:
        mode === "steps"
          ? [step.role, app?.name].filter(Boolean).join(" · ")
          : "group" in record
            ? record.group
            : record.version,
      steps: dependency ? [] : [step],
      dependency,
      selected: false,
      related: false,
      muted: false,
    };
    byRecord.set(record.id, node);
    return node;
  }

  // Register the complete scope first. An external target is a single entry point,
  // not permission to walk its outgoing edges or count it as delivered work.
  const sourceNodes = new Map(
    steps.map((step) => [step.id, include(step, false)]),
  );
  for (const from of steps) {
    const source = sourceNodes.get(from.id);
    if (!source) continue;
    for (const edge of from.edges) {
      const to = allSteps.get(edge.to);
      if (!to) continue;
      const target = sourceNodes.get(to.id) ?? include(to, true);
      if (!target || (mode !== "steps" && target === source)) continue;
      const pair =
        mode === "steps"
          ? JSON.stringify([from.id, edge.id])
          : source.key + "/" + target.key;
      const branch = { from, to, edge };
      const previous = links.get(pair);
      if (previous) {
        previous.branches.push(branch);
        previous.crossFlow ||= from.flowId !== to.flowId;
      } else {
        links.set(pair, {
          key: "e" + links.size,
          source: source.key,
          target: target.key,
          branches: [branch],
          selected: false,
          muted: false,
          crossFlow: from.flowId !== to.flowId,
        });
      }
    }
  }
  const nodes = [...byRecord.values()];
  const edges = [...links.values()];
  const adjacent = new Set<string>();
  for (const edge of edges) {
    edge.selected = edge.branches.some(
      ({ from, to }) => from.id === selectedId || to.id === selectedId,
    );
    edge.muted =
      !edge.selected &&
      !edge.branches.some(
        ({ from, to }) => matches.has(from.id) || matches.has(to.id),
      );
    if (edge.selected) {
      adjacent.add(edge.source);
      adjacent.add(edge.target);
    }
  }
  for (const node of nodes) {
    node.selected = node.steps.some((step) => step.id === selectedId);
    node.related =
      !node.selected &&
      (adjacent.has(node.key) ||
        node.steps.some((step) =>
          step.storyIds.some((story) => stories.has(story)),
        ));
    node.muted =
      !node.selected &&
      !node.related &&
      !node.steps.some((step) => matches.has(step.id));
  }

  // Selection, edits to labels and filtering must not reset the reader's zoom and pan.
  const topology = JSON.stringify([
    mode,
    nodes.map((node) => node.id),
    edges.map((edge) => [edge.source, edge.target]),
  ]);
  return { nodes, edges, topology };
}
