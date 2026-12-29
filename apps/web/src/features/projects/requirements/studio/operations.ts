import type { AddRequest } from "@/features/orchestration/draft";
import type { Edge, Flow, RequirementDocument as Doc, Step } from "../model";
import { nextCode, updateRow } from "../state";

const unique = (ids: string[]) => [...new Set(ids)];
function linkedStoryIds(flow: Flow, nodes: Step[]) {
  return flow.storyIds ?? unique(nodes.flatMap((s) => s.storyIds));
}

export function flowsByStory(flows: Flow[], steps: Step[]) {
  const index = new Map<string, Flow[]>();
  for (const flow of flows) {
    const nodes = flow.storyIds
      ? []
      : steps.filter((s) => s.flowId === flow.id);
    for (const id of new Set(linkedStoryIds(flow, nodes))) {
      const linked = index.get(id);
      if (linked) linked.push(flow);
      else index.set(id, [flow]);
    }
  }
  return index;
}

// A missing link collection means a pre-studio revision. An explicit empty
// collection is intentional, even after a user unlinks the last item.
export function prepareLibrary(doc: Doc): Doc {
  const owners = new Map(doc.fields.map((f) => [f.id, f.objectId]));
  const parents = new Map(doc.pages.map((p) => [p.id, p.parentId]));
  const steps = doc.steps.map((step) =>
    step.objectIds
      ? step
      : {
          ...step,
          objectIds: unique(
            step.fieldIds.flatMap((id) => owners.get(id) ?? []),
          ),
        },
  );
  const flows = doc.flows.map((flow) => {
    const nodes = steps.filter((s) => s.flowId === flow.id);
    const pages = new Set(nodes.flatMap((s) => s.pageIds));
    for (const id of pages) {
      const parent = parents.get(id);
      if (parent) pages.add(parent);
    }
    return {
      ...flow,
      appId: flow.appId ?? nodes[0]?.appId,
      storyIds: linkedStoryIds(flow, nodes),
      pageIds:
        flow.pageIds ??
        doc.pages.filter((p) => pages.has(p.id)).map((p) => p.id),
      objectIds:
        flow.objectIds ?? unique(nodes.flatMap((s) => s.objectIds ?? [])),
    };
  });
  return { ...doc, flows, steps };
}
export function linkStory(doc: Doc, flow: Flow, id: string, add: boolean) {
  const ids = flow.storyIds ?? [];
  const next = updateRow(doc, "flows", {
    ...flow,
    storyIds: add ? unique([...ids, id]) : ids.filter((x) => x !== id),
  });
  if (add) return next;
  return {
    ...next,
    steps: doc.steps.map((s) =>
      s.flowId === flow.id && s.storyIds.includes(id)
        ? { ...s, storyIds: s.storyIds.filter((x) => x !== id) }
        : s,
    ),
  };
}
export type NewNode = {
  name: string;
  description: string;
  role?: string;
  appId?: string;
};
function makeNode(doc: Doc, flow: Flow, row: NewNode): Step {
  return {
    id: nextCode(doc, "steps"),
    flowId: flow.id,
    appId: row.appId || flow.appId || "",
    name: row.name,
    description: row.description,
    role: row.role ?? "",
    version: "1.0",
    storyIds: [],
    objectIds: [],
    pageIds: [],
    fieldIds: [],
    edges: [],
  };
}
export function edge(to: string, condition = ""): Edge {
  return { id: crypto.randomUUID(), to, condition };
}
export function appendNodes(doc: Doc, flow: Flow, rows: NewNode[]) {
  const steps = doc.steps.slice();
  let prev = steps.map((s) => s.flowId).lastIndexOf(flow.id);
  const next = { ...doc, steps };
  for (const row of rows) {
    const node = makeNode(next, flow, row);
    if (prev >= 0 && !steps[prev].edges.length)
      steps[prev] = { ...steps[prev], edges: [edge(node.id)] };
    if (prev < 0) prev = steps.length - 1;
    steps.splice(++prev, 0, node);
  }
  return { doc: next, id: steps[prev].id };
}
export type SiblingSide = Extract<AddRequest, { kind: "sibling" }>["side"];

export function insertNode(
  doc: Doc,
  flow: Flow,
  row: NewNode,
  from: Step,
  route: string,
  condition: string,
  side?: SiblingSide,
) {
  const node = makeNode(doc, flow, row);
  const steps = doc.steps.slice();
  const parallel = route.startsWith("parallel:");
  const before =
    (parallel || route === "root") && (side === "left" || side === "top");
  const anchor = steps.findIndex((s) => s.id === from.id);
  if (route !== "root") {
    const source = parallel
      ? steps.findIndex(
          (s) => s.flowId === flow.id && "parallel:" + s.id === route,
        )
      : anchor;
    const edges = steps[source].edges.slice();
    const existing = edges.findIndex((e) => "edge:" + e.id === route);
    if (existing >= 0) {
      node.edges = [edge(edges[existing].to)];
      edges[existing] = { ...edges[existing], to: node.id };
    } else if (parallel && side) {
      // Keep all routes to the anchor intact, including repeated conditions.
      const targets = edges.map((e) => e.to);
      const at = before
        ? targets.indexOf(from.id)
        : targets.lastIndexOf(from.id) + 1;
      edges.splice(at, 0, edge(node.id, condition));
    } else {
      edges.push(edge(node.id, condition));
    }
    steps[source] = { ...steps[source], edges };
  }
  steps.splice(before ? anchor : anchor + 1, 0, node);
  return { doc: { ...doc, steps }, id: node.id };
}
export function removal(doc: Doc, node: Step) {
  const inbound = doc.steps.filter(
    (s) => s.id !== node.id && s.edges.some((e) => e.to === node.id),
  );
  const outgoing = node.edges.filter((e) => e.to !== node.id);
  const choices = outgoing.filter((e) => !inbound.some((s) => s.id === e.to));
  const confirm =
    outgoing.length > 1 ||
    inbound.some((s) => s.flowId !== node.flowId) ||
    outgoing.some(
      (e) => doc.steps.find((s) => s.id === e.to)?.flowId !== node.flowId,
    );
  function remove(join?: Edge) {
    const steps = doc.steps
      .filter((s) => s.id !== node.id)
      .map((s) => {
        if (!inbound.includes(s)) return s;
        const kept = s.edges.filter((e) => e.to !== node.id);
        const edges = s.edges.flatMap((e) => {
          if (e.to !== node.id) return [e];
          if (!join) return [];
          const condition = e.condition || join.condition;
          if (kept.some((x) => x.to === join.to && x.condition === condition))
            return [];
          const replacement = { ...e, to: join.to, condition };
          kept.push(replacement);
          return [replacement];
        });
        return { ...s, edges };
      });
    return { ...doc, steps };
  }
  return { inbound, choices, confirm, remove };
}
