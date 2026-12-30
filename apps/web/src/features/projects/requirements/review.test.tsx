import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, it, expect, vi } from "vitest";
import { reviewEn, reviewZh } from "./review-translations";
import { emptyDocument, type RequirementDocument } from "./model";
import { differences, releaseScope } from "./review-data";
import { renderMarkdown } from "./review-markdown";
import { Review, exportMarkdown } from "./review";

const en = createInstance();
await en.init({
  lng: "en",
  resources: { en: { projects: { review: reviewEn } } },
});
vi.mock("@/i18n", () => ({
  i18n: { t: (key: string, args?: Record<string, unknown>) => en.t(key, args) },
}));
const item = (id: string, name = id) => ({ id, name, version: "1.0" });
function fixture(): RequirementDocument {
  const step = {
    role: "Manager",
    appId: "A",
    pageIds: ["PG07"],
    storyIds: ["US1", "US2"],
    fieldIds: ["D16"],
    edges: [],
  };
  const rule = { source: "Notes", kind: "Text", rule: "Require | email" };
  return {
    ...emptyDocument(),
    features: [
      { ...item("G1", "Invite"), status: "add" },
      { ...item("G2", "Review"), status: "change" },
      { ...item("G3", "Notify"), status: "dependency" },
      { ...item("G4", "Existing"), status: "retained" },
    ],
    apps: [
      { ...item("A", "HR"), group: "OA" },
      { ...item("B", "Portal"), group: "External" },
    ],
    flows: [
      { ...item("F1", "Flow"), featureIds: ["G1", "G2"] },
      { ...item("F2"), featureIds: ["G3"] },
    ],
    steps: [
      {
        ...item("V2", "Register"),
        ...step,
        flowId: "F1",
        edges: [{ id: "E", condition: "Manager review", to: "V4" }],
      },
      { ...item("V3"), ...step, flowId: "F1" },
      { ...item("V4", "Finish"), ...step, appId: "B", flowId: "F2" },
    ],
    stories: ["US1", "US2"].map((id) => ({
      ...item(id, "Story"),
      description: "**Details**\n~~~\ncode",
      source: "Register",
      acceptance: "Validated",
    })),
    pages: [
      {
        ...item("PG07", "Details"),
        ...rule,
        appId: "B",
        role: "Owner",
        parentId: "",
        fieldIds: ["D1", "D16"],
        jumps: [{ id: "J", condition: "Reload", to: "PG07" }],
      },
    ],
    objects: [item("O", "Profile")],
    fields: ["D1", "D16"].map((id) => ({
      ...item(id, "Column"),
      ...rule,
      objectId: "O",
      refObjectId: "",
    })),
  };
}
function show(mode: "compare" | "release", previous?: RequirementDocument) {
  const edit = vi.fn();
  render(
    <I18nextProvider i18n={en}>
      <Review
        doc={fixture()}
        mode={mode}
        onEdit={edit}
        version="2"
        plan="P3"
        previous={previous}
        previousTitle="P2"
      />
    </I18nextProvider>,
  );
  return edit;
}

