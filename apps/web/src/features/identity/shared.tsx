import { Badge } from "@/components/ui/badge";
import {
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { Empty } from "@/components/ui/empty";
import { PageControls } from "@/components/shared/page-controls";
import { Checkbox } from "@/components/ui/checkbox";
import { useConfiguration } from "@/features/governance/runtime";
import { useSession } from "./auth";
import {
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type CSSProperties,
} from "react";
import { useQueryClient } from "@tanstack/react-query";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import { Search, Inbox, MoreHorizontal } from "lucide-react";
import {
  getIdentitySnapshotQueryKey,
  getIdentityMeQueryKey,
  useIdentitySnapshot,
} from "@/api/generated/baseline";
import type { AdminSnapshot } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
export {
  ErrorBanner,
  SuccessNotice,
  Loading,
} from "@/components/shared/feedback";
export {
  firstFormError,
  errorText,
  validationText,
  importRowErrorText,
} from "@/lib/error-text";
export { EditorDialog } from "@/components/shared/editor-dialog";
export { BrandMark } from "@/features/identity/brand-mark";

const empty: AdminSnapshot = {
  accounts: [],
  organizations: [],
  departments: [],
  roles: [],
  permissions: [],
  catalog: [],
};
export function useAdminData() {
  const session = useSession();
  const query = useIdentitySnapshot({
    query: {
      retry: false,
      staleTime: 15000,
      queryKey: [
        ...getIdentitySnapshotQueryKey(),
        session.tenantId,
        session.account.id,
        session.identityBindingId,
      ],
    },
  });
  return {
    ...query,
    data: query.data?.status === 200 ? query.data.data : empty,
  };
}
export function useRefreshAdmin() {
  const client = useQueryClient();
  return async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: getIdentitySnapshotQueryKey() }),
      client.invalidateQueries({ queryKey: getIdentityMeQueryKey() }),
    ]);
  };
}
export function initials(value: string) {
  return value
    .split(/\s+/)
    .map((part) => part[0])
    .slice(0, 2)
    .join("")
    .toUpperCase();
}
export function StatusBadge({ status }: { status: string }) {
  const { t } = useTranslation();
  return (
    <Badge
      variant="outline"
      className={`entity-status ${status === "active" ? "is-active" : "is-inactive"}`}
    >
      <i />
      {status === "active"
        ? t("admin:status.active")
        : t("admin:status.inactive")}
    </Badge>
  );
}
/**
 * StateBadge shows a business state with the same pill as StatusBadge. The
 * caller passes the translated label because each module owns its state names.
 */
export function StateBadge({ label, tone }: { label: string; tone: string }) {
  return (
    <Badge
      variant="outline"
      className={`entity-status ${tone === "active" ? "is-active" : "is-inactive"}`}
    >
      <i />
      {label}
    </Badge>
  );
}

/** stateTone maps a business state onto the two tones the pill supports. */
export function stateTone(status: string): string {
  return ["active", "in_progress", "done", "completed"].includes(status)
    ? "active"
    : "inactive";
}

export function ScopeLabel({ scope }: { scope: string }) {
  const { t } = useTranslation();
  const values: Record<string, string> = {
    ALL: t("admin:permissions.all"),
    ORGANIZATION: t("admin:permissions.organization"),
    DEPARTMENT: t("admin:permissions.department"),
    DEPARTMENT_TREE: t("admin:permissions.departmentTree"),
    OWN: t("admin:permissions.own"),
    CUSTOM: t("admin:permissions.custom"),
  };
  return (
    <Badge variant="outline" className="scope-badge">
      {values[scope] ?? scope}
    </Badge>
  );
}
export function ShortDate({ value }: { value: string }) {
  const config = useConfiguration();
  const { t, i18n } = useTranslation();
  return (
    <time dateTime={value || undefined}>
      {value
        ? new Intl.DateTimeFormat(i18n.resolvedLanguage, {
            timeStyle: "short",
            hourCycle: config.value("display.hour24", true) ? "h23" : "h12",
            dateStyle: config.value("display.dateStyle", "short") as
              "short" | "medium" | "long",
            timeZone: String(config.value("display.timezone", "Asia/Shanghai")),
          }).format(new Date(value))
        : t("admin:fields.never")}
    </time>
  );
}
/**
 * RowActions is the one place a table row exposes its commands. Keeping it here
 * means every list — accounts, organizations, projects, articles — shows the
 * same overflow menu instead of a row of buttons.
 */
