import type { Flow, Page, RequirementDocument } from "../model";
import { nextCode, updateRow } from "../state";

export type ArchitectureKind = "pages" | "objects" | "fields";
export type DefinitionKind = Exclude<ArchitectureKind, "fields">;
type TextRow = { name: string; description: string };

export function pageTree(rows: Page[]) {
  const index = new Map<string, Page[]>();
  const visible = new Set(rows.map((row) => row.id));
  for (const row of rows) {
    const parent = visible.has(row.parentId) ? row.parentId : "";
    const children = index.get(parent) ?? [];
    children.push(row);
    index.set(parent, children);
  }
  const result: { page: Page; depth: number }[] = [];
  const visit = (parent: string, depth: number) => {
    for (const page of index.get(parent) ?? []) {
      result.push({ page, depth });
      visit(page.id, depth + 1);
    }
  };
  visit("", 0);
  return result;
}

function reference(kind: DefinitionKind) {
  return kind === "pages" ? "pageIds" : "objectIds";
}

export function sharedDefinition(
  doc: RequirementDocument,
  flow: Flow,
  kind: DefinitionKind,
  id: string,
) {
  const key = reference(kind);
  return (
    doc.flows.some((f) => f.id !== flow.id && f[key]?.includes(id)) ||
    (kind === "objects" &&
      doc.fields.some(
        (field) => field.refObjectId === id && field.objectId !== id,
      ))
  );
}

const without = (ids: string[], id: string) =>
  ids.filter((value) => value !== id);

export function toggleReference(
  doc: RequirementDocument,
  flow: Flow,
  kind: DefinitionKind,
  id: string,
) {
  const key = reference(kind);
  const ids = flow[key] ?? [];
  const used = ids.includes(id);
  const next = updateRow(doc, "flows", {
    ...flow,
    [key]: used ? without(ids, id) : [...ids, id],
  });
  if (!used) return next;
  const fields = new Set(
    doc.fields
      .filter((field) => field.objectId === id)
      .map((field) => field.id),
  );
  return {
    ...next,
    steps: next.steps.map((step) => {
      if (step.flowId !== flow.id) return step;
      return kind === "pages"
        ? { ...step, pageIds: without(step.pageIds, id) }
        : {
            ...step,
            objectIds: without(step.objectIds ?? [], id),
            fieldIds: step.fieldIds.filter((field) => !fields.has(field)),
          };
    }),
  };
}

function removeFields(
  doc: RequirementDocument,
  ids: Set<string>,
): RequirementDocument {
  // Older OA snapshots also contain direct page-to-field links.
  const unlink = <T extends { fieldIds: string[] }>(row: T) => ({
    ...row,
    fieldIds: row.fieldIds.filter((id) => !ids.has(id)),
  });
  return {
    ...doc,
    fields: doc.fields.filter((row) => !ids.has(row.id)),
    steps: doc.steps.map(unlink),
    pages: doc.pages.map(unlink),
  };
}

export function removeRow(
  doc: RequirementDocument,
  flow: Flow,
  kind: ArchitectureKind,
  id: string,
): RequirementDocument {
  if (kind === "fields") return removeFields(doc, new Set([id]));
  const next = flow[reference(kind)]?.includes(id)
    ? toggleReference(doc, flow, kind, id)
    : doc;
  if (sharedDefinition(doc, flow, kind, id)) return next;
  if (kind === "pages") {
    const parent = doc.pages.find((row) => row.id === id)!.parentId;
    return {
      ...next,
      pages: next.pages
        .filter((row) => row.id !== id)
        .map((row) => ({
          ...row,
          parentId: row.parentId === id ? parent : row.parentId,
          jumps: row.jumps.filter((jump) => jump.to !== id),
        })),
    };
  }
  const fields = new Set(
    doc.fields
      .filter((field) => field.objectId === id)
      .map((field) => field.id),
  );
  return removeFields(
    { ...next, objects: next.objects.filter((row) => row.id !== id) },
    fields,
  );
}

export function savePage(
  doc: RequirementDocument,
  flow: Flow,
  page: Page | undefined,
  data: TextRow & { button: boolean; parentId: string },
) {
  const row = {
    ...(page ?? {
      id: nextCode(doc, "pages"),
      version: "1.0",
      appId:
        doc.pages.find((p) => p.id === data.parentId)?.appId ?? flow.appId!,
      role: "",
      source: "",
      jumps: [],
      fieldIds: [],
    }),
    name: data.name,
    rule: data.description,
    parentId: data.parentId,
    kind: data.button
      ? "button"
      : page && page.kind !== "button"
        ? page.kind
        : "page",
  };
  const next = updateRow(doc, "pages", row);
  if (!page) return toggleReference(next, flow, "pages", row.id);
  if (!data.button) return next;
  return {
    ...next,
    steps: next.steps.map((step) => ({
      ...step,
      pageIds: without(step.pageIds, row.id),
    })),
  };
}

export function addArchitectureRows(
  doc: RequirementDocument,
  flow: Flow,
  kind: ArchitectureKind,
  rows: TextRow[],
  objectId?: string,
): RequirementDocument {
  let next = doc;
  for (const { name, description } of rows) {
    const owner = next.flows.find((item) => item.id === flow.id)!;
    if (kind === "pages") {
      next = savePage(next, owner, undefined, {
        name,
        description,
        parentId: "",
        button: false,
      });
      continue;
    }
    const row = { id: nextCode(next, kind), name, version: "1.0" };
    if (kind === "objects") {
      const existing = next.objects.find((item) => item.name === name);
      const id = existing?.id ?? row.id;
      if (!existing) next = updateRow(next, kind, { ...row, description });
      if (!owner.objectIds?.includes(id))
        next = toggleReference(next, owner, kind, id);
    } else {
      next = updateRow(next, kind, {
        ...row,
        objectId: objectId!,
        rule: description,
        kind: "",
        source: "",
        refObjectId: "",
      });
    }
  }
  return next;
}
