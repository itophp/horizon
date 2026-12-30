import type {
  Architecture,
  Collection,
  Field,
  Page,
  RequirementDocument,
  Step,
} from "./model";

export interface ArchitectureProps {
  doc: RequirementDocument;
  kind: Architecture;
  steps: Step[];
  selectedId: string;
  onSelect: (id: string) => void;
  onStep: (id: string) => void;
  onRef: (kind: Architecture, id: string) => void;
  onStory: (id: string) => void;
  onChange: (doc: RequirementDocument) => void;
  onEdit: (kind: Collection, id: string) => void;
  readOnly: boolean;
  layout: "both" | "table" | "graph";
}

type Named = { id: string; name: string };
function index<T extends Named>(rows: T[]) {
  return new Map(rows.map((row) => [row.id, row]));
}
function pick<T extends Named>(map: Map<string, T>, ids: string[]) {
  return Array.from(new Set(ids)).flatMap((id) => {
    const row = map.get(id);
    return row ? [row] : [];
  });
}
function reverse<T extends Named>(rows: T[], refs: (row: T) => string[]) {
  const result = new Map<string, T[]>();
  for (const row of rows)
    for (const ref of new Set(refs(row))) {
      const list = result.get(ref);
      if (list) list.push(row);
      else result.set(ref, [row]);
    }
  return result;
}

// Keep the dictionary intact even when no visible step uses a new page or field.
// Step and story lookups use the current scope and distinguish direct from via-page links.
export function architectureRows(
  doc: RequirementDocument,
  steps: Step[],
  kind: Architecture,
) {
  const pages = index(doc.pages),
    fields = index(doc.fields),
    apps = index(doc.apps),
    objects = index(doc.objects);
  const stories = index(doc.stories),
    flows = index(doc.flows);
  const stepPages = reverse(steps, (s) => s.pageIds);
  const stepFields = reverse(steps, (s) => s.fieldIds);
  const fieldPages = reverse(doc.pages, (p) => p.fieldIds);
  return doc[kind].map((record: Page | Field) => {
    const page = "appId" in record;
    const group = page ? apps.get(record.appId) : objects.get(record.objectId);
    const parent = page
      ? pages.get(record.parentId)
      : objects.get(record.refObjectId);
    const related = page
      ? pick(fields, record.fieldIds)
      : (fieldPages.get(record.id) ?? []);
    const direct = (page ? stepPages : stepFields).get(record.id) ?? [];
    const indirect = page
      ? []
      : [
          ...new Set(related.flatMap((item) => stepPages.get(item.id) ?? [])),
        ].filter((s) => !direct.includes(s));
    const linked = [...direct, ...indirect];
    return {
      record,
      group,
      parent,
      related,
      direct,
      indirect,
      stories: pick(
        stories,
        linked.flatMap((step) => step.storyIds),
      ),
      flows: pick(
        flows,
        linked.map((step) => step.flowId),
      ),
    };
  });
}
export type ArchitectureRow = ReturnType<typeof architectureRows>[number];

export function filterArchitecture(rows: ArchitectureRow[], search: string) {
  const term = search.trim().toLocaleLowerCase();
  if (!term) return rows;
  return rows.filter(
    ({ record, group, parent, related, direct, indirect, stories, flows }) => {
      const values = [
        record,
        group,
        parent,
        ...related,
        ...direct,
        ...indirect,
        ...stories,
        ...flows,
      ].flatMap((item) => (item ? [item.id, item.name] : []));
      values.push(record.kind, record.rule, record.source, record.version);
      if ("role" in record)
        values.push(record.role, ...record.jumps.map((link) => link.condition));
      return values.some((value) => value.toLocaleLowerCase().includes(term));
    },
  );
}
