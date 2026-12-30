import { useMemo, type ReactNode } from "react";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
import type { Collection, RequirementDocument, BusinessObject } from "./model";
import { differences, linkedKinds, releaseScope } from "./review-data";

interface ReviewProps {
  doc: RequirementDocument;
  plan: string;
  version: string;
  previous?: RequirementDocument;
  previousTitle?: string;
  mode: "compare" | "release";
  onEdit: (kind: Collection, id: string) => void;
}
type Open = ReviewProps["onEdit"];
type Item = { cells: ReactNode[] };
const features = tableFeatures({});
function Sheet({
  title,
  headers,
  data,
}: {
  title: string;
  headers: string[];
  data: Item[];
}) {
  const columns = useMemo<ColumnDef<typeof features, Item>[]>(
    () => headers.map((header, index) => ({ id: String(index), header })),
    [headers],
  );
  const table = useTable({ features, data, columns });
  return (
    <Table aria-label={title} className="table-fixed min-w-[640px] text-xs">
      <TableHeader>
        {table.getHeaderGroups().map((row) => (
          <TableRow key={row.id}>
            {row.headers.map((h) => (
              <TableHead
                scope="col"
                key={h.id}
                className="h-auto py-2 whitespace-normal [overflow-wrap:anywhere]"
              >
                <table.FlexRender header={h} />
              </TableHead>
            ))}
          </TableRow>
        ))}
      </TableHeader>
      <TableBody>
        {table.getRowModel().rows.map((r) => (
          <TableRow key={r.id}>
            {r.original.cells.map((cell, i) => (
              <TableCell
                key={i}
                className="align-top whitespace-pre-wrap [overflow-wrap:anywhere]"
              >
                {cell}
              </TableCell>
            ))}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
function Reference({
  kind,
  row,
  open,
  compact = false,
}: {
  kind: Collection;
  row: BusinessObject;
  open: Open;
  compact?: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Button
      variant="link"
      size="xs"
      className="h-auto max-w-full justify-start p-0 text-left whitespace-normal [overflow-wrap:anywhere]"
      title={row.name}
      aria-label={t("projects:review.readRef", {
        kind: t("projects:review." + kind),
        id: row.id,
        name: row.name,
      })}
      onClick={() => open(kind, row.id)}
    >
      {[row.id + "@" + row.version, compact ? "" : row.name].join(" ").trim()}
    </Button>
  );
}
function Compare({
  doc,
  previous,
  version,
  plan,
  previousTitle,
  onEdit,
}: ReviewProps) {
  const { t } = useTranslation();
  const data = useMemo(
    () =>
      previous
        ? differences(previous, doc, t).map(
            ({ kind, row, key, before, after }) => ({
              cells: [
                <div className="flex flex-col items-start gap-1">
                  <span className="text-muted-foreground">
                    {t("projects:review." + kind)}
                  </span>
                  {key === "removed" ? (
                    row.id
                  ) : (
                    <Reference kind={kind} row={row} open={onEdit} />
                  )}
                </div>,
                t("projects:review." + key),
                before || t("projects:review.none"),
                after || t("projects:review.none"),
              ],
            }),
          )
        : [],
    [doc, previous, t, onEdit],
  );
  if (!previous || !data.length)
    return (
      <p className="py-4 text-sm text-muted-foreground">
        {t(previous ? "projects:review.same" : "projects:review.noPrevious")}
      </p>
    );
  return (
    <Sheet
      title={t("projects:review.compare")}
      data={data}
      headers={[
        t("projects:review.item"),
        t("projects:review.changes", { count: data.length }),
        previousTitle || t("projects:review.previous"),
        t("projects:review.revision", { version, plan }),
      ]}
    />
  );
}
function Release({ doc, version, plan, onEdit }: ReviewProps) {
  const { t } = useTranslation();
  const scope = useMemo(() => releaseScope(doc), [doc]);
  const data = useMemo(
    () =>
      scope.map((row) => ({
        cells: [
          <Reference kind="features" row={row.feature} open={onEdit} />,
          <Badge variant={row.included ? "default" : "outline"}>
            {t("projects:review." + row.feature.status)}
          </Badge>,
          row.apps.length ? (
            <div className="flex flex-col items-start gap-1">
              {row.apps.map((app) => (
                <Reference key={app.id} kind="apps" row={app} open={onEdit} />
              ))}
            </div>
          ) : (
            t("projects:review.none")
          ),
          row.flows.length
            ? linkedKinds.map(
                (kind) =>
                  row[kind].length > 0 && (
                    <div
                      key={kind}
                      className="flex flex-wrap items-baseline gap-x-2"
                    >
                      <span className="text-muted-foreground">
                        {t("projects:review." + kind)}
                      </span>
                      {row[kind].map((record) => (
                        <Reference
                          key={record.id}
                          kind={kind}
                          row={record}
                          open={onEdit}
                          compact
                        />
                      ))}
                    </div>
                  ),
              )
            : t("projects:review.none"),
        ],
      })),
    [scope, onEdit, t],
  );
  return (
    <div className="min-w-0 space-y-2 text-sm">
      <div className="flex flex-wrap justify-between gap-2">
        <strong>
          {t("projects:review.releaseSummary", {
            count: scope.filter((row) => row.included).length,
          })}
        </strong>
        <span>{t("projects:review.revision", { version, plan })}</span>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("projects:review.releaseHint")}
      </p>
      {data.length ? (
        <Sheet
          data={data}
          title={t("projects:review.release")}
          headers={["features", "status", "applications", "details"].map((k) =>
            t("projects:review." + k),
          )}
        />
      ) : (
        <p>{t("projects:review.empty")}</p>
      )}
    </div>
  );
}
export function Review(props: ReviewProps) {
  return props.mode === "release" ? (
    <Release {...props} />
  ) : (
    <Compare {...props} />
  );
}
