import { expect, it } from "vitest";
import {
  emptyDocument,
  librarySchema,
  type RequirementDocument,
} from "../model";
import { references } from "../state";
import { appendStories, parseStoryRows } from "./story-rows";

it("reads one to five columns in sheet order, preserving quoted Excel text", () => {
  expect(
    parseStoryRows(
      'Apply\r\nReview\tManager\r\nNotify\t\t"Line 1\r\nLine ""2"""\tInterview\tPass issued\r\n',
    ),
  ).toEqual([
    { name: "Apply" },
    { name: "Review", role: "Manager" },
    {
      name: "Notify",
      role: "",
      description: 'Line 1\nLine "2"',
      source: "Interview",
      acceptance: "Pass issued",
    },
  ]);
});

it.each(["", " \t \r\n", "Valid\n \tManager", "Valid\nA\tB\tC\tD\tE\tF\tG"])(
  "rejects an empty or invalid paste as a whole (%j)",
  (text) => expect(parseStoryRows(text)).toBeNull(),
);

function setup(): RequirementDocument {
  return {
    ...emptyDocument(),
    stories: ["US-001", "US-003"].map((id) => ({
      id,
      name: id,
      version: "r2",
      description: "Original",
      source: "",
      acceptance: "",
    })),
    flows: [
      {
        id: "f1",
        name: "Apply",
        version: "1",
        featureIds: [],
        storyIds: ["US-003"],
      },
      { id: "f2", name: "Review", version: "1", featureIds: [] },
    ],
    steps: [
      {
        id: "s1",
        name: "Submit",
        version: "1",
        appId: "oa",
        flowId: "f1",
        role: "Employee",
        storyIds: ["US-003"],
        pageIds: [],
        fieldIds: [],
        edges: [],
      },
    ],
  };
}

it("creates independent stories with the library defaults and fills ID gaps in order", () => {
  const doc = setup();
  const next = appendStories(doc, [
    { name: " Check " },
    { name: "Check", role: "HR" },
  ]);
  expect(next.stories[2]).toEqual({
    id: "US-002",
    name: "Check",
    version: "r1",
    role: "",
    description: "",
    source: "",
    acceptance: "",
  });
  expect(next.stories[3]).toMatchObject({ id: "US-004", role: "HR" });
  expect(next.flows).toBe(doc.flows);
  expect(next.steps).toBe(doc.steps);
  expect(librarySchema.parse(next)).toEqual(next);
  expect(doc).toEqual(setup());
  expect(appendStories(doc, [])).toBe(doc);
});

it("imports stories before any modules, processes or steps exist", () => {
  const doc = emptyDocument();
  const rows = parseStoryRows(
    "Check\tGuard\tScan pass\tWalkthrough\tVerified\nOpen",
  )!;
  const next = appendStories(doc, rows);
  expect(next.stories).toMatchObject(rows);
  expect({ ...next, stories: [] }).toEqual(emptyDocument());
  expect(librarySchema.parse(next)).toEqual(next);
});

it("imports six columns, reuses modules and leaves the project free of processes", () => {
  const doc = emptyDocument();
  doc.apps.push({ id: "existing", name: "HR", group: "", version: "1" });
  const rows = parseStoryRows(
    "Offer\tHR\tHR\tMake offer\tInterview\tApproved\nArrival\tGuard\tVisitors\tConfirm\tNotes\tDone\nCheck\tReception\tVisitors\tCheck in\tNotes\tDone\nOther\t\t\tUnknown\t\t",
  )!;
  const next = appendStories(doc, rows);
  expect(next.apps.map((a) => a.name)).toEqual(["HR", "Visitors"]);
  expect(next.stories.map((s) => s.appId)).toEqual([
    "existing",
    "APP01",
    "APP01",
    undefined,
  ]);
  expect(next.stories[0]).toMatchObject({
    description: "Make offer",
    acceptance: "Approved",
  });
  expect(next.stories[3]).not.toHaveProperty("appId");
  expect(
    references(next, { kind: "apps", id: "APP01" }).map((s) => s.name),
  ).toEqual(["Arrival", "Check"]);
  expect(next.flows).toEqual([]);
  expect(doc.apps).toHaveLength(1);
  expect(librarySchema.parse(next)).toEqual(next);
});
