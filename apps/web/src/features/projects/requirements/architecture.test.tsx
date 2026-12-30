import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import {
  architectureRows,
  filterArchitecture,
  type ArchitectureProps,
} from "./architecture-data";
import { architectureScene } from "./architecture-scene";
import { architectureEn } from "./architecture-translations";
import { graphEn } from "./graph-translations";
import { ArchitectureView } from "./architecture";
import { emptyDocument } from "./model";

vi.mock("./graph-surface", () => ({ GraphSurface: () => null }));
const i18n = createInstance();
await i18n.init({
  lng: "en",
  resources: {
    en: { projects: { architecture: architectureEn, graph: graphEn } },
  },
});
const t = i18n.getFixedT("en", "projects");

function props(): ArchitectureProps {
  const doc = emptyDocument();
  const record = {
    version: "1",
    rule: "For review",
    source: "Interview",
    kind: "Text",
  };
  doc.apps = [{ id: "app", name: "Application", version: "1", group: "Work" }];
  doc.objects = ["Order", "Product"].map((name) => ({
    id: name,
    name,
    version: "1",
  }));
  doc.fields = [
    {
      ...record,
      id: "field",
      name: "Line item",
      objectId: "Order",
      refObjectId: "Product",
    },
    {
      ...record,
      id: "other",
      name: "Description",
      objectId: "Product",
      refObjectId: "",
    },
  ];
  const page = { ...record, appId: "app", role: "Reviewer" };
  doc.pages = [
    {
      ...page,
      id: "home",
      name: "Home",
      parentId: "",
      jumps: [],
      fieldIds: [],
    },
    {
      ...page,
      id: "view",
      name: "Preview",
      parentId: "home",
      jumps: [{ id: "jump", condition: "Back", to: "home" }],
      fieldIds: ["field"],
    },
  ];
  doc.stories = [
    {
      id: "story",
      name: "Review order",
      source: "",
      description: "",
      version: "1",
      acceptance: "",
    },
  ];
  const step = {
    version: "1",
    flowId: "f",
    appId: "app",
    role: "Reviewer",
    edges: [],
    storyIds: ["story"],
  };
  doc.steps = [
    {
      ...step,
      id: "s1",
      name: "Direct",
      pageIds: ["view"],
      fieldIds: ["field"],
    },
    {
      ...step,
      id: "s2",
      name: "Through page",
      pageIds: ["view"],
      fieldIds: [],
    },
    {
      ...step,
      id: "s3",
      name: "Filtered out",
      pageIds: [],
      fieldIds: ["field"],
    },
  ];
  return {
    doc,
    kind: "pages",
    steps: doc.steps.slice(0, 2),
    selectedId: "view",
    readOnly: false,
    layout: "both",
    onSelect: vi.fn(),
    onStep: vi.fn(),
    onRef: vi.fn(),
    onStory: vi.fn(),
    onChange: vi.fn(),
    onEdit: vi.fn(),
  };
}

it("keeps parentage separate from actions and opens the actual jump source", () => {
  const { doc, steps } = props();
  const rows = architectureRows(doc, steps, "pages");
  const ids = new Set(rows.map((row) => row.record.id));
  const tree = architectureScene(doc, "tree", rows[1], ids, t);
  expect(tree.model.edges.map((e) => e.title)).toEqual([
    "Application → Home",
    "Home → Preview",
  ]);
  const jumps = architectureScene(doc, "jumps", rows[1], ids, t);
  expect(jumps.model.edges.map((e) => e.title)).toEqual([
    "Preview → Home · Back",
  ]);
  expect(jumps.actions.get(jumps.model.edges[0].key)).toEqual({
    kind: "pages",
    id: "view",
    edit: true,
  });
});