describe("Release scope", () => {
  it("lists many-to-many coverage, deduplicates references and excludes dependencies and retained work from totals", () => {
    const scope = releaseScope(fixture());
    expect(scope.map((r) => r.included)).toEqual([true, true, false, false]);
    expect(scope[1].steps.map((s) => s.id)).toEqual(["V2", "V3"]);
    expect(scope[1].stories.map((s) => s.id)).toEqual(["US1", "US2"]);
    expect(scope[1].apps.map((s) => s.id)).toEqual(["A", "B"]);
    expect(scope[1].fields.map((s) => s.id)).toEqual(["D1", "D16"]);
    expect(scope[3].apps).toEqual([]);
  });
  it("shows versions, identifies dependencies, opens the referenced item", () => {
    const edit = show("release");
    expect(screen.getByText("2 features in this release")).toBeVisible();
    expect(screen.getByText("Dependency only")).toBeVisible();
    fireEvent.click(
      screen.getAllByRole("button", {
        name: "View Page architecture PG07 Details",
      })[0],
    );
    expect(edit).toHaveBeenCalledWith("pages", "PG07");
  });
});
describe("Revision differences", () => {
  it("compares by stable ID and shows newly added consumers, version, text and branch changes", () => {
    const old = fixture(),
      doc = fixture();
    old.steps.pop();
    old.steps[0].edges[0].condition = "Other";
    old.pages[0].version = "0.9";
    old.stories[0].description = "Earlier story";
    old.features.push({ ...item("Q"), status: "retained" });
    expect(differences(old, doc, en.t)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          kind: "steps",
          key: "added",
          after: expect.stringContaining("Finish"),
        }),
        expect.objectContaining({
          kind: "steps",
          key: "edges",
          before: "E · Other → V4",
        }),
        expect.objectContaining({
          kind: "fields",
          key: "referrers",
          after: expect.stringContaining("Steps V4"),
        }),
        expect.objectContaining({
          kind: "pages",
          key: "version",
          before: "0.9",
        }),
        expect.objectContaining({
          kind: "stories",
          key: "description",
          before: "Earlier story",
        }),
        expect.objectContaining({ kind: "features", key: "removed" }),
      ]),
    );
    const reversed = fixture();
    reversed.steps.reverse();
    expect(differences(doc, reversed, en.t)).toEqual([]);
  });
  it("opens only a current item in a comparison", () => {
    const old = fixture();
    old.pages[0].name = "Former page";
    old.features.push({ ...item("X", "Retired"), status: "retained" });
    const edit = show("compare", old);
    expect(screen.getByText("Former page")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Retired/ })).toBeNull();
    fireEvent.click(
      screen.getByRole("button", {
        name: "View Page architecture PG07 Details",
      }),
    );
    expect(edit).toHaveBeenCalledWith("pages", "PG07");
  });
  it("distinguishes an absent baseline from an empty baseline", () => {
    show("compare");
    expect(screen.getByText(reviewEn.noPrevious)).toBeVisible();
  });
});
describe("Complete Markdown export", () => {
  it("covers every collection, releases, edge conditions, story notes, system and per-flow diagrams", () => {
    const md = renderMarkdown(fixture(), "P3", "1", en.t);
    for (const expected of [
      "G1",
      "F1@1.0",
      "US1@1.0",
      "US2@1.0",
      "E · Manager review → V4",
      "V2@1.0",
      "PG07@1.0",
      "D16@1.0",
      "Profile",
      "Portal",
      "J · Reload → PG07",
      "> **Details**\n> ~~~\n> code",
      "#### Acceptance criteria\n\n> Validated",
      "Require &#124; email",
      "## System flowchart",
      "## Individual flowcharts",
      "## App interactions",
      "## Cross-flow connections",
    ])
      expect(md).toContain(expected);
    expect(md.match(/^~~~mermaid$/gm)).toHaveLength(5);
    expect(md).not.toContain("projects:review.");
    expect(Object.keys(reviewEn).sort()).toEqual(Object.keys(reviewZh).sort());
  });
  it("keeps hostile labels inside graph and table cells", () => {
    const doc = fixture();
    doc.steps[0].name = 'a"]\n~~~\nclick n0 "external"';
    doc.steps[0].edges[0].condition = "A|B\n~~~";
    const md = renderMarkdown(doc, "P\n# title", "1", en.t);
    expect(md).not.toContain("\nclick n0");
    expect(md).not.toContain("\n# title");
    expect(md.match(/^~~~$/gm)).toHaveLength(5);
    expect(md).toContain("A#124;B #126;#126;#126;");
    expect(md).toContain("A&#124;B<br>");
  });
  it("downloads UTF-8 Markdown to a sanitized local filename and releases the object URL", () => {
    vi.useFakeTimers();
    const create = vi.fn(() => "blob:markdown");
    const revoke = vi.fn();
    const saved = vi.fn();
    vi.stubGlobal("URL", { createObjectURL: create, revokeObjectURL: revoke });
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        saved(this.download);
      });
    try {
      exportMarkdown(fixture(), "P/3", "v2");
      expect(create).toHaveBeenCalledWith(
        expect.objectContaining({ type: "text/markdown;charset=utf-8" }),
      );
      expect(saved).toHaveBeenCalledWith("Requirements workspace-P_3-v2.md");
      vi.runAllTimers();
      expect(revoke).toHaveBeenCalledWith("blob:markdown");
    } finally {
      click.mockRestore();
      vi.unstubAllGlobals();
      vi.useRealTimers();
    }
  });
});