export function RowActions({
  actions,
}: {
  actions: {
    label: string;
    icon: ReactNode;
    onClick: () => void;
    danger?: boolean;
  }[];
}) {
  const { t } = useTranslation();
  if (actions.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            className="row-more"
            aria-label={t("admin:fields.actions")}
          >
            <MoreHorizontal size={18} />
          </Button>
        }
      />
      <DropdownMenuContent align="end">
        {actions.map((action) => (
          <DropdownMenuItem
            key={action.label}
            className={action.danger ? "destructive-menu-item" : ""}
            onClick={action.onClick}
          >
            {action.icon}
            {action.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
export function EmptyState({ description }: { description?: string } = {}) {
  const { t } = useTranslation();
  return (
    <Empty className="admin-empty">
      <EmptyMedia className="admin-empty-icon">
        <Inbox size={25} />
      </EmptyMedia>
      <EmptyTitle>{t("admin:feedback.empty")}</EmptyTitle>
      <EmptyDescription>
        {description ?? t("admin:feedback.emptyHint")}
      </EmptyDescription>
    </Empty>
  );
}
export function ListSearch({
  value,
  onChange,
  serverSearch = false,
  navigationKey,
}: {
  value: string;
  onChange: (value: string) => void;
  serverSearch?: boolean;
  navigationKey?: string;
}) {
  const { t } = useTranslation();
  const source = navigationKey ?? value;
  const [draft, setDraft] = useState<{
    source: string;
    text: string;
    composing: boolean;
  }>();
  // A URL change (including Back) supersedes any uncommitted keystrokes.
  if (draft && (draft.source !== source || !serverSearch)) setDraft(undefined);
  const commit = useEffectEvent(onChange);
  useEffect(() => {
    if (
      !serverSearch ||
      !draft ||
      draft.composing ||
      draft.source !== source ||
      draft.text === value
    )
      return;
    const timer = window.setTimeout(() => commit(draft.text), 250);
    return () => window.clearTimeout(timer);
  }, [draft, source, value, serverSearch]);
  return (
    <div className="list-search">
      <Search size={15} />
      <Input
        aria-label={t("admin:search.local")}
        placeholder={t("admin:search.local")}
        value={draft?.text ?? value}
        onCompositionStart={(event) => {
          if (serverSearch)
            setDraft({
              source,
              text: event.currentTarget.value,
              composing: true,
            });
        }}
        onCompositionEnd={(event) => {
          if (serverSearch)
            setDraft({
              source,
              text: event.currentTarget.value,
              composing: false,
            });
        }}
        onChange={(event) => {
          const text = event.currentTarget.value;
          if (serverSearch)
            setDraft((current) => ({
              source,
              text,
              composing: current?.composing ?? false,
            }));
          else onChange(text);
        }}
      />
    </div>
  );
}
const tableOptions = tableFeatures({});
export type AdminColumn<T> = {
  id: string;
  header: string;
  renderHeader?: (visible: T[]) => ReactNode;
  cell: (row: T) => ReactNode;
  className?: string;
  style?: CSSProperties;
};
export function DataTable<T extends { id: number | string }>({
  rows,
  columns,
  selectable = false,
  selection,
  onSelectionChange,
  serverPage = false,
  loading,
  unavailable = false,
  framed = false,
  emptyMessage,
  onRowClick,
}: {
  rows: T[];
  columns: AdminColumn<T>[];
  selectable?: boolean;
  selection?: ReadonlySet<T["id"]>;
  onSelectionChange?: (selected: Set<T["id"]>) => void;
  serverPage?: boolean;
  loading?: boolean;
  unavailable?: boolean;
  framed?: boolean;
  emptyMessage?: string;
  onRowClick?: (row: T) => void;
}) {
  const { t } = useTranslation();
  const [page, setPage] = useState(1);
  const [localSelected, setLocalSelected] = useState<Set<T["id"]>>(new Set());
  const selected = selection ?? localSelected;
  const setSelected = onSelectionChange ?? setLocalSelected;
  const config = useConfiguration();
  const body = useRef<HTMLTableSectionElement>(null);
  // Preserve tall, wrapped rows as well as the usual fixed-height rows.
  // Observe only tables that opt into the loading state, without forcing a
  // synchronous layout read or rendering on every size change.
  useLayoutEffect(() => {
    const section = body.current;
    if (
      loading !== false ||
      unavailable ||
      !section ||
      typeof ResizeObserver === "undefined"
    )
      return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry.contentRect.height > 0)
        section.style.setProperty(
          "--previous-table-height",
          `${entry.contentRect.height}px`,
        );
      else if (!section.rows.length)
        section.style.removeProperty("--previous-table-height");
    });
    observer.observe(section);
    return () => observer.disconnect();
  }, [loading, unavailable, framed]);
  const pageSize = serverPage
    ? Math.max(1, rows.length)
    : Number(config.value("display.pageSize", 8));
  const pages = Math.max(1, Math.ceil(rows.length / pageSize));
  const current = Math.min(page, pages);
  const visible = useMemo(
    () =>
      serverPage
        ? rows
        : rows.slice((current - 1) * pageSize, current * pageSize),
    [rows, current, pageSize, serverPage],
  );
  // A different query may have no data until the next page arrives. Retain
  // its predecessor's dimensions only, never the previous records.
  const [rowCount, setRowCount] = useState(visible.length);
  if (loading === false && !unavailable && rowCount !== visible.length)
    setRowCount(visible.length);
  const byId = useMemo(
    () => new Map(columns.map((column) => [column.id, column])),
    [columns],
  );
  const defs = useMemo<ColumnDef<typeof tableOptions, T>[]>(
    () =>
      columns.map((column) => ({
        id: column.id,
        header: column.header,
      })),
    [columns],
  );
  const table = useTable({
    features: tableOptions,
    data: visible,
    columns: defs,
    getRowId: (row) => String(row.id),
  });
  const toggle = (id: T["id"]) => {
    const next = new Set(selected);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setSelected(next);
  };
  const content = (
    <>
      <div className="admin-table-scroll">
        {loading && (
          <span role="status" className="sr-only">
            {t("admin:feedback.loading")}
          </span>
        )}
        <Table aria-busy={loading}>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {selectable && (
                  <TableHead className="selection-cell">
                    <Checkbox
                      aria-label={t("admin:actions.selectAll")}
                      disabled={loading || unavailable}
                      checked={
                        !loading &&
                        !unavailable &&
                        visible.length > 0 &&
                        visible.every((row) => selected.has(row.id))
                      }
                      onCheckedChange={(checked) =>
                        setSelected(
                          checked
                            ? new Set(visible.map((row) => row.id))
                            : new Set(),
                        )
                      }
                    />
                  </TableHead>
                )}
                {group.headers.map((header) => (
                  <TableHead
                    key={header.id}
                    style={byId.get(header.column.id)?.style}
                    className={byId.get(header.column.id)?.className}
                  >
                    {byId
                      .get(header.column.id)
                      ?.renderHeader?.(
                        loading || unavailable ? [] : visible,
                      ) ?? <table.FlexRender header={header} />}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody
            ref={body}
            style={
              loading ? { height: "var(--previous-table-height)" } : undefined
            }
            aria-hidden={loading || unavailable || undefined}
          >
            {unavailable
              ? null
              : loading
                ? Array.from(
                    {
                      length:
                        rowCount ||
                        visible.length ||
                        Number(config.value("display.pageSize", 8)),
                    },
                    (_, index) => (
                      <TableRow key={`loading-${index}`}>
                        {selectable && (
                          <TableCell className="selection-cell">
                            <Skeleton className="size-4 animate-none" />
                          </TableCell>
                        )}
                        {columns.map((column) => (
                          <TableCell
                            key={column.id}
                            style={column.style}
                            className={column.className}
                          >
                            <Skeleton className="h-3 w-3/4 max-w-36 animate-none" />
                          </TableCell>
                        ))}
                      </TableRow>
                    ),
                  )
                : table.getRowModel().rows.map((row) => (
                    <TableRow
                      key={row.id}
                      tabIndex={onRowClick ? 0 : undefined}
                      onClick={(event) => {
                        if (
                          onRowClick &&
                          !(event.target as HTMLElement).closest(
                            "a,button,input,select,textarea",
                          )
                        )
                          onRowClick(row.original);
                      }}
                      onKeyDown={(event) => {
                        if (
                          onRowClick &&
                          event.key === "Enter" &&
                          event.target === event.currentTarget
                        )
                          onRowClick(row.original);
                      }}
                      data-selected={selected.has(row.original.id) || undefined}
                    >
                      {selectable && (
                        <TableCell className="selection-cell">
                          <Checkbox
                            aria-label={t("admin:accounts.details")}
                            checked={selected.has(row.original.id)}
                            onCheckedChange={() => toggle(row.original.id)}
                          />
                        </TableCell>
                      )}
                      {row.getAllCells().map((cell) => (
                        <TableCell
                          key={cell.id}
                          style={byId.get(cell.column.id)?.style}
                          className={byId.get(cell.column.id)?.className}
                        >
                          {/* Domain render callbacks return elements; invoking them keeps child component identity stable across query updates. */}
                          {byId.get(cell.column.id)?.cell(row.original)}
                        </TableCell>
                      ))}
                    </TableRow>
                  ))}
          </TableBody>
        </Table>
        {!loading && !unavailable && rows.length === 0 && (
          <EmptyState description={emptyMessage} />
        )}
      </div>
      {!serverPage && !unavailable && (
        <PageControls
          className="table-pagination"
          compact
          summary={
            loading
              ? undefined
              : t("admin:feedback.rows", {
                  from: rows.length ? (current - 1) * pageSize + 1 : 0,
                  to: Math.min(current * pageSize, rows.length),
                  total: rows.length,
                })
          }
          current={
            loading
              ? t("admin:feedback.loading")
              : t("admin:feedback.page", { page: current, total: pages })
          }
          previous={{
            label: t("admin:actions.previous"),
            disabled: loading || current === 1,
            onClick: () => {
              onSelectionChange?.(new Set());
              setPage(current - 1);
            },
          }}
          next={{
            label: t("admin:actions.next"),
            disabled: loading || current === pages,
            onClick: () => {
              onSelectionChange?.(new Set());
              setPage(current + 1);
            },
          }}
        />
      )}
    </>
  );
  return framed ? (
    <Card variant="flush" className="overflow-hidden">
      {content}
    </Card>
  ) : (
    content
  );
}
