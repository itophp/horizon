import type { TFunction } from "i18next";
import type { RequirementDocument, Step } from "./model";

export const widths = {
  id: 78,
  name: 184,
  role: 105,
  appId: 128,
  storyIds: 163,
  edges: 177,
  pageIds: 164,
  fieldIds: 180,
  source: 194,
  description: 268,
};
export type Column = keyof typeof widths;
export const columns = Object.keys(widths) as Column[];
export type Point = { id: string; key: Column };
export type Selection = Point & { anchor?: Point };
export type Bounds = {
  left: number;
  right: number;
  top: number;
  bottom: number;
};

export function bounds(
  rows: Step[],
  keys: Column[],
  active: Selection,
): Bounds {
  const x = keys.indexOf(active.key),
    y = rows.findIndex((r) => r.id === active.id);
  const ax = active.anchor ? keys.indexOf(active.anchor.key) : x;
  const ay = active.anchor
    ? rows.findIndex((r) => r.id === active.anchor?.id)
    : y;
  if (ax < 0 || ay < 0) return { left: x, right: x, top: y, bottom: y };
  return {
    left: Math.min(x, ax),
    right: Math.max(x, ax),
    top: Math.min(y, ay),
    bottom: Math.max(y, ay),
  };
}

export function grouped(doc: RequirementDocument, steps: Step[]) {
  const byFlow = new Map<string, Step[]>();
  for (const step of steps) {
    const list = byFlow.get(step.flowId);
    if (list) list.push(step);
    else byFlow.set(step.flowId, [step]);
  }
  return doc.flows
    .map((flow) => ({ flow, rows: byFlow.get(flow.id) ?? [] }))
    .filter((g) => g.rows.length);
}

const indexed = <T extends { id: string }>(rows: T[]) =>
  new Map(rows.map((r) => [r.id, r]));
export function gridIndex(doc: RequirementDocument) {
  return {
    appId: indexed(doc.apps),
    storyIds: indexed(doc.stories),
    pageIds: indexed(doc.pages),
    fieldIds: indexed(doc.fields),
    steps: indexed(doc.steps),
    objects: indexed(doc.objects),
  };
}
export type GridIndex = ReturnType<typeof gridIndex>;
export function cellValue(row: Step, key: Column, db: GridIndex, t: TFunction) {
  const missing = t("projects:grid.missing");
  switch (key) {
    case "appId":
      return db.appId.get(row.appId)?.name ?? missing;
    case "edges":
      return row.edges
        .map((e) => {
          const dest = db.steps.get(e.to);
          const step = dest
            ? t("projects:grid.choice", { id: dest.id, name: dest.name })
            : missing;
          return e.condition
            ? t("projects:grid.destination", { condition: e.condition, step })
            : step;
        })
        .join("\n");
    case "storyIds":
    case "pageIds":
    case "fieldIds":
      return row[key].map((id) => db[key].get(id)?.name ?? missing).join("、");
    case "description":
    case "source":
      return row.storyIds
        .map((id) => db.storyIds.get(id)?.[key] ?? missing)
        .filter(Boolean)
        .join("\n");
    default:
      return row[key];
  }
}

function encodeCell(text: string) {
  return !text || /["\n\r\t]/.test(text)
    ? '"' + text.replaceAll('"', '""') + '"'
    : text;
}

export function copyCells(
  rows: Step[],
  keys: Column[],
  area: Bounds,
  db: GridIndex,
  t: TFunction,
) {
  return rows
    .slice(area.top, area.bottom + 1)
    .map((row) =>
      keys
        .slice(area.left, area.right + 1)
        .map((key) => {
          // Names can be ambiguous. Copy the stable business codes for linked cells.
          if (key === "appId")
            return encodeCell(
              db.appId.get(row.appId)?.id ?? t("projects:grid.missing"),
            );
          if (key === "storyIds" || key === "fieldIds" || key === "pageIds")
            return encodeCell(
              row[key]
                .map((id) => db[key].get(id)?.id ?? t("projects:grid.missing"))
                .join("、"),
            );
          return encodeCell(cellValue(row, key, db, t));
        })
        .join("\t"),
    )
    .join("\n");
}

// Excel quotes embedded tabs, newlines and escaped quotation marks.
function parseTSV(input: string) {
  const text = input.replace(/\r\n?/g, "\n").replace(/\n$/, "");
  const rows = [[""]];
  let quoted = false;
  let closed = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i],
      row = rows[rows.length - 1],
      col = row.length - 1;
    if (closed && c !== "\t" && c !== "\n") return null;
    closed = false;
    if (c === '"' && quoted && text[i + 1] === '"') {
      row[col] += c;
      i++;
    } else if (c === '"' && (quoted || !row[col])) {
      closed = quoted;
      quoted = !quoted;
    } else if (!quoted && c === "\n") rows.push([""]);
    else if (!quoted && c === "\t") row.push("");
    else row[col] += c;
  }
  return quoted ? null : rows;
}

