import { useState } from "react";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, it, expect, vi } from "vitest";
import { gridEn, gridZh } from "./grid-translations";
import {
  emptyDocument,
  type RequirementDocument,
  type GridProps,
  type Step,
} from "./model";
import {
  bounds,
  columns,
  copyCells,
  gridIndex,
  previewPaste,
} from "./grid-data";
import { RequirementGrid } from "./grid";

const en = createInstance();
await en.init({
  lng: "en",
  resources: {
    en: { projects: { grid: gridEn }, admin: { actions: { close: "Close" } } },
  },
});
const item = (id: string, name = id) => ({ id, name, version: "1" });
const step = (id: string, name: string, flowId = "F1"): Step => ({
  ...item(id, name),
  flowId,
  role: "Analyst",
  appId: "A",
  pageIds: ["P1"],
  storyIds: ["S1"],
  fieldIds: [],
  edges: [],
});
function fixture(): RequirementDocument {
  const page = {
    appId: "A",
    role: "Owner",
    source: "",
    kind: "",
    rule: "",
    parentId: "",
    fieldIds: [],
    jumps: [],
  };
  return {
    ...emptyDocument(),
    apps: [
      { ...item("A", "Office"), group: "OA" },
      { ...item("B", "HR"), group: "OA" },
    ],
    stories: ["S1", "S2"].map((id) => ({
      ...item(id, "Story " + id),
      source: "Survey",
      description: "A\tB\nC",
      acceptance: "",
    })),
    flows: ["F1", "F2"].map((id) => ({
      ...item(id, "Flow " + id),
      featureIds: [],
    })),
    steps: [
      step("A1", "Apply"),
      step("A2", "Review"),
      step("B1", "Sign", "F2"),
    ],
    pages: [
      { ...page, ...item("P1", "Details") },
      { ...page, ...item("P2", "Details"), role: "Admin" },
      { ...page, ...item("P3", "Record") },
    ],
  };
}

function setup(options: Partial<GridProps> = {}) {
  const user = userEvent.setup();
  const change = vi.fn<(next: RequirementDocument) => void>();
  const select = vi.fn();
  const edit = vi.fn();
  const undo = vi.fn();
  const redo = vi.fn();
  function Harness({ updates }: { updates?: Partial<GridProps> }) {
    const [doc, setDoc] = useState(fixture);
    const [selectedId, setSelected] = useState("A1");
    return (
      <I18nextProvider i18n={en}>
        <RequirementGrid
          doc={doc}
          steps={doc.steps}
          selectedId={selectedId}
          readOnly={false}
          onChange={(next) => {
            change(next);
            setDoc(next);
          }}
          onEdit={edit}
          onInsert={vi.fn()}
          onFilter={vi.fn()}
          onRef={vi.fn()}
          onStory={vi.fn()}
          onSelect={(id) => {
            select(id);
            setSelected(id);
          }}
          onUndo={undo}
          onRedo={redo}
          canUndo
          canRedo
          {...options}
          {...updates}
        />
      </I18nextProvider>
    );
  }
  const view = render(<Harness />);
  const update = (updates: Partial<GridProps>) =>
    view.rerender(<Harness updates={updates} />);
  return { user, change, select, edit, undo, redo, update };
}
const cell = (id: string, col = "Step") =>
  screen.getByRole("gridcell", { name: id + ", " + col });
const formula = () => screen.getByRole("textbox", { name: "Current cell" });

