import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { DagreLayout } from "@antv/layout";
import { RequirementGraph } from "./graph";
import { arrange } from "./graph-canvas";
import { projectGraph } from "./graph-model";
import { graphEn, graphZh } from "./graph-translations";
import { emptyDocument, type GraphProps, type Step } from "./model";

const canvas = vi.hoisted(() => ({
  dispose: vi.fn(),
  fit: vi.fn(),
  zoom: vi.fn(),
  pan: vi.fn(),
  label: vi.fn(),
}));

// Render only X6's accessible cell surface in jsdom. Keep Dagre and the projection real.
vi.mock("@antv/x6", () => ({
  Graph: class {
    container: HTMLElement;
    constructor({ container }: { container: HTMLElement }) {
      this.container = container;
    }
    select?: (data: { cell: { id: string } }) => void;
    on(event: string, callback: (data: { cell: { id: string } }) => void) {
      if (event === "cell:click") this.select = callback;
    }
    addNode({ id }: { id: string }) {
      const cell = document.createElementNS("http://www.w3.org/2000/svg", "g");
      cell.id = id;
      cell.addEventListener("click", () => this.select?.({ cell: { id } }));
      this.container.append(cell);
    }
    addEdge({ id }: { id: string }) {
      this.addNode({ id });
    }
    getCellById(id: string) {
      const node = this.container.querySelector("#" + id)!;
      return {
        attr: ({ root }: { root: Record<string, string> }) => {
          for (const [key, value] of Object.entries(root))
            node.setAttribute(key, value);
        },
        isEdge: () => id.startsWith("e"),
        setLabels: canvas.label,
        getBBox: () => ({}),
      };
    }
    getGraphArea() {
      return { containsRect: () => true };
    }
    positionContent() {}
    zoomToFit = canvas.fit;
    zoom = canvas.zoom;
    translateBy = canvas.pan;
    dispose() {
      this.container.replaceChildren();
      canvas.dispose();
    }
  },
}));

const i18n = createInstance();
await i18n.init({
  lng: "en",
  resources: {
    en: { projects: { graph: graphEn } },
    "zh-CN": { projects: { graph: graphZh } },
  },
});
beforeEach(async () => {
  vi.clearAllMocks();
  await i18n.changeLanguage("en");
});

function step(
  id: string,
  appId: string,
  flowId: string,
  targets: string[] = [],
): Step {
  return {
    id,
    appId,
    flowId,
    name: "Step " + id,
    role: "Reviewer",
    version: "1",
    storyIds: [],
    fieldIds: [],
    pageIds: [],
    edges: targets.map((to, index) => ({
      id: "link-" + index,
      to,
      condition: "Choice " + id + index,
    })),
  };
}

function props(): GraphProps {
  const doc = emptyDocument();
  doc.apps = ["a", "b"].map((id) => ({
    id,
    name: "App " + id,
    version: "1",
    group: "Operations",
  }));
  doc.flows = ["x", "y"].map((id) => ({
    id,
    name: "Flow " + id,
    version: "1",
    featureIds: [],
  }));
  doc.steps = [
    step("1", "a", "x", ["2", "3"]),
    step("2", "b", "y", ["1"]),
    step("3", "a", "x", ["2"]),
    step("4", "b", "y"),
    step("5", "b", "y"),
  ];
  doc.steps[0].storyIds = ["shared"];
  doc.steps[3].storyIds = ["shared"];
  return {
    doc,
    steps: doc.steps,
    highlightIds: ["1"],
    selectedId: "1",
    full: false,
    onSelect: vi.fn(),
    onApp: vi.fn(),
    onFlow: vi.fn(),
    onEdit: vi.fn(),
    onFull: vi.fn(),
  };
}

it("follows real transitions only, includes one-hop dependencies and hides missing targets", () => {
  const state = props();
  state.steps = [state.steps[0]];
  state.steps[0].edges.push({
    id: "unknown",
    to: "missing",
    condition: "private",
  });
  const graph = projectGraph(state, "steps");
  expect(graph.nodes.map((node) => [node.id, node.dependency])).toEqual([
    ["1", false],
    ["2", true],
    ["3", true],
  ]);
  expect(graph.edges.map((edge) => edge.crossFlow)).toEqual([true, false]);
  expect(graph.nodes[1].steps).toEqual([]);
  const apps = projectGraph(state, "apps");
  expect(apps.nodes[0].steps).toHaveLength(1);
  expect(apps.edges).toHaveLength(1);
});

it("distinguishes matches, adjacent paths and shared stories without inventing edges", () => {
  const state = props();
  const graph = projectGraph(state, "steps");
  expect(
    graph.nodes.filter((node) => node.related).map((node) => node.id),
  ).toEqual(["2", "3", "4"]);
  expect(graph.edges.filter((edge) => edge.selected)).toHaveLength(3);
  expect(
    graph.nodes.filter((node) => node.muted).map((node) => node.id),
  ).toEqual(["5"]);
  const none = projectGraph(
    { ...state, selectedId: "", highlightIds: [] },
    "steps",
  );
  expect(none.nodes.every((node) => node.muted)).toBe(true);
  expect(none.topology).toBe(graph.topology);
});

