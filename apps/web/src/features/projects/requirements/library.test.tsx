import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ComponentProps } from "react";
import type { WorkflowGraph } from "@/features/orchestration/graph";
import { act, render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  createMemoryRouter,
  RouterProvider,
  useSearchParams,
} from "react-router";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { projectTranslations } from "../translations";
import { librarySchema } from "./model";
import { StoryLibrary } from "./library";

// The actual canvas maps X6 tools to these callbacks in orchestration/graph.test.tsx.
const graph = vi.hoisted(() =>
  vi.fn<(props: ComponentProps<typeof WorkflowGraph>) => null>(() => null),
);
vi.mock("@/features/orchestration/graph", () => ({ WorkflowGraph: graph }));
const canvas = () => graph.mock.lastCall![0];
beforeEach(() => {
  graph.mockClear();
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
});
const en = createInstance();
await en.init({ lng: "en", resources: projectTranslations });
async function synced() {
  expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();
  await screen.findByText("Saved", {}, { timeout: 3000 });
}
function mount(writable = true, initial = "", view?: "stories" | "flows") {
  let document = initial;
  let revision = initial ? 1 : 0;
  const emit = vi.fn<ComponentRendererProps["emit"]>(
    async (event, input, options) => {
      if (event === "load") options?.onResult?.({ revision, document });
      if (event === "save") {
        document = (input as { document: string }).document;
        revision = (input as { expectedRevision: number }).expectedRevision + 1;
        options?.onResult?.({ revision });
      }
      return true;
    },
  );
  const permissions = ["project.requirement.libraryGet"];
  if (writable) permissions.push("project.requirement.librarySave");
  const router = createMemoryRouter([
    {
      path: "/",
      Component: function ProjectTab() {
        const [params] = useSearchParams();
        return (
          <PresentationPermissions.Provider value={permissions}>
            <StoryLibrary
              data={{ id: 1, status: "active" }}
              readOnly={false}
              props={{
                view: params.get("tab") === "requirements" ? "flows" : view,
              }}
              emit={emit}
            />
          </PresentationPermissions.Provider>
        );
      },
    },
  ]);
  render(
    <I18nextProvider i18n={en}>
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return {
    emit,
    router,
    user: userEvent.setup(),
    doc: () => librarySchema.parse(JSON.parse(document)),
  };
}
it("starts with a story and carries its requirement into a new process without a plan", async () => {
  const { emit, user, doc } = mount();
  const click = async (name: string) =>
    user.click(await screen.findByRole("button", { name }));
  const dialog = () => within(screen.getByRole("dialog"));
  const type = async (name: string, text: string) =>
    user.type(dialog().getByRole("textbox", { name }), text);
  await click("New story");
  expect(screen.queryByText("Project plan")).toBeNull();
  await type("Story title", "Visitor access");
  await type("Story narrative", "I need to check in");
  await click("Confirm");
  await click("Add requirement");
  expect(
    dialog().getByRole("checkbox", { name: /Visitor access/ }),
  ).toBeChecked();
  await type("Requirement name", "Check arrivals");
  await type("Full requirements (Markdown)", "## Display pending visits");
  await click("Confirm");
  await click("New process");
  expect(
    dialog().getByRole("checkbox", { name: /Check arrivals/ }),
  ).toBeChecked();
  await type("Process name", "Check in");
  await type("First step", "Confirm visit");
  await type("New app name", "Reception");
  await click("Confirm");
  expect(
    await screen.findByRole("gridcell", { name: "S01, Step" }),
  ).toHaveTextContent("Confirm visit");
  await synced();
  expect(emit.mock.calls.length).toBeGreaterThan(1);
  expect(emit.mock.calls.map(([name]) => name)).toEqual([
    "load",
    ...Array(emit.mock.calls.length - 1).fill("save"),
  ]);
  expect(emit.mock.calls[1][1]).not.toHaveProperty("planId");
  const saved = doc();
  expect(saved.features[0]).toMatchObject({
    storyIds: ["US-001"],
    description: "## Display pending visits",
  });
  expect(saved.features[0]).not.toHaveProperty("status");
  expect(saved.flows[0].featureIds).toEqual([saved.features[0].id]);
  expect(saved.steps[0]).toMatchObject({
    storyIds: ["US-001"],
    appId: saved.apps[0].id,
    flowId: saved.flows[0].id,
  });
}, 18000);
it("never requests a plan or permits edits for a read-only member", async () => {
  const { emit } = mount(false);
  await screen.findByText("No stories yet");
  expect(emit.mock.calls.map(([name]) => name)).toEqual(["load"]);
  expect(screen.queryByRole("button", { name: "New story" })).toBeNull();
});
function analysis() {
  const row = (id: string) => ({ id, name: id, version: "1" });
  const doc = {
    schemaVersion: 1,
    features: [],
    apps: [{ ...row("Visitors"), group: "" }],
    flows: [{ ...row("Reception"), featureIds: [] }],
    stories: [
      {
        ...row("Guest pass"),
        source: "interview",
        description: "Private narrative",
        acceptance: "checked",
      },
      { ...row("Badge"), source: "", description: "", acceptance: "" },
    ],
    pages: [
      {
        ...row("Details"),
        appId: "Visitors",
        role: "",
        kind: "page",
        rule: "**Visit**",
        source: "",
        parentId: "",
        jumps: [],
        fieldIds: [],
      },
    ],
    steps: ["Submit", "Review"].map((name, i) => ({
      ...row(name),
      flowId: "Reception",
      appId: "Visitors",
      storyIds: i ? [] : ["Guest pass"],
      pageIds: i ? [] : ["Details"],
      fieldIds: [],
      role: "HR",
      edges: i ? [] : [{ id: "e", condition: "sent", to: "Review" }],
    })),
    fields: [],
    objects: [],
  };
  return JSON.stringify(doc);
}
it("can record and save the first story before creating any module, process or plan", async () => {
  const { user, doc, emit } = mount(true, "", "stories");
  const name = await screen.findByRole("textbox", { name: "Story title" });
  expect(screen.queryByRole("region", { name: "Flowchart" })).toBeNull();
  expect(screen.getByRole("button", { name: "New module" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "New process" })).toBeNull();
  await user.type(name, "First interview{Enter}");
  await user.click(screen.getByRole("button", { name: "Undo" }));
  expect(screen.queryByText("First interview")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Redo" }));
  await synced();
  expect(emit.mock.calls[0][0]).toBe("load");

  expect(emit.mock.calls[1][1]).toMatchObject({ expectedRevision: 0 });
  expect(emit.mock.calls[1][1]).not.toHaveProperty("planId");
  expect(doc()).toMatchObject({
    stories: [{ name: "First interview" }],
    apps: [],
    flows: [],
    steps: [],
    features: [],
  });
});
it("protects a partially typed story on tab change and saves the added row automatically", async () => {
  const { user, doc, router, emit } = mount(true, "", "stories");
  const name = await screen.findByRole("textbox", { name: "Story title" });
  await user.type(screen.getByRole("textbox", { name: "Role" }), "Visitor");
  await user.click(screen.getByRole("button", { name: "Add" }));
  await waitFor(() => expect(name).toHaveAttribute("aria-invalid", "true"));
  expect(emit).toHaveBeenCalledTimes(1);
  await user.type(name, "Check in");
  await act(async () => {
    await router.navigate("/?tab=requirements");
  });
  await user.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "Cancel",
    }),
  );
  expect(name).toHaveValue("Check in");
  await user.click(screen.getByRole("button", { name: "Add" }));
  await synced();
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(doc().stories).toMatchObject([{ name: "Check in", role: "Visitor" }]);
  expect(
    await screen.findByRole("textbox", { name: "Story title" }),
  ).toHaveValue("");
  expect(screen.getByText("Saved")).toBeTruthy();
});
it("saves a story with a new primary module but no process, and can clear that module later", async () => {
  const { user, doc, emit } = mount(true, "", "stories");
  const title = await screen.findByRole("textbox", { name: "Story title" });
  await user.type(title, "Request access");
  await user.click(screen.getByRole("button", { name: "New module" }));
  await user.type(
    screen.getByRole("textbox", { name: "Module name" }),
    "Security",
  );
  await user.click(screen.getByRole("button", { name: "Create" }));
  expect(screen.getByRole("button", { name: "Security" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  expect(title).toHaveValue("Request access");
  await user.click(screen.getByRole("button", { name: "Add" }));
  await synced();
  expect(emit.mock.calls[1][0]).toBe("save");
  expect(doc().apps).toMatchObject([{ name: "Security" }]);
  expect(doc().stories).toMatchObject([{ appId: doc().apps[0].id }]);
  expect(doc().flows).toEqual([]);
  await user.click(
    await screen.findByRole("button", { name: "View story Request access" }),
  );
  const select = await screen.findByRole("combobox", {
    name: "Business module for Request access",
  });
  await user.selectOptions(select, "");
  await synced();
  expect(emit.mock.calls.at(-1)?.[0]).toBe("save");
  expect(doc().stories[0]).not.toHaveProperty("appId");
  expect(doc().apps).toHaveLength(1);
});
it("undoes a story and its module independently and restores the all-stories selection", async () => {
  const { user } = mount(true, "", "stories");
  const click = async (name: string) =>
    user.click(await screen.findByRole("button", { name }));
  await click("New module");
  await user.type(
    screen.getByRole("textbox", { name: "Module name" }),
    "Front desk",
  );
  await click("Create");
  await user.type(
    screen.getByRole("textbox", { name: "Story title" }),
    "Visitor request",
  );
  await user.type(
    screen.getByRole("textbox", { name: "Story narrative" }),
    "Record arrival{Enter}",
  );
  await click("View story Visitor request");
  expect(
    screen.getByRole("combobox", {
      name: "Business module for Visitor request",
    }),
  ).toHaveDisplayValue("Front desk");
  await click("Undo");
  expect(screen.queryByText("Visitor request")).toBeNull();
  expect(screen.getByRole("button", { name: "Front desk" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  await click("Undo");
  expect(screen.queryByRole("button", { name: "Front desk" })).toBeNull();
  expect(screen.getByRole("button", { name: "All stories" })).toHaveAttribute(
    "aria-current",
    "true",
  );
});
it("leaves existing process data unchanged when a story is added in the project tab", async () => {
  const initial = JSON.parse(analysis());
  const { user, doc, emit } = mount(true, JSON.stringify(initial), "stories");
  const name = await screen.findByRole("textbox", { name: "Story title" });
  expect(screen.getByRole("link", { name: "Reception" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Link stories" })).toBeNull();
  await user.click(name);
  await user.paste(
    "Another visit\tGuest\tInvitation\nDeliver a parcel\tCourier\tCheck in",
  );
  await synced();
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(doc().stories).toHaveLength(4);
  expect({ ...doc(), stories: initial.stories }).toEqual(initial);
});
it("opens the selected process from a read-only story with legacy and explicit links", async () => {
  const initial = JSON.parse(analysis());
  const id = "f/2 & more";
  initial.flows.push({
    ...initial.flows[0],
    id,
    name: "Badge check",
    appId: "Visitors",
    storyIds: ["Guest pass"],
  });
  initial.steps.push({
    ...initial.steps[1],
    id: "Validate",
    name: "Validate",
    flowId: id,
  });
  const { user, router, emit } = mount(
    false,
    JSON.stringify(initial),
    "stories",
  );
  const second = await screen.findByRole("link", { name: "Badge check" });
  expect(screen.getAllByRole("link")).toHaveLength(2);
  await user.click(second);
  expect(new URLSearchParams(router.state.location.search).get("flowId")).toBe(
    id,
  );
  expect(
    await screen.findByRole("button", { name: "Badge check" }),
  ).toHaveAttribute("aria-current", "true");
  expect(canvas().selected).toBe("Validate");
  expect(emit.mock.calls.every(([event]) => event === "load")).toBe(true);
});
it("respects an explicit empty link list even if a step still references the story", async () => {
  const initial = JSON.parse(analysis());
  initial.flows[0].storyIds = [];
  const { user } = mount(false, JSON.stringify(initial), "stories");
  await user.click(
    await screen.findByRole("button", { name: "Unlinked stories only" }),
  );
  expect(screen.getByText("Guest pass")).toBeTruthy();
  expect(screen.queryByRole("link")).toBeNull();
});
it("keeps the independent story table read only without librarySave", async () => {
  const { emit } = mount(false, analysis(), "stories");
  await screen.findByRole("table", { name: "Manage stories" });
  expect(screen.queryByRole("textbox", { name: "Story title" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Save changes" })).toBeNull();
  expect(emit).toHaveBeenCalledTimes(1);
});
it("keeps process links across pages, combined filters and the selected list", async () => {
  const initial = JSON.parse(analysis());
  for (let i = 1; i <= 24; i++) {
    initial.stories.push({
      ...initial.stories[1],
      id: "s" + i,
      name: "Visit " + i,
      role: i % 2 ? "Guest" : "Guard",
      appId: i > 10 ? "Visitors" : undefined,
      description: i === 24 ? "Scan ticket" : "Ticket",
    });
  }
  const { user, doc } = mount(true, JSON.stringify(initial), "flows");
  await user.click(await screen.findByRole("button", { name: "Link stories" }));
  const picker = within(await screen.findByRole("dialog"));
  const click = (name: string) =>
    user.click(picker.getByRole("button", { name }));
  expect(picker.getAllByRole("checkbox")).toHaveLength(20);
  await click("Next page");
  await user.click(picker.getByRole("checkbox", { name: /Visit 24/ }));
  await user.selectOptions(
    picker.getByRole("combobox", { name: "Business module" }),
    "Visitors",
  );
  await user.selectOptions(
    picker.getByRole("combobox", { name: "Filter by role" }),
    "Guard",
  );
  expect(picker.getAllByRole("checkbox")).toHaveLength(7);
  await user.type(picker.getByRole("searchbox"), "scan");
  expect(picker.getAllByRole("checkbox")).toHaveLength(1);
  expect(picker.getByRole("checkbox", { name: /Visit 24/ })).toBeChecked();
  await click("Clear filters");
  await click("Selected 2");
  expect(picker.getAllByRole("checkbox")).toHaveLength(2);
  await user.click(picker.getByRole("checkbox", { name: /Guest pass/ }));
  expect(picker.getAllByRole("checkbox")).toHaveLength(1);
  await click("Not selected 25");
  expect(
    picker.getByRole("checkbox", { name: /Guest pass/ }),
  ).not.toBeChecked();
  await click("Done");
  await synced();
  expect(doc().flows[0].storyIds).toEqual(["s24"]);
  expect(doc().steps[0].storyIds).toEqual([]);
});
it("only links existing stories on explicit selection in the process view", async () => {
  const { user, emit, doc } = mount(true, analysis(), "flows");
  await user.click(await screen.findByRole("button", { name: "Link stories" }));
  expect(screen.queryByRole("button", { name: "New story" })).toBeNull();
  const badge = screen.getByRole("checkbox", { name: /Badge/ });
  expect(badge).not.toBeChecked();
  await user.click(badge);
  await synced();
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(doc().flows[0].storyIds).toEqual(["Guest pass", "Badge"]);
  expect(doc().stories).toEqual(JSON.parse(analysis()).stories);
});
it("edits the real library through a single process, keeps roles independent and persists flow links and inserted steps", async () => {
  const { user, doc, emit } = mount(true, analysis());
  const click = async (name: string | RegExp) =>
    user.click(await screen.findByRole("button", { name }));
  await click("Role for Guest pass");
  await user.type(
    screen.getByRole("textbox", { name: "Role for Guest pass" }),
    "Visitor{Enter}",
  );
  expect(screen.queryByText("Private narrative")).toBeNull();
  await click("Link stories");
  await user.click(screen.getByRole("checkbox", { name: /Badge/ }));
  await click("Done");
  await waitFor(() => expect(canvas().diagram.edges).toHaveLength(1));
  act(() =>
    canvas().onAdd!({
      kind: "insert",
      edgeId: canvas().diagram.edges[0].display!.id,
    }),
  );
  const dialog = within(screen.getByRole("dialog"));
  await user.type(dialog.getByRole("textbox", { name: "Step" }), "Validate");
  await user.click(dialog.getByRole("button", { name: "Insert step" }));
  expect(
    await screen.findByRole("gridcell", { name: "S01, Step" }),
  ).toHaveTextContent("Validate");
  expect(canvas().selected).toBe("S01");
  expect(canvas().diagram.edges[0]).toMatchObject({
    from: "Submit",
    to: "S01",
    display: { label: "sent" },
  });
  act(() => canvas().onSelect!("Submit"));
  expect(
    screen.getByRole("gridcell", { name: "Submit, Step" }).parentElement,
  ).toHaveAttribute("aria-selected", "true");
  await synced();
  expect(emit.mock.calls.at(-1)?.[0]).toBe("save");
  const saved = doc();
  expect(saved.stories[0]).toMatchObject({
    role: "Visitor",
    description: "Private narrative",
  });
  expect(saved.flows[0]).toMatchObject({
    appId: "Visitors",
    storyIds: ["Guest pass", "Badge"],
    pageIds: ["Details"],
  });
  expect(saved.steps[0]).toMatchObject({
    role: "HR",
    edges: [{ to: "S01", condition: "sent" }],
  });
  expect(saved.steps[1].edges[0].to).toBe("Review");
  expect(emit.mock.calls[1][1]).toMatchObject({ expectedRevision: 1 });
}, 18000);
it("allows navigation without edit commands in a populated read-only process", async () => {
  const { emit } = mount(false, analysis());
  await waitFor(() =>
    expect(canvas().diagram.nodes.map((n) => n.id)).toEqual([
      "Submit",
      "Review",
    ]),
  );
  expect(canvas().onAdd).toBeUndefined();
  expect(canvas().onRemove).toBeUndefined();
  act(() => canvas().onSelect!("Review"));
  expect(
    screen.getByRole("gridcell", { name: "Review, Step" }).parentElement,
  ).toHaveAttribute("aria-selected", "true");
  expect(
    screen.queryByRole("button", {
      name: /Save changes|Delete step|Link stories|Edit branches|New process/,
    }),
  ).toBeNull();
  expect(emit).toHaveBeenCalledTimes(1);
});
it("creates a module and an empty process, drafts a story, pastes a flow and adds a suggested page after review", async () => {
  const { user, doc } = mount();
  const click = async (name: string | RegExp) =>
    user.click(await screen.findByRole("button", { name }));
  const dialog = () => within(screen.getByRole("dialog"));
  await user.click(
    (await screen.findAllByRole("button", { name: "New module" })).at(-1)!,
  );
  await user.type(
    dialog().getByRole("textbox", { name: "Module name" }),
    "Front desk",
  );
  await click("Create");
  const name = await screen.findByRole("textbox", { name: "Process name" });
  expect(name).toHaveValue("");
  await user.type(name, "Sign in");
  await click("Create");
  await click("Link stories");
  await click("New story");
  await user.type(
    dialog().getByRole("textbox", { name: "Story title" }),
    "Reception",
  );
  await user.type(dialog().getByRole("textbox", { name: "Role" }), "Guard");
  await click("Confirm");
  await user.keyboard("{Escape}");
  await click("Link stories");
  const reception = await screen.findByRole("checkbox", { name: /Reception/ });
  expect(reception).not.toBeChecked();
  await user.click(reception);
  await click("Done");
  expect(
    await screen.findByRole("button", { name: "Role for Reception" }),
  ).toHaveTextContent("Guard");
  await user.click(screen.getByRole("textbox", { name: "Add step" }));
  await user.paste(
    "Arrive\tShow pass\tGuest\tFront desk\nVerify\tCheck ID\tGuard\tFront desk",
  );
  await waitFor(() => expect(canvas().diagram.nodes).toHaveLength(2));
  const verify = canvas().diagram.nodes[1];
  expect(verify.display).toMatchObject({
    title: "Verify",
    badge: "Guard",
    subtitle: "Front desk · Check ID",
  });
  expect(canvas().selected).toBe(verify.id);
  // Focus leaves the paste input when the user clicks a native canvas tool.
  await user.click(screen.getByRole("region", { name: "Flowchart" }));
  act(() => canvas().onRemove!(verify.id));
  expect(canvas().diagram.nodes).toHaveLength(1);
  expect(
    screen.queryByRole("gridcell", { name: verify.id + ", Step" }),
  ).toBeNull();
  await user.keyboard("{Control>}z{/Control}");
  expect(canvas().diagram.nodes[1]).toEqual(verify);
  expect(
    screen.getByRole("gridcell", { name: verify.id + ", Step" }),
  ).toHaveTextContent("Verify");
  await click("AI assist");
  await click("Pages");
  const prompt = dialog().getByRole("textbox", { name: /Describe the work/ });
  await user.clear(prompt);
  await user.click(prompt);
  await user.paste("Sign in page\t**Show pass**");
  await click("Draft suggestions");
  expect(dialog().getByRole("textbox", { name: "Suggested name" })).toHaveValue(
    "Sign in page",
  );
  await click("Add selected");
  expect(
    await screen.findByRole("button", { name: "Edit name of Sign in page" }),
  ).toBeVisible();
  await synced();
  await waitFor(() => expect(doc().steps).toHaveLength(2));
  const saved = doc();
  expect(saved.stories[0]).toMatchObject({ name: "Reception", role: "Guard" });
  expect(saved.flows[0]).toMatchObject({
    appId: saved.apps[0].id,
    name: "Sign in",
    storyIds: [saved.stories[0].id],
    pageIds: [saved.pages[0].id],
    featureIds: [],
  });
  expect(saved.steps[0].edges[0].to).toEqual(saved.steps[1].id);
  expect(saved.pages[0].rule).toBe("**Show pass**");
}, 20000);
it("shows unlinked stories and reuses the very same story in a second process", async () => {
  const initial = JSON.parse(analysis());
  initial.flows.push({
    id: "second",
    name: "Delivery",
    version: "1",
    appId: "Visitors",
    featureIds: [],
    storyIds: [],
    objectIds: [],
    pageIds: [],
  });
  const { user, doc } = mount(true, JSON.stringify(initial), "flows");
  const click = async (name: string | RegExp) =>
    user.click(await screen.findByRole("button", { name }));
  await click("Delivery");
  await click(/User stories · 1\/2/);
  await click(/Unlinked 1/);
  expect(
    within(screen.getByRole("dialog")).queryByText("Guest pass"),
  ).toBeNull();
  await click("Link to current process");
  await user.keyboard("{Escape}");
  await click("Link stories");
  await user.click(screen.getByRole("checkbox", { name: /Guest pass/ }));
  await click("Done");
  await click("Role for Guest pass");
  await user.type(
    screen.getByRole("textbox", { name: "Role for Guest pass" }),
    "Guest{Enter}",
  );
  await click("Reception");
  expect(
    screen.getByRole("button", { name: "Role for Guest pass" }),
  ).toHaveTextContent("Guest");
  await synced();
  await waitFor(() => expect(doc().stories).toHaveLength(2));
  expect(doc().flows[1].storyIds).toEqual(["Badge", "Guest pass"]);
}, 18000);
it("keeps the selected row, inline edits, side branches and undo/redo in sync with the shared graph", async () => {
  const { user, emit } = mount(true, analysis());
  await waitFor(() => expect(canvas().selected).toBe("Submit"));
  const cell = screen.getByRole("gridcell", { name: "Review, Step" });
  const diagram = canvas().diagram;
  await user.click(cell);
  expect(canvas().selected).toBe("Review");
  expect(canvas().diagram).toBe(diagram);
  await user.dblClick(cell);
  const input = within(cell).getByRole("textbox");
  await user.clear(input);
  await user.type(input, "Decide{Enter}");
  expect(canvas().diagram.nodes[1].display?.title).toBe("Decide");
  act(() =>
    canvas().onAdd!({ kind: "sibling", nodeId: "Review", side: "top" }),
  );
  const dialog = within(screen.getByRole("dialog"));
  await user.type(dialog.getByRole("textbox", { name: "Step" }), "Escalate");
  await user.click(dialog.getByRole("button", { name: "Add step" }));
  expect(canvas().diagram.nodes.map((n) => n.display?.title)).toEqual([
    "Submit",
    "Escalate",
    "Decide",
  ]);
  expect(canvas().diagram.edges.map((e) => [e.from, e.to])).toEqual([
    ["Submit", "S01"],
    ["Submit", "Review"],
  ]);
  expect(
    screen.getByRole("gridcell", { name: "S01, Step" }).parentElement,
  ).toHaveAttribute("aria-selected", "true");
  await user.keyboard("{Control>}z{/Control}");
  expect(canvas().diagram.edges).toHaveLength(1);
  await user.keyboard("{Control>}y{/Control}");
  expect(canvas().diagram.edges).toHaveLength(2);
  await synced();
  expect(emit.mock.calls.at(-1)?.[0]).toBe("save");
});
it("saves a process status without changing linked stories or steps and supports undo", async () => {
  const initial = JSON.parse(analysis());
  initial.stories[0].developmentStatus = "testing";
  for (const step of initial.steps) step.objectIds = [];
  const { user, doc, emit } = mount(true, JSON.stringify(initial), "flows");
  const picker = await screen.findByRole("combobox", {
    name: "Development status for Reception",
  });
  await user.selectOptions(picker, "Released");
  await user.click(screen.getByRole("button", { name: "Undo" }));
  expect(picker).toHaveValue("");
  await user.click(screen.getByRole("button", { name: "Redo" }));
  await synced();
  expect(emit.mock.calls.at(-1)?.[0]).toBe("save");
  expect(doc().flows[0].developmentStatus).toBe("released");
  expect(doc().stories).toEqual(initial.stories);
  expect(doc().steps).toEqual(initial.steps);
});
it("saves a story status without updating its process", async () => {
  const original = JSON.parse(analysis());
  const { user, doc, emit } = mount(true, JSON.stringify(original), "stories");
  await user.selectOptions(
    await screen.findByRole("combobox", {
      name: "Development status for Guest pass",
    }),
    "In development",
  );
  await synced();
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(doc().stories[0].developmentStatus).toBe("developing");
  expect(doc().flows).toEqual(original.flows);
});
it.each(["stories", "flows"] as const)(
  "deletes an empty module with undo, redo and automatic save in %s",
  async (view) => {
    const initial = JSON.parse(analysis());
    initial.apps.push({ id: "Extra", name: "Unused", version: "1", group: "" });
    const { user, doc, emit } = mount(true, JSON.stringify(initial), view);
    const click = async (name: string) =>
      user.click(await screen.findByRole("button", { name }));
    await click("Delete module Visitors");
    expect(screen.getByRole("dialog")).toHaveTextContent("Submit");
    expect(screen.getByRole("dialog")).toHaveTextContent("Details");
    expect(screen.queryByRole("button", { name: "Delete module" })).toBeNull();
    await user.keyboard("{Escape}");
    await click("Delete module Unused");
    await click("Delete module");
    expect(screen.queryByRole("button", { name: "Unused" })).toBeNull();
    await click("Undo");
    expect(screen.getByRole("button", { name: "Unused" })).toBeTruthy();
    await click("Redo");
    expect(emit.mock.calls[0][0]).toBe("load");
    await synced();
    expect(emit.mock.calls.at(-1)?.[0]).toBe("save");
    expect(doc().apps).toEqual(initial.apps.slice(0, 1));
    expect(doc().stories).toEqual(initial.stories);
    expect(doc().pages).toEqual(initial.pages);
  },
);
it("serializes writes while the editor remains interactive and waits for the latest revision on navigation", async () => {
  const { user, emit, router, doc } = mount(true, analysis(), "stories");
  const status = await screen.findByRole("combobox", {
    name: "Development status for Guest pass",
  });
  let finish!: () => void;
  emit.mockImplementationOnce(async (_event, _input, options) => {
    await new Promise<void>((resolve) => {
      finish = resolve;
    });
    options?.onResult?.({ revision: 2 });
    return true;
  });
  await user.selectOptions(status, "Testing");
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(status).toBeEnabled();
  await user.selectOptions(status, "Released");
  await user.click(screen.getByRole("link", { name: "Reception" }));
  expect(router.state.location.search).toBe("");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(emit).toHaveBeenCalledTimes(2);
  await act(async () => finish());
  await waitFor(() =>
    expect(router.state.location.search).toBe(
      "?tab=requirements&flowId=Reception",
    ),
  );
  expect(emit.mock.calls[2][1]).toMatchObject({ expectedRevision: 2 });
  expect(doc().stories[0].developmentStatus).toBe("released");
});
it("keeps a failed edit visible and retries the same operation without duplicating it", async () => {
  const { user, emit, doc } = mount(true, analysis(), "flows");
  const status = await screen.findByRole("combobox", {
    name: "Development status for Reception",
  });
  emit.mockResolvedValueOnce(false);
  await user.selectOptions(status, "Testing");
  const retry = await screen.findByRole("button", { name: "Retry" });
  expect(status).toHaveDisplayValue("Testing");
  expect(screen.queryByText("Saved")).toBeNull();
  await user.click(retry);
  await synced();
  expect(emit.mock.calls[2][1]).toEqual(emit.mock.calls[1][1]);
  expect(doc().flows[0].developmentStatus).toBe("testing");
});
it("saves undo during an in-flight write as a compensating revision", async () => {
  const { user, emit, doc } = mount(true, analysis(), "stories");
  const status = await screen.findByRole("combobox", {
    name: "Development status for Guest pass",
  });
  let finish!: () => void;
  emit.mockImplementationOnce(async (_event, _input, options) => {
    await new Promise<void>((resolve) => {
      finish = resolve;
    });
    options?.onResult?.({ revision: 2 });
    return true;
  });
  await user.selectOptions(status, "Testing");
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  await user.click(screen.getByRole("button", { name: "Undo" }));
  await act(async () => finish());
  await synced();
  expect(emit.mock.calls[2][1]).toMatchObject({ expectedRevision: 2 });
  expect(doc().stories[0]).not.toHaveProperty("developmentStatus");
});