describe("Step grid", () => {
  it("supports keyboard width changes and the grid filter shortcut", async () => {
    const onFilter = vi.fn();
    const { user } = setup({ onFilter });
    const grip = screen.getByRole("separator", { name: /Role/ });
    const width = Number(grip.getAttribute("aria-valuenow"));
    grip.focus();
    await user.keyboard("{ArrowRight}");
    expect(grip).toHaveAttribute("aria-valuenow", String(width + 12));
    fireEvent.doubleClick(grip);
    expect(grip).toHaveAttribute("aria-valuenow", String(width));
    await user.click(cell("A1"));
    await user.keyboard("{Control>}f{/Control}");
    expect(onFilter).toHaveBeenCalledOnce();
  });
  it("returns from the matrix to reveal a graph selection in a collapsed group", async () => {
    const { user, update, select } = setup();
    await user.click(screen.getByRole("button", { name: /Flow F2/ }));
    await user.click(screen.getByRole("button", { name: "Story matrix" }));
    update({ selectedId: "B1" });
    expect(cell("B1")).toHaveAttribute("aria-selected", "true");
    expect(formula()).toHaveValue("Sign");
    expect(select).not.toHaveBeenCalled();
  });
  it("invalidates an old preview on revision change", async () => {
    const { user, update, change } = setup();
    await user.click(cell("A1"));
    await user.paste("Changed");
    expect(screen.getByRole("button", { name: "Apply paste" })).toBeVisible();
    const doc = fixture();
    update({ doc, steps: doc.steps });
    expect(screen.getByRole("alert")).toHaveTextContent(gridEn.changed);
    expect(screen.queryByRole("button", { name: "Apply paste" })).toBeNull();
    expect(change).not.toHaveBeenCalled();
  });
  it("edits in place, waits for IME confirmation and commits on Enter and Tab", async () => {
    const { user, change, select, undo, redo } = setup();
    await user.click(cell("A1"));
    await user.keyboard("{F2}");
    const input = screen.getByRole("textbox", { name: "Step" });
    await user.clear(input);
    await user.type(input, "登记");
    fireEvent.keyDown(input, { key: "Enter", isComposing: true });
    expect(change).not.toHaveBeenCalled();
    expect(formula()).toHaveValue("登记");
    await user.keyboard("{Enter}");
    expect(cell("A1")).toHaveTextContent("登记");
    expect(cell("A2")).toHaveFocus();
    expect(select).toHaveBeenCalledWith("A2");
    await user.keyboard("{Enter}Recheck{Tab}");
    expect(cell("A2")).toHaveTextContent("Recheck");
    expect(cell("A2", "Role")).toHaveFocus();
    await user.keyboard("{F2}Cancelled{Escape}");
    expect(cell("A2", "Role")).toHaveTextContent("Analyst");
    expect(change).toHaveBeenCalledTimes(2);
    await user.keyboard("{Control>}zy{/Control}");
    expect(undo).toHaveBeenCalledOnce();
    expect(redo).toHaveBeenCalledOnce();
  });
  it("commits the value bar and rejects an empty name", async () => {
    const { user, change } = setup();
    await user.clear(formula());
    await user.type(formula(), "Check{Enter}");
    expect(cell("A1")).toHaveTextContent("Check");
    await user.dblClick(cell("A2"));
    await user.clear(screen.getByRole("textbox", { name: "Step" }));
    await user.keyboard("{Enter}");
    expect(screen.getByRole("alert")).toHaveTextContent(gridEn.required);
    expect(cell("A2")).toHaveTextContent("Review");
    expect(change).toHaveBeenCalledOnce();
  });
  it("copies a rectangle and applies a single preview to the visible rows", async () => {
    const { user, change } = setup();
    await user.click(cell("A1"));
    await user.keyboard("{Shift>}{ArrowRight}{ArrowDown}{/Shift}");
    expect(screen.getAllByRole("gridcell", { selected: true })).toHaveLength(4);
    const clipboard = { setData: vi.fn() };
    expect(cell("A2", "Role")).toHaveFocus();
    fireEvent.copy(cell("A2", "Role"), { clipboardData: clipboard });
    expect(clipboard.setData).toHaveBeenCalledWith(
      "text/plain",
      "Apply\tAnalyst\nReview\tAnalyst",
    );
    await user.paste("Book\tVisitor\r\nCheck\tClerk\r\n");
    expect(change).not.toHaveBeenCalled();
    const dialog = within(screen.getByRole("dialog"));
    expect(dialog.getAllByText("Analyst")).toHaveLength(2);
    await user.click(dialog.getByRole("button", { name: "Apply paste" }));
    expect(change).toHaveBeenCalledOnce();
    expect(
      change.mock.calls[0][0].steps.map((s) => [s.id, s.name, s.role]),
    ).toEqual([
      ["A1", "Book", "Visitor"],
      ["A2", "Check", "Clerk"],
      ["B1", "Sign", "Analyst"],
    ]);
  });
  it("prevents a partial write and closes an invalid preview without changing any value", async () => {
    const { user, change } = setup();
    await user.click(cell("A1"));
    await user.paste("Booking\n ");
    expect(screen.getByText(gridEn.required)).toBeVisible();
    expect(screen.queryByRole("button", { name: "Apply paste" })).toBeNull();
    await user.keyboard("{Escape}");
    expect(change).not.toHaveBeenCalled();
    expect(cell("A1")).toHaveTextContent("Apply");
  });
  it("disables pasting and editing in read-only snapshots", async () => {
    const { user, change } = setup({ readOnly: true });
    await user.dblClick(cell("A1"));
    expect(formula()).toHaveAttribute("readonly");
    expect(screen.queryByRole("textbox", { name: "Step" })).toBeNull();
    await user.paste("Blocked");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(change).not.toHaveBeenCalled();
  });
  it("selects the application from the current document and skips collapsed groups", async () => {
    const { user, change } = setup();
    await user.click(cell("A1", "Application"));
    await user.click(screen.getByRole("option", { name: "HR" }));
    expect(change.mock.calls[0][0].steps[0].appId).toBe("B");
    await user.click(screen.getByRole("button", { name: /Flow F1/ }));
    expect(screen.queryByRole("gridcell", { name: "A1, Step" })).toBeNull();
    await user.click(cell("B1"));
    await user.keyboard("{ArrowUp}");
    expect(cell("B1")).toHaveFocus();
  });
  it("opens link and edge editors and keeps other relationships when the matrix changes", async () => {
    const { user, change, edit } = setup();
    await user.click(cell("A1", "Next step"));
    expect(edit).toHaveBeenCalledWith("A1", "edges");
    await user.click(cell("A2", "Fields"));
    expect(edit).toHaveBeenCalledWith("A2", "links");
    await user.click(screen.getByRole("button", { name: "Story matrix" }));
    await user.click(
      screen.getByRole("button", {
        name: "Steps linking Story S2 and Flow F1",
      }),
    );
    await user.click(screen.getByRole("checkbox", { name: /Review/ }));
    await user.click(screen.getByRole("button", { name: "Apply links" }));
    expect(change.mock.calls[0][0].steps.map((s) => s.storyIds)).toEqual([
      ["S1"],
      ["S1", "S2"],
      ["S1"],
    ]);
  });
});

