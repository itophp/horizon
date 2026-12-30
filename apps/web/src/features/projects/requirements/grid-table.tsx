import {
  useMemo,
  useState,
  type ReactNode,
  type KeyboardEvent,
  type ClipboardEvent,
  type RefObject,
} from "react";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import { ChevronDown, ChevronRight } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
import {
  cellValue,
  widths,
  type Column,
  type Bounds,
  type GridIndex,
  type grouped,
} from "./grid-data";
import type { GridProps, Step } from "./model";

import { ColumnGrip, CellLinks } from "./grid-column";

const features = tableFeatures({});
type Groups = ReturnType<typeof grouped>;
type Entry =
  | { id: string; group: Groups[number] }
  | { id: string; step: Step; index: number };
interface Props extends Pick<GridProps, "onRef" | "onStory" | "readOnly"> {
  groups: Groups;
  hidden: string[];
  keys: Column[];
  db: GridIndex;
  area: Bounds;
  activeId: string;
  activeColumn: Column;
  toggleGroup: (id: string) => void;
  onCell: (s: Step, key: Column, extend: boolean) => void;
  open: (s: Step, key: Column) => void;
  onKeyDown: (e: KeyboardEvent) => void;
  onCopy: (e: ClipboardEvent) => void;
  onPaste: (e: ClipboardEvent) => void;
  tableRef: RefObject<HTMLTableElement | null>;
  editor: ReactNode;
}

export function StepsTable({
  tableRef,
  groups,
  hidden,
  keys,
  db,
  area,
  activeId,
  activeColumn,
  ...props
}: Props) {
  const { t } = useTranslation();
  const [sizes, setSizes] = useState(widths);
  const data = useMemo(() => {
    const entries: Entry[] = [];
    let index = 0;
    for (const group of groups) {
      entries.push({ id: "group:" + group.flow.id, group });
      if (!hidden.includes(group.flow.id))
        for (const step of group.rows)
          entries.push({ id: "step:" + step.id, step, index: index++ });
    }
    return entries;
  }, [groups, hidden]);
  const defs = useMemo<ColumnDef<typeof features, Entry>[]>(
    () => keys.map((k) => ({ id: k, header: t("projects:grid." + k) })),
    [keys, t],
  );
  const table = useTable({
    features,
    data,
    columns: defs,
    getRowId: (row) => row.id,
  });
  const width = keys.reduce((total, k) => total + sizes[k], 0);
  const frozenNameWidth = "min(" + sizes.name + "px, 40cqi)";
  const renderCell = (s: Step, key: Column, text: string) => {
    if (key === "storyIds" || key === "fieldIds" || key === "pageIds") {
      if (s[key].length && s[key].every((id) => db[key].has(id)))
        return (
          <CellLinks
            db={db}
            onStory={props.onStory}
            onRef={props.onRef}
            step={s}
            column={key}
          />
        );
      return (
        <span className="text-muted-foreground">
          {text ||
            t(
              key === "pageIds"
                ? "projects:grid.noPage"
                : "projects:grid.empty",
            )}
        </span>
      );
    }
    if (key === "edges" && !text)
      return (
        <span className="text-muted-foreground">
          {t("projects:grid.nextEnd")}
        </span>
      );
    return text.replaceAll("\n", "  ");
  };
  return (
    <Table
      className="rqg-steps"
      role="grid"
      ref={tableRef}
      aria-label={t("projects:grid.stepList")}
      aria-readonly={props.readOnly}
      style={{
        width: "calc(" + (width - sizes.name) + "px + " + frozenNameWidth + ")",
        minWidth: "100%",
      }}
      onKeyDown={props.onKeyDown}
      onCopy={props.onCopy}
      onPaste={props.onPaste}
    >
      <colgroup>
        {keys.map((k) => (
          <col
            key={k}
            style={{ width: k === "name" ? frozenNameWidth : sizes[k] }}
          />
        ))}
      </colgroup>
      <TableHeader>
        {table.getHeaderGroups().map((row) => (
          <TableRow key={row.id}>
            {row.headers.map((h) => {
              const key = h.column.id as Column;
              return (
                <TableHead key={key} data-column={key} scope="col">
                  <table.FlexRender header={h} />
                  {key !== "id" && (
                    <ColumnGrip
                      column={key}
                      size={sizes[key]}
                      onResize={(n) => setSizes((s) => ({ ...s, [key]: n }))}
                    />
                  )}
                </TableHead>
              );
            })}
          </TableRow>
        ))}
      </TableHeader>
      <TableBody>
        {table.getRowModel().rows.map(({ original: item, id }) => {
          if ("group" in item) {
            const { flow, rows } = item.group;
            const folded = hidden.includes(flow.id);
            return (
              <TableRow key={id} className="rqg-group">
                <TableCell colSpan={keys.length}>
                  <Button
                    variant="ghost"
                    size="xs"
                    aria-expanded={!folded}
                    onClick={() => props.toggleGroup(flow.id)}
                  >
                    {folded ? <ChevronRight /> : <ChevronDown />}
                    <span>{flow.id}</span>
                    <strong className="truncate">{flow.name}</strong>
                    <span>{flow.version}</span>
                    <span>
                      {t("projects:grid.count", { count: rows.length })}
                    </span>
                  </Button>
                </TableCell>
              </TableRow>
            );
          }
          const { step, index } = item;
          return (
            <TableRow
              key={id}
              data-step={step.id}
              data-active-row={step.id === activeId}
            >
              {keys.map((key, x) => {
                const active = activeId === step.id && key === activeColumn;
                const text = cellValue(step, key, db, t);
                const selected =
                  x >= area.left &&
                  x <= area.right &&
                  index >= area.top &&
                  index <= area.bottom;
                return (
                  <TableCell
                    key={key}
                    data-column={key}
                    data-active={active || undefined}
                    title={text}
                    aria-selected={selected}
                    aria-label={t("projects:grid.cell", {
                      step: step.id,
                      column: t("projects:grid." + key),
                    })}
                    role="gridcell"
                    tabIndex={active ? 0 : -1}
                    onClick={(e) => {
                      if (
                        (e.target as HTMLElement).closest(
                          "input,[role=combobox]",
                        )
                      )
                        return;
                      props.onCell(step, key, e.shiftKey);
                      if (
                        !e.shiftKey &&
                        (key === "edges" ||
                          key === "appId" ||
                          key === "storyIds" ||
                          key === "pageIds" ||
                          key === "fieldIds" ||
                          key === "source" ||
                          key === "description")
                      )
                        props.open(step, key);
                    }}
                    onDoubleClick={(e) => {
                      if (
                        (key === "name" || key === "role" || key === "id") &&
                        !(e.target as HTMLElement).closest("input")
                      )
                        props.open(step, key);
                    }}
                  >
                    {active && props.editor
                      ? props.editor
                      : renderCell(step, key, text)}
                  </TableCell>
                );
              })}
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}
