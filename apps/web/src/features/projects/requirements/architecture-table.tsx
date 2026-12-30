import { useEffect, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { Button } from "@/components/ui/button";
import { ArchitectureCell } from "./architecture-cell";
import {
  Table,
  TableHeader,
  TableRow,
  TableBody,
  TableCell,
  TableHead,
} from "@/components/ui/table";
import type { ArchitectureProps, ArchitectureRow } from "./architecture-data";

const features = tableFeatures({});
const pageColumns = [
  "id",
  "page",
  "version",
  "role",
  "steps",
  "stories",
  "rule",
  "parent",
  "usedFields",
  "source",
] as const;
const fieldColumns = [
  "id",
  "field",
  "version",
  "kind",
  "steps",
  "stories",
  "rule",
  "reference",
  "usedPages",
  "source",
] as const;
type Column = (typeof pageColumns)[number] | (typeof fieldColumns)[number];
type Entry =
  | { id: string; row: ArchitectureRow }
  | { id: string; group: ArchitectureRow["group"]; count: number };
function grouped(rows: ArchitectureRow[]) {
  const groups = new Map<string, ArchitectureRow[]>();
  for (const row of rows) {
    const key = row.group?.id ?? "";
    const list = groups.get(key);
    if (list) list.push(row);
    else groups.set(key, [row]);
  }
  const entries: Entry[] = [];
  for (const [key, list] of groups) {
    entries.push({ id: "g/" + key, group: list[0].group, count: list.length });
    for (const row of list) entries.push({ id: "r/" + row.record.id, row });
  }
  return entries;
}

export function ArchitectureTable({
  rows,
  doc,
  kind,
  readOnly,
  selectedId,
  onSelect,
  onChange,
  onEdit,
  onStep,
  onStory,
  onRef,
}: ArchitectureProps & { rows: ArchitectureRow[] }) {
  const { t } = useTranslation("projects");
  const tableRef = useRef<HTMLTableElement>(null);
  const keys = kind === "pages" ? pageColumns : fieldColumns;
  const data = useMemo(() => grouped(rows), [rows]);
  const columns = useMemo<ColumnDef<typeof features, Entry>[]>(
    () => keys.map((id) => ({ id, header: t("architecture." + id) })),
    [keys, t],
  );
  const table = useTable({
    features,
    columns,
    data,
    getRowId: (entry) => entry.id,
  });
  useEffect(() => {
    const row = tableRef.current?.querySelector<HTMLTableRowElement>(
      'tr[aria-selected="true"]',
    );
    const container = tableRef.current?.parentElement;
    if (row && container) {
      const y = row.offsetTop - container.scrollTop;
      if (y < 36 || y + row.offsetHeight > container.clientHeight)
        container.scrollTop = row.offsetTop - container.clientHeight * 0.4;
    }
  }, [selectedId, rows]);

  function content(row: ArchitectureRow, key: Column) {
    const { record, parent, related, direct, stories } = row;
    switch (key) {
      case "id":
        return (
          <Button
            type="button"
            variant="link"
            size="xs"
            title={t(readOnly ? "architecture.view" : "architecture.edit")}
            onClick={() => onEdit(kind, record.id)}
          >
            {record.id}
          </Button>
        );
      case "page":
      case "field":
      case "role":
      case "kind":
      case "rule":
      case "source":
        return (
          <ArchitectureCell
            {...{ doc, kind, readOnly, onSelect, onChange, record }}
            header={key}
          />
        );
      case "version":
        return record.version;
      case "parent":
      case "reference":
        if (parent)
          return (
            <Button
              type="button"
              variant="link"
              size="xs"
              onClick={() =>
                kind === "pages"
                  ? onSelect(parent.id)
                  : onEdit("objects", parent.id)
              }
            >
              {parent.name}
            </Button>
          );
        if ("parentId" in record)
          return t(
            record.parentId ? "architecture.unknown" : "architecture.top",
          );
        return t(
          record.refObjectId ? "architecture.unknown" : "architecture.none",
        );
      case "steps":
      case "stories":
      case "usedFields":
      case "usedPages": {
        const list =
          key === "steps" ? direct : key === "stories" ? stories : related;
        return list.length ? (
          <div className="architecture-links">
            {list.map((item) => (
              <Button
                key={item.id}
                type="button"
                variant="link"
                size="xs"
                title={item.name}
                onClick={() =>
                  key === "steps"
                    ? onStep(item.id)
                    : key === "stories"
                      ? onStory(item.id)
                      : onRef(kind === "pages" ? "fields" : "pages", item.id)
                }
              >
                {item.name}
              </Button>
            ))}
          </div>
        ) : (
          "—"
        );
      }
    }
  }

  return (
    <Table
      ref={tableRef}
      className="architecture-table"
      aria-label={t("architecture." + kind)}
    >
      <TableHeader>
        {table.getHeaderGroups().map((group) => (
          <TableRow key={group.id}>
            {group.headers.map((header) => (
              <TableHead
                key={header.id}
                scope="col"
                data-key={header.column.id}
              >
                <table.FlexRender header={header} />
              </TableHead>
            ))}
          </TableRow>
        ))}
      </TableHeader>
      <TableBody>
        {table.getRowModel().rows.map(({ original: item }) => {
          if ("group" in item) {
            return (
              <TableRow key={item.id} className="architecture-group">
                <TableCell colSpan={keys.length}>
                  <span>
                    {item.group?.name ?? t("architecture.unknown")}{" "}
                    <small>
                      {t("architecture.count", { total: item.count })}
                    </small>
                  </span>
                </TableCell>
              </TableRow>
            );
          }
          const { row } = item;
          return (
            <TableRow
              key={item.id}
              aria-selected={row.record.id === selectedId}
              onClick={(event) => {
                if (!(event.target as Element).closest("button,input,textarea"))
                  onSelect(row.record.id);
              }}
            >
              {keys.map((key) => (
                <TableCell key={key} data-key={key}>
                  {content(row, key)}
                </TableCell>
              ))}
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