type RefColumn = "pageIds" | "fieldIds" | "storyIds" | "appId";
function resolve(key: RefColumn, text: string, db: GridIndex, t: TFunction) {
  const ids = new Set<string>();
  const tokens =
    key === "appId"
      ? [text]
      : text
          .split(/[、,，]/)
          .map((s) => s.trim())
          .filter(Boolean);
  for (const token of tokens) {
    const exact = db[key].get(token);
    if (exact) {
      ids.add(exact.id);
      continue;
    }
    const matches = [...db[key].values()].filter((r) => r.name === token);
    if (!matches.length)
      return { error: t("projects:grid.noMatch", { token }) };
    if (matches.length > 1) {
      const options = matches
        .map((m) => {
          const app = db.appId.get(db.pageIds.get(m.id)?.appId ?? "");
          const page = db.pageIds.get(m.id);
          const obj = db.objects.get(db.fieldIds.get(m.id)?.objectId ?? "");
          const parts =
            key === "pageIds"
              ? [app?.name, page?.role]
              : key === "fieldIds"
                ? [obj?.name]
                : [];
          return [...parts, m.name, m.id].filter(Boolean).join(" / ");
        })
        .join("、");
      return { error: t("projects:grid.ambiguous", { options }) };
    }
    ids.add(matches[0].id);
  }
  return { ids: [...ids] };
}

export type PastePreview = {
  original: RequirementDocument;
  next?: RequirementDocument;
  error?: string;
  cells: { position: string; before: string; after: string; error?: string }[];
};
export function previewPaste(
  doc: RequirementDocument,
  rows: Step[],
  keys: Column[],
  area: Bounds,
  text: string,
  t: TFunction,
): PastePreview {
  const cells: PastePreview["cells"] = [];
  const parsed = parseTSV(text);
  if (!parsed || parsed.some((r) => r.length !== parsed[0].length))
    return {
      original: doc,
      cells,
      error: t(parsed ? "projects:grid.invalid" : "projects:grid.badText"),
    };
  const changes = new Map<string, Step>();
  const db = gridIndex(doc);
  for (const [i, values] of parsed.entries()) {
    const step = rows[area.top + i];
    const next = { ...step };
    for (const [j, value] of values.entries()) {
      const key = keys[area.left + j],
        text = value.trim();
      if (!step || !key) {
        const position = t("projects:grid.rowCol", {
          row: area.top + i + 1,
          col: area.left + j + 1,
        });
        cells.push({
          position,
          before: "",
          after: text,
          error: t("projects:grid.bounds"),
        });
        continue;
      }
      const position = t("projects:grid.cell", {
        step: step.id,
        column: t("projects:grid." + key),
      });
      let error: string | undefined;
      if (key === "name" || key === "role") {
        if (key === "name" && !text) error = t("projects:grid.required");
        else next[key] = text;
      } else if (
        key === "appId" ||
        key === "storyIds" ||
        key === "fieldIds" ||
        key === "pageIds"
      ) {
        const result = resolve(key, text, db, t);
        if (result.ids) {
          if (key === "appId") next.appId = result.ids[0];
          else next[key] = result.ids;
        } else error = result.error;
      } else error = t("projects:grid.locked");
      cells.push({
        position,
        before: cellValue(step, key, db, t),
        after: error ? text : cellValue(next, key, db, t),
        error,
      });
    }
    if (step) changes.set(step.id, next);
  }
  const next = cells.some((c) => c.error)
    ? undefined
    : { ...doc, steps: doc.steps.map((s) => changes.get(s.id) ?? s) };
  return { original: doc, cells, next };
}