it("traces direct and indirect references only through visible steps and retains unused fields", () => {
  const { doc, steps } = props();
  const rows = architectureRows(doc, steps, "fields");
  const ids = new Set(rows.map((row) => row.record.id));
  expect(rows).toHaveLength(2);
  expect(rows[0].direct.map((s) => s.id)).toEqual(["s1"]);
  expect(rows[0].indirect.map((s) => s.id)).toEqual(["s2"]);
  expect(rows[0].stories).toHaveLength(1);
  expect(filterArchitecture(rows, "review order")).toEqual([rows[0]]);
  const objects = architectureScene(doc, "objects", rows[0], ids, t);
  expect(objects.model.edges.map((e) => e.title)).toEqual([
    "Order → Product · Line item",
  ]);
  expect(objects.actions.get(objects.model.edges[0].key)).toEqual({
    kind: "fields",
    id: "field",
  });
  const impact = architectureScene(doc, "impact", rows[0], ids, t);
  expect(impact.model.nodes.map((n) => n.name)).not.toContain("Filtered out");
  expect(impact.model.edges.map((e) => e.title)).toEqual(
    expect.arrayContaining([
      "Line item → Preview",
      "Line item → Direct",
      "Preview → Through page",
      "Through page → Review order",
    ]),
  );
});

function view(state: ArchitectureProps) {
  return (
    <I18nextProvider i18n={i18n}>
      <ArchitectureView {...state} />
    </I18nextProvider>
  );
}

it("shares the keyboard and pointer splitter and keeps the current map when changing panes", async () => {
  const user = userEvent.setup();
  const state = props();
  const result = render(view(state));
  const separator = screen.getByRole("separator");
  separator.focus();
  await user.keyboard("{ArrowRight}");
  expect(separator).toHaveAttribute("aria-valuenow", "58");
  // jsdom has neither pointer capture nor layout.
  let pointer = -1;
  separator.setPointerCapture = (id) => {
    pointer = id;
  };
  separator.hasPointerCapture = (id) => id === pointer;
  vi.spyOn(separator.parentElement!, "getBoundingClientRect").mockReturnValue(
    new DOMRect(0, 0, 1000, 500),
  );
  await user.pointer([
    { target: separator, keys: "[MouseLeft>]" },
    { target: separator, coords: { x: 620, y: 50 } },
    "[/MouseLeft]",
  ]);
  expect(separator).toHaveAttribute("aria-valuenow", "62");
  await user.click(screen.getByRole("button", { name: architectureEn.jumps }));
  result.rerender(view({ ...state, layout: "table" }));
  expect(
    screen.queryByRole("button", { name: architectureEn.jumps }),
  ).not.toBeInTheDocument();
  result.rerender(view({ ...state, layout: "graph" }));
  expect(screen.queryByRole("table")).not.toBeInTheDocument();
  expect(
    screen.getByRole("button", { name: architectureEn.jumps }),
  ).toHaveAttribute("aria-pressed", "true");
});

it("edits one page cell, cancels text edits and respects the read-only baseline", async () => {
  const user = userEvent.setup();
  const state = props();
  const result = render(view(state));
  const name = () => screen.getByRole("button", { name: "Preview, Page name" });
  await user.dblClick(name());
  const input = screen.getByRole("textbox", { name: "Preview, Page name" });
  await user.clear(input);
  expect(screen.getByRole("alert")).toHaveTextContent(architectureEn.required);
  await user.type(input, "Updated{Enter}");
  expect(state.onChange).toHaveBeenCalledWith({
    ...state.doc,
    pages: [state.doc.pages[0], { ...state.doc.pages[1], name: "Updated" }],
  });
  await user.dblClick(name());
  await user.keyboard("cancel{Escape}");
  expect(state.onChange).toHaveBeenCalledTimes(1);
  result.rerender(view({ ...state, readOnly: true }));
  await user.dblClick(name());
  expect(
    screen.queryByRole("textbox", { name: "Preview, Page name" }),
  ).not.toBeInTheDocument();
});

it("links fields to pages, steps and stories and scopes search to the inventory", async () => {
  const user = userEvent.setup();
  const state = props();
  render(view({ ...state, kind: "fields", selectedId: "field" }));
  const trace = within(screen.getByRole("region", { name: "Line item" }));
  await user.click(trace.getByRole("button", { name: "Preview" }));
  expect(state.onRef).toHaveBeenCalledWith("pages", "view");
  await user.click(trace.getByRole("button", { name: "Through page" }));
  expect(state.onStep).toHaveBeenCalledWith("s2");
  await user.click(trace.getByRole("button", { name: "Review order" }));
  expect(state.onStory).toHaveBeenCalledWith("story");
  await user.type(screen.getByRole("searchbox"), "Review order");
  expect(
    screen.queryByRole("button", { name: "Description, Field name" }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: architectureEn.clear }));
  expect(
    screen.getByRole("button", { name: "Description, Field name" }),
  ).toBeInTheDocument();
});