it.each(["apps", "flows"] as const)(
  "aggregates %s by ordered endpoints without losing source branches",
  (mode) => {
    const graph = projectGraph(props(), mode);
    expect(
      graph.edges.map((edge) => edge.branches.map((branch) => branch.from.id)),
    ).toEqual([["1", "3"], ["2"]]);
    expect(graph.nodes.map((node) => node.steps.length)).toEqual([2, 3]);
    expect(graph.edges[0].source).toBe(graph.edges[1].target);
  },
);

it("routes parallel edges and self-loops separately using Dagre", async () => {
  const state = props();
  state.steps[0].edges.push(
    { id: "second", to: "2", condition: "retry" },
    { id: "loop", to: "1", condition: "repeat" },
  );
  const graph = projectGraph(state, "steps");
  const layout = await arrange(graph);
  const paths = new Map<string, unknown>();
  layout.forEachEdge((edge) => {
    paths.set(String(edge.id), edge.points);
  });
  expect(paths.size).toBe(6);
  expect(paths.get(graph.edges[0].key)).not.toEqual(
    paths.get(graph.edges[2].key),
  );
  expect(paths.get(graph.edges[3].key)).toHaveLength(7);
});

function view(state: GraphProps) {
  return (
    <I18nextProvider i18n={i18n}>
      <RequirementGraph {...state} />
    </I18nextProvider>
  );
}

it("syncs step and edge clicks, keyboard actions, renamed labels and selection without resetting zoom", async () => {
  const state = props();
  const user = userEvent.setup();
  const result = render(view(state));
  const first = await screen.findByRole("button", {
    name: /Step 1 · Reviewer/,
  });
  await user.click(first);
  expect(state.onSelect).toHaveBeenCalledWith("1");
  await user.click(screen.getByRole("button", { name: /Choice 10/ }));
  expect(state.onEdit).toHaveBeenCalledWith("1", "edges");
  first.focus();
  await user.keyboard("{Enter}{ArrowDown}");
  expect(state.onSelect).toHaveBeenCalledTimes(2);
  expect(canvas.pan).toHaveBeenCalledWith(0, -64);
  await user.click(screen.getByRole("button", { name: "Zoom in" }));
  expect(canvas.zoom).toHaveBeenCalled();
  const steps = state.steps.map((s) =>
    s.id === "2" ? { ...s, name: "Revised" } : s,
  );
  result.rerender(
    view({ ...state, doc: { ...state.doc, steps }, steps, selectedId: "2" }),
  );
  expect(
    screen.getByRole("button", { name: /Revised · Reviewer/ }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(first).toHaveAttribute("aria-pressed", "false");
  expect(canvas.dispose).not.toHaveBeenCalled();
  expect(canvas.fit).toHaveBeenCalledTimes(1);
  await user.click(screen.getByRole("button", { name: "Fit to canvas" }));
  await user.click(screen.getByRole("button", { name: "Expand diagram" }));
  expect(canvas.fit).toHaveBeenCalledTimes(2);
  expect(state.onFull).toHaveBeenCalled();
});

it("opens the selected handoff branch and drills down from either summary", async () => {
  const state = props();
  const user = userEvent.setup();
  render(view(state));
  await user.click(screen.getByRole("button", { name: "Applications" }));
  await user.click(
    await screen.findByRole("button", { name: /App b · Operations/ }),
  );
  expect(state.onApp).toHaveBeenCalledWith("b");
  await user.click(screen.getByRole("button", { name: /Handoffs 2/ }));
  expect(state.onEdit).not.toHaveBeenCalled();
  await user.click(await screen.findByRole("button", { name: /Choice 30/ }));
  expect(state.onEdit).toHaveBeenCalledWith("3", "edges");
  await user.click(screen.getByRole("button", { name: "System map" }));
  await user.click(
    await screen.findByRole("button", { name: /^Flow y · 1 · Steps 3/ }),
  );
  expect(state.onFlow).toHaveBeenCalledWith("y");
});

it("shows localized empty and error states without exposing internal exceptions", async () => {
  const state = props();
  const result = render(view({ ...state, steps: [] }));
  expect(screen.getByRole("status")).toHaveTextContent(graphEn.empty);
  await act(async () => {
    await i18n.changeLanguage("zh-CN");
  });
  expect(screen.getByRole("status")).toHaveTextContent(graphZh.empty);
  const failure = vi
    .spyOn(DagreLayout.prototype, "execute")
    .mockRejectedValueOnce(new Error("internal details"));
  try {
    result.rerender(view(state));
    expect(await screen.findByRole("alert")).toHaveTextContent(graphZh.error);
    expect(screen.queryByText("internal details")).not.toBeInTheDocument();
  } finally {
    failure.mockRestore();
  }
});
