import type { TFunction } from "i18next";
import type { Collection, Edge, RequirementDocument } from "./model";
import { kinds, type Row } from "./state";

export function releaseScope(doc: RequirementDocument) {
  return doc.features.map((feature) => {
    const flows = doc.flows.filter((flow) =>
      flow.featureIds.includes(feature.id),
    );
    const linked = new Set(flows.map((flow) => flow.id));
    const steps = doc.steps.filter((step) => linked.has(step.flowId));
    const ids = new Set(steps.flatMap((step) => step.pageIds));
    const pages = doc.pages.filter((page) => ids.has(page.id));
    const related = [...steps, ...pages];
    const apps = new Set(related.map((row) => row.appId));
    const fields = new Set(related.flatMap((row) => row.fieldIds));
    const stories = new Set(steps.flatMap((row) => row.storyIds));
    return {
      feature,
      included: feature.status === "add" || feature.status === "change",
      apps: doc.apps.filter((row) => apps.has(row.id)),
      flows,
      steps,
      stories: doc.stories.filter((row) => stories.has(row.id)),
      pages,
      fields: doc.fields.filter((row) => fields.has(row.id)),
    };
  });
}
export const linkedKinds = [
  "flows",
  "steps",
  "stories",
  "pages",
  "fields",
] as const;

// Index incoming references independently of versions. Adding a user to a
// shared field should be visible even when the field itself did not change.
interface Reference {
  kind: Collection;
  id: string;
}
export function referrers(doc: RequirementDocument) {
  const index = new Map<string, Map<string, Reference>>();
  const link = (
    target: Collection,
    keys: string[],
    kind: Collection,
    id: string,
  ) => {
    for (const key of keys) {
      if (!key) continue;
      const location = target + "/" + key;
      const users = index.get(location) ?? new Map<string, Reference>();
      users.set(kind + "/" + id, { kind, id });
      index.set(location, users);
    }
  };
  for (const flow of doc.flows)
    link("features", flow.featureIds, "flows", flow.id);
  for (const step of doc.steps) {
    link("flows", [step.flowId], "steps", step.id);
    link("apps", [step.appId], "steps", step.id);
    link("stories", step.storyIds, "steps", step.id);
    link("pages", step.pageIds, "steps", step.id);
    link("fields", step.fieldIds, "steps", step.id);
    link(
      "steps",
      step.edges.map((e) => e.to),
      "steps",
      step.id,
    );
  }
  for (const page of doc.pages) {
    link("apps", [page.appId], "pages", page.id);
    link(
      "pages",
      [page.parentId, ...page.jumps.map((e) => e.to)],
      "pages",
      page.id,
    );
    link("fields", page.fieldIds, "pages", page.id);
  }
  for (const field of doc.fields)
    link("objects", [field.objectId, field.refObjectId], "fields", field.id);
  return (kind: Collection, id: string) =>
    Array.from(index.get(kind + "/" + id)?.values() ?? []).sort(
      (a, b) => a.kind.localeCompare(b.kind) || a.id.localeCompare(b.id),
    );
}

export function describeLinks(edges: Edge[]) {
  return edges
    .map(
      (edge) =>
        [edge.id, edge.condition].filter(Boolean).join(" · ") + " → " + edge.to,
    )
    .join("\n");
}

type Value = string | string[] | Edge[] | Reference[];
export function describe(t: TFunction, key: string, value: Value) {
  if (typeof value === "string")
    return key === "status" ? t("projects:review." + value) : value;
  if (key === "referrers")
    return (value as Reference[])
      .map((r) => t("projects:review." + r.kind) + " " + r.id)
      .join("\n");
  if (key === "edges" || key === "jumps") return describeLinks(value as Edge[]);
  return value.join(", ");
}

export interface Difference {
  kind: Collection;
  row: Row;
  key: string;
  before: string;
  after: string;
}
export function differences(
  previous: RequirementDocument,
  doc: RequirementDocument,
  t: TFunction,
) {
  const before = referrers(previous);
  const after = referrers(doc);
  const changes: Difference[] = [];
  const full = (row: Row) =>
    Object.entries(row)
      .map(
        ([key, value]) =>
          t("projects:review." + key) +
          " · " +
          (describe(t, key, value) || t("projects:review.none")),
      )
      .join("\n");
  for (const kind of kinds) {
    const left = new Map<string, Row>(previous[kind].map((r) => [r.id, r]));
    const right = new Map<string, Row>(doc[kind].map((r) => [r.id, r]));
    for (const id of new Set([...right.keys(), ...left.keys()])) {
      const old = left.get(id);
      const row = right.get(id);
      if (!row && old)
        changes.push({
          kind,
          row: old,
          key: "removed",
          before: full(old),
          after: "",
        });
      else if (row && !old)
        changes.push({ kind, row, key: "added", before: "", after: full(row) });
      else if (row && old) {
        const fields: Record<string, Value> = {
          ...old,
          referrers: before(kind, id),
        };
        const current: Record<string, Value> = {
          ...row,
          referrers: after(kind, id),
        };
        for (const [key, value] of Object.entries(current)) {
          if (JSON.stringify(fields[key]) === JSON.stringify(value)) continue;
          changes.push({
            kind,
            row,
            key,
            before: describe(t, key, fields[key]),
            after: describe(t, key, value),
          });
        }
      }
    }
  }
  return changes;
}
