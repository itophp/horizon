import { Badge } from "@/components/ui/badge";
import { Alert } from "@/components/ui/alert";
import {
  EmptyDescription,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty";
import { Spinner } from "@/components/ui/spinner";
import { Empty } from "@/components/ui/empty";
import { PageControls } from "@/components/shared/page-controls";
import { Checkbox } from "@/components/ui/checkbox";
import { useConfiguration } from "@/features/governance/runtime";
import { useSession } from "./auth";
import { useMemo, useState, type ReactNode, type CSSProperties } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { i18n } from "@/i18n";
import {
  Search,
  Inbox,
  AlertCircle,
  Check,
  X,
  MoreHorizontal,
} from "lucide-react";
import {
  getIdentitySnapshotQueryKey,
  getIdentityMeQueryKey,
  useIdentitySnapshot,
} from "@/api/generated/baseline";
import type { AdminSnapshot } from "@/api/generated/models";
import { ApiError } from "@/api/client/request";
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
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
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
export function firstFormError(errors: object, path = ""): string | undefined {
  if ("message" in errors && typeof errors.message === "string")
    return path ? `${path} · ${errors.message}` : errors.message;
  if ("type" in errors && typeof errors.type === "string") return;
  for (const [key, value] of Object.entries(errors)) {
    if (value && typeof value === "object") {
      const message = firstFormError(
        value,
        key === "root" ? "" : path ? `${path}.${key}` : key,
      );
      if (message) return message;
    }
  }
}

export function importRowErrorText(
  message: string,
  labelKey: string,
  reasonPrefix: string,
  t: TFunction,
) {
  const [row, field, reason, ...constraint] = message.split(":");
  const reasonKey = reasonPrefix + reason;
  return t(labelKey, {
    row,
    field,
    reason:
      reasonPrefix && i18n.exists(reasonKey)
        ? t(reasonKey)
        : errorText(
            new ApiError("invalid", 400, {
              reason,
              field,
              constraint: constraint.join(":"),
            }),
            t,
          ),
  });
}

export function errorText(error: unknown, t: TFunction) {
  const code = error instanceof ApiError ? error.code : "internal";
  if (error instanceof ApiError && error.issue) {
    const { reason, field, constraint } = error.issue;
    for (const group of ["issue", "business"]) {
      const key = `admin:errors.${group}.${reason}`;
      if (i18n.exists(key)) {
        return t(key, {
          field: field || t("admin:errors.requestInput"),
          constraint: constraint ?? "",
        });
      }
    }
    if (/^[a-z][a-z0-9_.-]*$/i.test(reason)) {
      const reported = t("admin:errors.reportedCode", { code: reason });
      return error.reference
        ? t("admin:errors.withReference", {
            message: reported,
            reference: error.reference,
          })
        : reported;
    }
  }
  const modelIssue =
    /^(ai_model_incomplete|ai_model_type_unsupported)\.(deepseek|glm|bailian|legacy-embedding|custom(?:-[a-z0-9-]+)?)\.(models|default|workspace|assistant|knowledge|workflow|runtimeDesign|projectImport|eventTrigger|automation)$/.exec(
      code,
    );
  if (modelIssue) {
    const [, kind, profile, use] = modelIssue;
    return t(`governance:aiSettings.errors.${kind}`, {
      model: t(
        `governance:choices.${profile.startsWith("custom-") ? "custom" : profile}`,
      ),
      scene: t(
        use === "default"
          ? "governance:labels.aiModels_default"
          : use === "models"
            ? "governance:aiSettings.tabs.models"
            : `governance:labels.aiModels_route_${use}`,
      ),
    });
  }
  const messages: Record<string, string> = {
    ai_embedding_incomplete: t(
      "governance:aiSettings.errors.embeddingIncomplete",
    ),
    ai_embedding_model_required: t(
      "governance:aiSettings.errors.embeddingModelRequired",
    ),
    ai_model_protocol_mismatch: t(
      "governance:aiSettings.errors.protocolMismatch",
    ),
    ai_embedding_dashscope_invalid: t(
      "governance:aiSettings.errors.dashscopeInvalid",
    ),
    ai_agent_unbound: t("runtime:ai.agentUnbound"),
    ai_quota_exhausted: t("runtime:ai.quotaExhausted"),
    ai_model_image_unsupported: t(
      "governance:aiSettings.errors.ai_model_image_unsupported",
    ),
    ai_model_type_unsupported: t("governance:aiSettings.errors.wrongType"),
    unauthenticated: t("admin:errors.unauthenticated"),
    forbidden: t("admin:errors.forbidden"),
    not_found: t("admin:errors.not_found"),
    conflict: t("admin:errors.conflict"),
    unavailable: t("admin:errors.unavailable"),
    rate_limited: t("admin:errors.rate_limited"),
    internal: t("admin:errors.internal"),
  };
  const specific = `admin:errors.local.${code}`;
  if (i18n.exists(specific)) return t(specific);
  const business = `admin:errors.business.${code}`;
  if (i18n.exists(business))
    return t(business, {
      field: t("admin:errors.requestInput"),
      constraint: "",
    });
  if (code === "invalid") {
    const incomplete = t("admin:errors.missingReason");
    return error instanceof ApiError && error.reference
      ? t("admin:errors.withReference", {
          message: incomplete,
          reference: error.reference,
        })
      : incomplete;
  }
  if (Object.hasOwn(messages, code)) {
    if (code === "internal" && error instanceof ApiError && error.reference)
      return t("admin:errors.withReference", {
        message: messages.internal,
        reference: error.reference,
      });
    return messages[code];
  }
  return /^[a-z][a-z0-9_.-]*$/i.test(code)
    ? t("admin:errors.reportedCode", { code })
    : messages.internal;
}
export function validationText(code: string | undefined, t: TFunction) {
  if (!code) return undefined;
  const messages: Record<string, string> = {
    required: t("admin:validation.required"),
    reason: t("admin:validation.reason"),
    note: t("admin:validation.note"),
    code: t("admin:validation.code"),
    username: t("admin:validation.username"),
    email: t("admin:validation.email"),
    port: t("admin:validation.port"),
    password: t("admin:validation.password"),
    departments: t("admin:validation.departments"),
  };
  if (messages[code]) return messages[code];
  if (/^[a-z][a-z0-9_.-]*$/i.test(code)) {
    const key = `admin:validation.${code}`;
    return i18n.exists(key) ? t(key) : t("admin:errors.reportedCode", { code });
  }
  return code;
}
export function initials(value: string) {
  return value
    .split(/\s+/)
    .map((part) => part[0])
    .slice(0, 2)
    .join("")
    .toUpperCase();
}
export function BrandMark() {
  return (
    <span className="console-brand-mark" aria-hidden="true">
      <svg viewBox="0 0 28 28" fill="none">
        <path
          d="M7 5l16 16M4 10l14 14M11 3l14 14M3 17l8 8"
          stroke="currentColor"
          strokeWidth="3"
          strokeLinecap="round"
        />
      </svg>
    </span>
  );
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
export function ErrorBanner({
  error,
  onRetry,
}: {
  error: unknown;
  onRetry?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Alert className="admin-error" variant="destructive">
      <AlertCircle size={17} />
      <span>{errorText(error, t)}</span>
      {onRetry && (
        <Button variant="ghost" onClick={onRetry}>
          {t("admin:feedback.retry")}
        </Button>
      )}
    </Alert>
  );
}
export function SuccessNotice({
  message,
  onClose,
}: {
  message: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Alert className="admin-toast w-auto" role="status">
      <Check size={17} />
      {message}
      <Button
        variant="ghost"
        onClick={onClose}
        aria-label={t("admin:actions.close")}
      >
        <X size={15} />
      </Button>
    </Alert>
  );
}
export function Loading() {
  const { t } = useTranslation();
  return (
    <div className="admin-loading" role="status">
      <Spinner aria-hidden className="size-[22px] animate-spin" />
      {t("admin:feedback.loading")}
    </div>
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
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="list-search">
      <Search size={15} />
      <Input
        aria-label={t("admin:search.local")}
        placeholder={t("admin:search.local")}
        value={value}
        onChange={(event) => onChange(event.target.value)}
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
  const pageSize = serverPage
    ? Math.max(1, rows.length)
    : Number(config.value("display.pageSize", 8));
  const pages = Math.max(1, Math.ceil(rows.length / pageSize));
  const current = Math.min(page, pages);
  const visible = useMemo(
    () => rows.slice((current - 1) * pageSize, current * pageSize),
    [rows, current, pageSize],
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
        <Table>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {selectable && (
                  <TableHead className="selection-cell">
                    <Checkbox
                      aria-label={t("admin:actions.selectAll")}
                      checked={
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
                    style={
                      columns.find((column) => column.id === header.column.id)
                        ?.style
                    }
                    className={
                      columns.find((column) => column.id === header.column.id)
                        ?.className
                    }
                  >
                    {columns
                      .find((column) => column.id === header.column.id)
                      ?.renderHeader?.(visible) ?? (
                      <table.FlexRender header={header} />
                    )}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {table.getRowModel().rows.map((row) => (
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
                    style={
                      columns.find((column) => column.id === cell.column.id)
                        ?.style
                    }
                    className={
                      columns.find((column) => column.id === cell.column.id)
                        ?.className
                    }
                  >
                    {/* Domain render callbacks return elements; invoking them keeps child component identity stable across query updates. */}
                    {columns
                      .find((column) => column.id === cell.column.id)
                      ?.cell(row.original)}
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {rows.length === 0 && <EmptyState description={emptyMessage} />}
      </div>
      {!serverPage && (
        <PageControls
          className="table-pagination"
          compact
          summary={t("admin:feedback.rows", {
            from: rows.length ? (current - 1) * pageSize + 1 : 0,
            to: Math.min(current * pageSize, rows.length),
            total: rows.length,
          })}
          current={t("admin:feedback.page", { page: current, total: pages })}
          previous={{
            label: t("admin:actions.previous"),
            disabled: current === 1,
            onClick: () => {
              onSelectionChange?.(new Set());
              setPage(current - 1);
            },
          }}
          next={{
            label: t("admin:actions.next"),
            disabled: current === pages,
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
export function EditorDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  wide = false,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  children: ReactNode;
  wide?: boolean;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className={`admin-dialog ${wide ? "dialog-wide" : ""}`}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {children}
      </DialogContent>
    </Dialog>
  );
}
