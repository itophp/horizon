import type { Diagram, DiagramEdge } from "./graph";

export function connectionId(edge: DiagramEdge) {
  return edge.display?.id ?? JSON.stringify([edge.from, edge.to, edge.kind]);
}

// Projected branches can share both endpoints. Keep Dagre's separate paths
// for them and for self-loops, leaving compiled workflow routing untouched.
export function separateConnections(edges: DiagramEdge[]) {
  const previous = new Map<string, string>();
  const separate = new Set<string>();
  for (const { from, to, display } of edges) {
    if (!display) continue;
    const pair = JSON.stringify([from, to]);
    const other = previous.get(pair);
    if (other !== undefined) separate.add(other);
    if (other !== undefined || from === to) separate.add(display.id);
    previous.set(pair, display.id);
  }
  return separate;
}

// A target's condition belongs only to the branch from its declared source.
// Other data/control edges entering or leaving that node have no predicate.
export function connectionCondition(diagram: Diagram, edge: DiagramEdge) {
  if (edge.kind !== "branch") return undefined;
  const when = diagram.nodes.find((node) => node.id === edge.to)?.when;
  return when?.from === edge.from ? when : undefined;
}

export function conditionValue(value: unknown) {
  return typeof value === "string" ? value : JSON.stringify(value);
}
