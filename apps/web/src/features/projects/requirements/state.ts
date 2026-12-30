import type { Collection, RequirementDocument, Step } from "./model";

export const kinds: Collection[] = [
  "features",
  "apps",
  "flows",
  "stories",
  "steps",
  "pages",
  "objects",
  "fields",
];
export const statuses = ["add", "change", "dependency", "retained"] as const;
export type Focus = {
  kind: Collection;
  id: string;
  section?: "edges" | "links";
  after?: string;
  storyId?: string;
  featureId?: string;
  flowId?: string;
};
export type Row = RequirementDocument[Collection][number];

export function nextCode(doc: RequirementDocument, kind: Collection) {
  const prefix = {
    apps: "APP",
    features: "G",
    flows: "F",
    steps: "S",
    stories: "US-",
    pages: "PG",
    objects: "OBJ",
    fields: "D",
  }[kind];
  const ids = new Set(doc[kind].map((r) => r.id));
  for (let i = 1; ; i++) {
    const code = prefix + String(i).padStart(kind === "stories" ? 3 : 2, "0");
    if (!ids.has(code)) return code;
  }
}

export function updateRow(
  doc: RequirementDocument,
  kind: Collection,
  value: Row,
  after?: string,
): RequirementDocument {
  const rows: Row[] = [...doc[kind]];
  const at = rows.findIndex((r) => r.id === value.id);
  const predecessor = rows.findIndex((r) => r.id === after);
  if (at >= 0) rows[at] = value;
  else if (predecessor >= 0) rows.splice(predecessor + 1, 0, value);
  else rows.push(value);
  return { ...doc, [kind]: rows };
}

// Directory loops are invalid. Jumps, parallel handoffs and flow loops are intentional.
export function directoryLoop(
  doc: RequirementDocument,
  id: string,
  parentId: string,
) {
  const seen = new Set([id]);
  const parents = new Map(doc.pages.map((p) => [p.id, p.parentId]));
  for (let current = parentId; current; current = parents.get(current) ?? "") {
    if (seen.has(current)) return true;
    seen.add(current);
  }
  return false;
}
export function moduleReferences(doc: RequirementDocument, id: string) {
  return (["stories", "flows", "steps", "pages"] as const)
    .map((kind) => ({
      kind,
      rows: doc[kind].filter((row) => row.appId === id),
    }))
    .filter((group) => group.rows.length > 0);
}
export function references(
  doc: RequirementDocument,
  { kind, id }: Focus,
): Row[] {
  switch (kind) {
    case "apps":
      return moduleReferences(doc, id).flatMap(({ rows }): Row[] => rows);
    case "features":
      return doc.flows.filter((f) => f.featureIds.includes(id));
    case "flows":
      return doc.steps.filter((s) => s.flowId === id);
    case "steps":
      return doc.steps.filter(
        (s) => s.id !== id && s.edges.some((e) => e.to === id),
      );
    case "stories":
      return [
        ...doc.flows.filter((s) => s.storyIds?.includes(id)),
        ...doc.steps.filter((s) => s.storyIds.includes(id)),
        ...doc.features.filter((f) => f.storyIds?.includes(id)),
      ];
    case "pages":
      return [
        ...doc.steps.filter((s) => s.pageIds.includes(id)),
        ...doc.pages.filter(
          (p) =>
            p.id !== id &&
            (p.parentId === id || p.jumps.some((j) => j.to === id)),
        ),
      ];
    case "fields":
      return [...doc.steps, ...doc.pages].filter((r) =>
        r.fieldIds.includes(id),
      );
    case "objects":
      return doc.fields.filter(
        (f) => f.objectId === id || f.refObjectId === id,
      );
  }
}

export interface Filter {
  features: string[];
  changes: boolean;
  story: string;
  app: string;
  flow: string;
  group: string;
  query: string;
}
export const clearFilter: Filter = {
  features: [],
  changes: false,
  story: "",
  app: "",
  flow: "",
  group: "",
  query: "",
};
export function selectSteps(doc: RequirementDocument, filter: Filter) {
  const features = doc.features.filter(
    (f) =>
      (!filter.changes || f.status === "add" || f.status === "change") &&
      (!filter.features.length || filter.features.includes(f.id)),
  );
  const flows = new Set(
    doc.flows
      .filter((f) =>
        f.featureIds.some((id) => features.some((x) => x.id === id)),
      )
      .map((f) => f.id),
  );
  const scope =
    filter.changes || filter.features.length
      ? doc.steps.filter((s) => flows.has(s.flowId))
      : doc.steps;
  const text = filter.query.toLowerCase().trim();
  const matched = scope.filter(
    (s) =>
      (!filter.story || s.storyIds.includes(filter.story)) &&
      (!filter.app || s.appId === filter.app) &&
      (!filter.group ||
        doc.apps.some((a) => a.id === s.appId && a.group === filter.group)) &&
      (!filter.flow || s.flowId === filter.flow) &&
      (!text ||
        [s.id, s.name, s.role, ...s.storyIds, ...s.pageIds, ...s.fieldIds].some(
          (value) => value.toLowerCase().includes(text),
        )),
  );
  return { scope, matched };
}
export function defaultSelection(steps: Step[], id: string) {
  return steps.some((s) => s.id === id) ? id : (steps[0]?.id ?? "");
}

export interface Draft {
  revision: number;
  current: RequirementDocument;
  saved: RequirementDocument;
  past: RequirementDocument[];
  future: RequirementDocument[];
}
export function initialDraft(
  revision: number,
  doc: RequirementDocument,
): Draft {
  return { revision, current: doc, saved: doc, past: [], future: [] };
}
export function change(draft: Draft, doc: RequirementDocument): Draft {
  return {
    ...draft,
    current: doc,
    past: [...draft.past, draft.current],
    future: [],
  };
}
export function moveHistory(draft: Draft, direction: "undo" | "redo"): Draft {
  const from = direction === "undo" ? "past" : "future";
  const to = direction === "undo" ? "future" : "past";
  const next = draft[from].at(-1);
  if (!next) return draft;
  return {
    ...draft,
    current: next,
    [from]: draft[from].slice(0, -1),
    [to]: [...draft[to], draft.current],
  };
}
