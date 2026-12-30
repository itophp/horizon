import type { TFunction } from "i18next";
import type { CanvasScene } from "./graph-canvas";
import type { ArchitectureRow } from "./architecture-data";
import type { Collection, RequirementDocument } from "./model";

export type ArchitectureMode = "tree" | "jumps" | "objects" | "impact";
type Action = { kind: Collection; id: string; edit?: boolean };
type Target = { id: string; name: string };

// Hierarchy edges and navigation actions are independent, even when they connect the same pages.
export function architectureScene(
  doc: RequirementDocument,
  mode: ArchitectureMode,
  selected: ArchitectureRow | undefined,
  hits: Set<string>,
  t: TFunction<"projects">,
) {
  const nodes: CanvasScene["nodes"] = [];
  const edges: CanvasScene["edges"] = [];
  const actions = new Map<string, Action>();
  const keys = new Map<string, CanvasScene["nodes"][number]>();
  const nodeId = (kind: Collection, id: string) => JSON.stringify([kind, id]);
  const choice = selected?.record.id;
  function add(
    kind: Collection,
    row: Target,
    detail: string,
    action: Action,
    active = false,
    muted = false,
  ) {
    const key = "n" + nodes.length;
    const node = {
      key,
      name: row.name,
      detail,
      selected: active,
      related: false,
      dependency: false,
      muted: muted && !active,
    };
    keys.set(nodeId(kind, row.id), node);
    actions.set(key, action);
    nodes.push(node);
  }
  function join(
    from: Action,
    to: Action,
    label: string,
    action: Action,
    focus?: boolean,
  ) {
    const a = keys.get(nodeId(from.kind, from.id));
    const b = keys.get(nodeId(to.kind, to.id));
    if (!a || !b) return;
    const key = "e" + edges.length;
    const title = [t("graph.branch", { from: a.name, to: b.name }), label]
      .filter(Boolean)
      .join(" · ");
    edges.push({
      key,
      source: a.key,
      target: b.key,
      label,
      title,
      dashed: false,
      selected: focus ?? (a.selected || b.selected),
      muted: a.muted && b.muted,
    });
    actions.set(key, action);
  }

  if (mode === "tree" || mode === "jumps") {
    const apps = new Map(doc.apps.map((app) => [app.id, app]));
    if (mode === "tree") {
      const appIds = new Set(doc.pages.map((page) => page.appId));
      for (const app of doc.apps)
        if (appIds.has(app.id)) {
          add("apps", app, app.group, { kind: "apps", id: app.id, edit: true });
        }
    }
    for (const page of doc.pages)
      add(
        "pages",
        page,
        mode === "tree" ? page.role : (apps.get(page.appId)?.name ?? ""),
        { kind: "pages", id: page.id },
        page.id === choice,
        !hits.has(page.id),
      );
    for (const page of doc.pages) {
      const current: Action = { kind: "pages", id: page.id };
      if (mode === "tree") {
        const parent: Action = page.parentId
          ? { kind: "pages", id: page.parentId }
          : { kind: "apps", id: page.appId };
        join(parent, current, "", current);
      } else {
        for (const jump of page.jumps)
          join(current, { kind: "pages", id: jump.to }, jump.condition, {
            ...current,
            edit: true,
          });
      }
    }
  } else if (mode === "objects") {
    const fields = new Map<string, typeof doc.fields>();
    for (const field of doc.fields) {
      const list = fields.get(field.objectId);
      if (list) list.push(field);
      else fields.set(field.objectId, [field]);
    }
    for (const object of doc.objects) {
      const items = fields.get(object.id) ?? [];
      const active = object.id === selected?.group?.id;
      const member = items.find((field) => hits.has(field.id)) ?? items[0];
      const action: Action = member
        ? { kind: "fields", id: member.id }
        : { kind: "objects", id: object.id, edit: true };
      const detail = [
        t("architecture.count", { total: items.length }),
        active && selected?.record.name,
      ]
        .filter(Boolean)
        .join(" · ");
      add("objects", object, detail, action, active);
    }
    for (const field of doc.fields)
      if (field.refObjectId) {
        join(
          { kind: "objects", id: field.objectId },
          { kind: "objects", id: field.refObjectId },
          field.name,
          { kind: "fields", id: field.id },
          field.id === choice,
        );
      }
  } else if (selected) {
    const root: Action = { kind: "fields", id: selected.record.id };
    add("fields", selected.record, selected.group?.name ?? "", root, true);
    for (const page of selected.related) {
      const action: Action = { kind: "pages", id: page.id };
      add("pages", page, t("architecture.usedPages"), action);
      join(root, action, "", action);
    }
    for (const story of selected.stories)
      add("stories", story, t("architecture.stories"), {
        kind: "stories",
        id: story.id,
      });
    for (const step of [...selected.direct, ...selected.indirect]) {
      const action: Action = { kind: "steps", id: step.id };
      add("steps", step, step.role, action);
      if (step.fieldIds.includes(selected.record.id))
        join(root, action, "", action);
      for (const id of new Set(step.pageIds))
        join({ kind: "pages", id }, action, "", action);
      for (const id of new Set(step.storyIds)) {
        const story: Action = { kind: "stories", id };
        join(action, story, "", story);
      }
    }
  }
  const topology = JSON.stringify([
    mode,
    [...keys.keys()],
    edges.map((edge) => [edge.source, edge.target]),
  ]);
  return { model: { nodes, edges, topology }, actions };
}
