import { DagreLayout } from "@antv/layout";
import type { Graph } from "@antv/x6";
import type { TFunction } from "i18next";
import type { GraphMode, Projection } from "./graph-model";

export interface CanvasScene {
  nodes: {
    key: string;
    name: string;
    detail: string;
    selected: boolean;
    related: boolean;
    muted: boolean;
    dependency: boolean;
  }[];
  edges: {
    key: string;
    source: string;
    target: string;
    label: string;
    title: string;
    selected: boolean;
    muted: boolean;
    dashed: boolean;
  }[];
  topology: string;
}

export function flowScene(
  model: Projection,
  mode: GraphMode,
  t: TFunction<"projects">,
): CanvasScene {
  const records = new Map(model.nodes.map((node) => [node.key, node.name]));
  const nodes = model.nodes.map((node) => {
    const count = node.dependency
      ? t("graph.dependency")
      : mode === "steps"
        ? ""
        : t("graph.count", { total: node.steps.length });
    return {
      ...node,
      detail: [node.detail, count].filter(Boolean).join(" · "),
    };
  });
  const edges = model.edges.map((link) => {
    const label =
      mode === "steps"
        ? link.branches[0].edge.condition
        : t("graph.handoffs", { total: link.branches.length });
    const title = [
      t("graph.branch", {
        from: records.get(link.source),
        to: records.get(link.target),
      }),
      label,
      link.crossFlow && t("graph.crossFlow"),
    ]
      .filter(Boolean)
      .join(" · ");
    return { ...link, label, title, dashed: link.crossFlow };
  });
  return { nodes, edges, topology: model.topology };
}

const width = 188;
const height = 60;
const caption = {
  refX: 14,
  textAnchor: "start",
  textVerticalAnchor: "middle",
  textWrap: { width: width - 28, height: 19, ellipsis: true },
  fontFamily: "inherit",
};

export async function arrange(model: {
  nodes: { key: string }[];
  edges: { key: string; source: string; target: string }[];
}) {
  const layout = new DagreLayout({
    rankdir: "TB",
    nodesep: 34,
    ranksep: 68,
    edgesep: 28,
    nodeSize: [width, height],
    edgeLabelSize: [90, 18],
    edgeLabelPos: "c",
  });
  await layout.execute({
    nodes: model.nodes.map((node) => ({ id: node.key })),
    edges: model.edges.map((link) => ({
      id: link.key,
      source: link.source,
      target: link.target,
    })),
  });
  return layout;
}

export function populate(graph: Graph, layout: DagreLayout) {
  layout.forEachNode(({ id, x, y }) => {
    graph.addNode({
      id: String(id),
      shape: "rect",
      x: x - width / 2,
      y: y - height / 2,
      width,
      height,
      zIndex: 2,
      markup: [
        { tagName: "rect", selector: "body" },
        { tagName: "text", selector: "name" },
        { tagName: "text", selector: "detail" },
      ],
      attrs: {
        body: { rx: 9, ry: 9 },
        name: {
          ...caption,
          refY: 21,
          fontSize: 14,
          fontWeight: 600,
          fill: "var(--app-ink)",
        },
        detail: {
          ...caption,
          refY: 41,
          fontSize: 12,
          fill: "var(--app-muted)",
        },
      },
    });
  });
  layout.forEachEdge(({ id, source, target, points }) => {
    // Dagre separates parallel decisions and self-loops. X6 clips the two endpoints.
    graph.addEdge({
      id: String(id),
      source: String(source),
      target: String(target),
      zIndex: 1,
      vertices: points?.slice(1, -1).map(([x, y]) => ({ x, y })),
      connector: { name: "rounded", args: { radius: 10 } },
      attrs: {
        wrap: { strokeWidth: 16, cursor: "pointer" },
        line: { targetMarker: { name: "block", width: 8, height: 6 } },
      },
    });
  });
  graph.zoomToFit({ padding: 24, maxScale: 1, minScale: 0.78 });
  graph.positionContent("top", { padding: 24 });
}

function accessible(key: string, title: string, muted: boolean) {
  return {
    role: "button",
    tabindex: 0,
    "data-flow-cell": key,
    "aria-label": title,
    title,
    cursor: "pointer",
    opacity: muted ? 0.4 : 1,
  };
}

export function paint(
  graph: Graph,
  model: CanvasScene,
  t: TFunction<"projects">,
) {
  for (const node of model.nodes) {
    const detail = node.detail;
    const title = [node.name, detail, node.related && t("graph.related")]
      .filter(Boolean)
      .join(" · ");
    graph.getCellById(node.key).attr({
      root: {
        ...accessible(node.key, title, node.muted),
        "aria-pressed": String(node.selected),
      },
      body: {
        fill: node.selected ? "var(--flow-tint)" : "var(--app-panel)",
        stroke:
          node.selected || node.related
            ? "var(--app-green)"
            : "var(--app-strong-line)",
        strokeWidth: node.selected ? 2.5 : 1.4,
        strokeDasharray: node.dependency ? "5 4" : "none",
      },
      name: { text: node.name, refY: detail ? 21 : height / 2 },
      detail: { text: detail },
    });
  }
  for (const link of model.edges) {
    const cell = graph.getCellById(link.key);
    if (!cell.isEdge()) continue;
    const { label, title } = link;
    cell.attr({
      root: accessible(link.key, title, link.muted),
      line: {
        stroke: link.selected ? "var(--app-green)" : "var(--app-muted)",
        strokeWidth: link.selected ? 2.5 : 1.3,
        strokeDasharray: link.dashed ? "6 4" : "none",
      },
    });
    cell.setLabels(
      label
        ? [
            {
              position: { distance: 0.5 },
              attrs: {
                label: {
                  text:
                    label.length > 12
                      ? Array.from(label).slice(0, 11).join("") + "…"
                      : label,
                  fill: link.selected ? "var(--app-green)" : "var(--app-ink)",
                  fontSize: 12,
                  cursor: "pointer",
                  pointerEvents: "auto",
                },
                body: {
                  fill: "var(--app-panel)",
                  stroke: "var(--app-line)",
                  rx: 4,
                  ry: 4,
                  cursor: "pointer",
                  pointerEvents: "auto",
                },
              },
            },
          ]
        : [],
    );
  }
}

export function reveal(graph: Graph, key: string) {
  const cell = graph.getCellById(key);
  if (cell && !graph.getGraphArea().containsRect(cell.getBBox()))
    graph.centerCell(cell);
}
