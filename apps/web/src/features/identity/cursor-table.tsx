import type { UseQueryResult } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { PageControls } from "@/components/shared/page-controls";
import { isTransientQueryError } from "@/lib/query-state";
import { DataTable, ErrorBanner, type AdminColumn } from "./shared";

type CursorQuery = Pick<
  UseQueryResult,
  "isPending" | "isFetching" | "error" | "refetch"
>;

// The query key owns the cursor and access scope. Never copy rows from
// another key. A failed refresh may only show the current page read-only.
export function CursorTable<T extends { id: number | string }>({
  query,
  rows,
  columns,
}: {
  query: CursorQuery;
  rows: T[] | undefined;
  columns: AdminColumn<T>[];
}) {
  const { error, isFetching, isPending, refetch } = query;
  return (
    <>
      {error && (
        <ErrorBanner
          error={error}
          onRetry={
            isFetching
              ? undefined
              : () => void refetch({ cancelRefetch: false })
          }
        />
      )}
      {!error || (rows?.length && isTransientQueryError(error)) ? (
        <DataTable
          framed
          serverPage
          loading={isPending}
          rows={rows ?? []}
          columns={
            error
              ? columns.filter((column) => column.id !== "actions")
              : columns
          }
        />
      ) : null}
    </>
  );
}

export function CursorControls({
  query,
  cursor,
  next,
  onChange,
}: {
  query: CursorQuery;
  cursor: string;
  next?: string;
  onChange: (cursor: string) => void;
}) {
  const { t } = useTranslation();
  if (!cursor && !next && !query.isPending) return null;
  return (
    <PageControls
      first={{
        label: t("admin:security.workspaceMembers.first"),
        disabled: !cursor || query.isFetching,
        onClick: () => onChange(""),
      }}
      next={{
        label: t("admin:actions.next"),
        disabled: !next || query.isFetching || !!query.error,
        onClick: () => onChange(next ?? ""),
      }}
    />
  );
}