describe("Paste mapping", () => {
  const doc = fixture();
  const paste = (input: string) =>
    previewPaste(
      doc,
      [doc.steps[2], doc.steps[0]],
      ["pageIds", "appId"],
      { top: 0, left: 0, right: 0, bottom: 0 },
      input,
      en.t,
    );
  it("uses stable row identities after filtering, code or unique label, and never mutates the source", () => {
    const result = paste("P1、P2\tHR\nRecord\tA");
    expect(result.next?.steps.map((s) => [s.id, s.pageIds, s.appId])).toEqual([
      ["A1", ["P3"], "A"],
      ["A2", ["P1"], "A"],
      ["B1", ["P1", "P2"], "B"],
    ]);
    expect(doc.steps[2].pageIds).toEqual(["P1"]);
    const ambiguous = paste("Details");
    expect(ambiguous.next).toBeUndefined();
    expect(ambiguous.cells[0].error).toMatch(/P1.*P2/);
  });
  it.each([
    "Missing",
    "P1\tMissing",
    "P1\nP2\nP3",
    "P1\tA\tExtra",
    "P1\tA\nP2",
    '"P1',
    '"P1"x',
  ])("rejects incomplete or ambiguous ranges: %s", (input) => {
    const result = paste(input);
    expect(result.next).toBeUndefined();
    expect(result.error || result.cells.some((c) => c.error)).toBeTruthy();
  });
  it("quotes embedded newlines and tabs, and rejects read-only columns", () => {
    const db = gridIndex(doc);
    const range = bounds(doc.steps, columns, { id: "B1", key: "description" });
    expect(copyCells(doc.steps, columns, range, db, en.t)).toBe('"A\tB\nC"');
    expect(
      previewPaste(doc, doc.steps, columns, range, "No", en.t).cells[0].error,
    ).toBe(gridEn.locked);
  });
  it("round-trips a final empty role without dropping its row", () => {
    const input = fixture();
    input.steps[1].role = "";
    const area = { top: 0, left: 0, bottom: 1, right: 0 };
    const copied = copyCells(
      input.steps,
      ["role"],
      area,
      gridIndex(input),
      en.t,
    );
    const result = previewPaste(doc, doc.steps, ["role"], area, copied, en.t);
    expect(result.next?.steps[1].role).toBe("");
  });
  it("keeps both locales aligned", () =>
    expect(Object.keys(gridZh).sort()).toEqual(Object.keys(gridEn).sort()));
});
