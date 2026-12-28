import type {
  RuntimeMenuItem,
  RuntimeMenuPosition as Position,
} from "@/api/generated/runtime";

export type MenuRow = RuntimeMenuItem & { position: Position };
export type PlacementEdit = {
  row: MenuRow;
  kind: "edit" | "domain" | "group";
};

export function groupKey(p: Position) {
  return JSON.stringify([p.domain, p.group]);
}

function compare(a: string, b: string) {
  return a < b ? -1 : a > b ? 1 : 0;
}

// Match the server's stable domain/group sort. Within a group, operations
// explicitly arrange the affected rows without touching other menu keys.
function sortGroups(rows: MenuRow[]) {
  return rows.sort(
    ({ position: a }, { position: b }) =>
      a.domainOrder - b.domainOrder ||
      compare(a.domain, b.domain) ||
      a.groupOrder - b.groupOrder ||
      compare(a.group, b.group),
  );
}

export function moveMenu(
  rows: MenuRow[],
  key: string,
  target: Position,
  at?: number,
) {
  const row = rows.find((item) => item.key === key)!;
  const dest = groupKey(target);
  const remaining = rows.filter((item) => item.key !== key);
  const group = remaining.filter((item) => groupKey(item.position) === dest);
  group.splice(at ?? group.length, 0, {
    ...row,
    position: { ...target, recommended: row.position.recommended },
  });
  return sortGroups([
    ...remaining.filter((item) => groupKey(item.position) !== dest),
    ...group.map((item, index) => ({ ...item, sort: index + 1 })),
  ]);
}

export function updateGroup(
  rows: MenuRow[],
  edit: PlacementEdit,
  target: Position,
) {
  if (edit.kind !== "edit") return moveMenu(rows, edit.row.key, target);
  return sortGroups(
    rows.map((row) => {
      const p = row.position;
      if (p.domain !== target.domain) return row;
      const position = {
        ...p,
        domainLabel: target.domainLabel,
        domainOrder: target.domainOrder,
        domainIcon: target.domainIcon,
      };
      if (p.group === target.group) {
        position.groupLabel = target.groupLabel;
        position.groupOrder = target.groupOrder;
      }
      return { ...row, position };
    }),
  );
}

function domainOf(p: Position) {
  return {
    id: p.domain,
    zhCN: p.domainLabel.zhCN,
    en: p.domainLabel.en,
    icon: p.domainIcon,
    order: p.domainOrder,
  };
}
function groupOf(p: Position) {
  return {
    id: p.group,
    domain: p.domain,
    zhCN: p.groupLabel.zhCN,
    en: p.groupLabel.en,
    order: p.groupOrder,
  };
}

export function placementChanges(base: MenuRow[], rows: MenuRow[]) {
  const old = new Map(base.map((row) => [row.key, row]));
  const domains = new Map(
    base.map(({ position: p }) => [p.domain, domainOf(p)]),
  );
  const groups = new Map(
    base.map(({ position: p }) => [groupKey(p), groupOf(p)]),
  );
  const changedDomains = new Map<string, ReturnType<typeof domainOf>>();
  const changedGroups = new Map<string, ReturnType<typeof groupOf>>();
  const orders = rows.flatMap(({ key, sort, position: p }) => {
    const prior = old.get(key)!;
    const group = groupKey(p);
    const d = domainOf(p),
      g = groupOf(p);
    if (JSON.stringify(domains.get(p.domain)) !== JSON.stringify(d))
      changedDomains.set(p.domain, d);
    if (JSON.stringify(groups.get(group)) !== JSON.stringify(g))
      changedGroups.set(group, g);
    return group !== groupKey(prior.position) || sort !== prior.sort
      ? [{ key, sort, domain: p.domain, group: p.group }]
      : [];
  });
  return {
    orders,
    domains: [...changedDomains.values()],
    groups: [...changedGroups.values()],
  };
}
