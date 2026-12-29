import type { ComponentProps } from "react";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import type { WorkflowGraph } from "@/features/orchestration/graph";
import { projectTranslations } from "../../translations";
import { emptyDocument, type RequirementDocument, type Step } from "../model";
import { FlowDiagram, projectFlow } from "./flow-diagram";

// X6's native tools and layout are covered by orchestration/graph.test.tsx.
// Exercise this boundary with exactly the props its React component receives.
const graph = vi.hoisted(() =>
  vi.fn<(props: ComponentProps<typeof WorkflowGraph>) => null>(() => null),
);
vi.mock("@/features/orchestration/graph", () => ({ WorkflowGraph: graph }));
const current = () => graph.mock.lastCall![0];

const i18n = createInstance();
await i18n.init({ lng: "zh-CN", resources: projectTranslations });

function step(id: string, targets: string[], flowId = "local"): Step {
  return {
    id,
    name: id,
    flowId,
    appId: "oa",
    version: "1",
    role: "",
    storyIds: [],
    fieldIds: [],
    pageIds: [],
    edges: targets.map((to) => ({ id: "edge" + to, condition: "", to })),
  };
}
function draft(): RequirementDocument {
  return {
    ...emptyDocument(),
    apps: [{ id: "oa", name: "OA", version: "1", group: "" }],
    flows: [
      { id: "local", name: "Visitors", version: "1", featureIds: [] },
      { id: "other", name: "Reception", version: "1", featureIds: [] },
    ],
    steps: [
      { ...step("Apply", ["Check", "Reject"]), description: "Enter ID" },
      step("Check", ["Notify", "Apply"]),
      step("Reject", ["Notify"]),
      step("Notify", ["Meet"]),
      step("Meet", ["Leave"], "other"),
      step("Leave", [], "other"),
    ],
  };
}

it("retains explicit cycles, merges and disconnected steps, and shows only the first exit of another flow", () => {
  const doc = draft();
  doc.steps.push(step("Isolated", []));
  const { diagram } = projectFlow(doc, doc.flows[0]);
  expect(diagram.nodes.map((n) => n.id)).toEqual([
    "Apply",
    "Check",
    "Reject",
    "Notify",
    "Isolated",
    "Meet",
  ]);
  expect(diagram.nodes.at(-1)).toMatchObject({
    kind: "end",
    display: { title: "Meet", subtitle: "Reception" },
  });
  expect(diagram.edges.map(({ from, to }) => [from, to])).toEqual([
    ["Apply", "Check"],
    ["Apply", "Reject"],
    ["Check", "Notify"],
    ["Check", "Apply"],
    ["Reject", "Notify"],
    ["Notify", "Meet"],
  ]);
});

it("does not merge parallel conditions, a self loop or the same local edge ID on different steps", () => {
  const doc = draft();
  const raw = "接待人确认后通知前台并提示核验信息";
  doc.steps[0].edges.push(
    { id: "extra", condition: raw, to: "Check" },
    { id: "again", to: "Apply", condition: "retry" },
  );
  const { diagram, links } = projectFlow(doc, doc.flows[0]);
  expect(links.size).toBe(8);
  expect(diagram.edges[2]).toMatchObject({
    from: "Apply",
    to: "Check",
    kind: "branch",
    display: { label: raw },
  });
  expect(diagram.edges[3]).toMatchObject({
    from: "Apply",
    to: "Apply",
    kind: "branch",
  });
  expect(links.get(diagram.edges[2].display!.id)?.edge).toBe(
    doc.steps[0].edges[2],
  );
  expect(diagram.edges.filter((e) => e.to === "Meet")).toHaveLength(1);
  expect(doc.steps[3].edges).toEqual([
    { id: "edgeMeet", to: "Meet", condition: "" },
  ]);
});

it("preserves selection, direction and viewport across table clicks and omits all edit callbacks in read-only mode", async () => {
  const doc = draft();
  const onPick = vi.fn();
  const view = (selectedId: string) => (
    <I18nextProvider i18n={i18n}>
      <FlowDiagram
        doc={doc}
        flow={doc.flows[0]}
        selectedId={selectedId}
        onPick={onPick}
      />
    </I18nextProvider>
  );
  const { rerender } = render(view("Apply"));
  await waitFor(() => expect(current().selected).toBe("Apply"));
  const diagram = current().diagram;
  expect(current().onAdd).toBeUndefined();
  expect(current().onRemove).toBeUndefined();
  expect(current().revealSelection).toBe(true);
  expect(current().ariaLabel).toBe("Visitors流程图");
  act(() => current().onDirectionChange!("TB"));
  rerender(view("Notify"));
  expect(current().diagram).toBe(diagram);
  expect(current().direction).toBe("TB");
  expect(current().selected).toBe("Notify");
  current().onSelect!("Meet");
  expect(onPick).toHaveBeenCalledWith("Meet");
});

it("maps the selected connection and each hover tool back to the exact draft item", async () => {
  const doc = draft();
  const onPick = vi.fn(),
    onAction = vi.fn();
  doc.steps[0].edges.push({ id: "extra", to: "Check", condition: "Manual" });
  const view = (selectedEdge?: string) => (
    <I18nextProvider i18n={i18n}>
      <FlowDiagram
        doc={doc}
        flow={doc.flows[0]}
        selectedId="Apply"
        selectedEdge={selectedEdge}
        onPick={onPick}
        onAction={onAction}
      />
    </I18nextProvider>
  );
  const { rerender } = render(view());
  await waitFor(() => expect(current().onAdd).toBeDefined());
  const id = current().diagram.edges[2].display!.id;
  current().onAdd!({ kind: "insert", edgeId: id });
  current().onAdd!({ kind: "sibling", nodeId: "Check", side: "bottom" });
  current().onRemove!("Reject");
  expect(onAction.mock.calls).toEqual([
    [{ type: "insert", step: doc.steps[0], edgeId: "extra" }],
    [{ type: "add", step: doc.steps[1], side: "bottom" }],
    [{ type: "delete", step: doc.steps[2] }],
  ]);
  expect(onPick).not.toHaveBeenCalled();
  current().onSelectEdge!(id);
  expect(onPick).toHaveBeenCalledWith("Apply", id);
  rerender(view(id));
  expect(current().selectedEdge).toBe(id);
  expect(screen.getByText(/Apply → Check Manual/)).toBeVisible();
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "设置分支" }));
  expect(onAction).toHaveBeenLastCalledWith({
    type: "edit",
    step: doc.steps[0],
    edgeId: "extra",
  });
});

it("offers the first-step shortcut and passes role, module and long text literally to the shared card", async () => {
  const doc = draft(),
    onStart = vi.fn();
  const view = (steps: Step[]) => (
    <I18nextProvider i18n={i18n}>
      <FlowDiagram
        doc={{ ...doc, steps }}
        flow={doc.flows[0]}
        selectedId="A"
        onPick={vi.fn()}
        onStart={onStart}
        onAction={vi.fn()}
      />
    </I18nextProvider>
  );
  const { rerender, container } = render(view([]));
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "添加节点" }));
  expect(onStart).toHaveBeenCalledOnce();
  const name = "检查来访人的预约登记申请，第一步确认身份，第二步进行核验";
  rerender(
    view([
      {
        ...step("A", ["A"]),
        name,
        role: "接待人",
        description: "<script>alert(1)</script>",
      },
    ]),
  );
  await waitFor(() =>
    expect(current().diagram.nodes[0].display).toEqual({
      title: name,
      badge: "接待人",
      subtitle: "OA · <script>alert(1)</script>",
    }),
  );
  expect(container.querySelector("script")).toBeNull();
});
