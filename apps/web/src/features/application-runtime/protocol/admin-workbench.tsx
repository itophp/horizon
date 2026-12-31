import { Alert } from "@/components/ui/alert";
import { runtimeAllows } from "./permission";
import { Spinner } from "@/components/ui/spinner";
import { Badge } from "@/components/ui/badge";
import { PageControls } from "@/components/shared/page-controls";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { RoleChangePreview } from "@/features/identity/role-change-preview";
import { useOperationKey } from "@/features/execution-plans/state";
import { DepartmentMembershipDialog } from "./department-membership-dialog";
import { AccountReference } from "./directory-reference";
import type { IdentityRolePreviewOutput } from "@/api/generated/capability-identity";
import {
  Fragment,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import {
  Link,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from "react-router";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  Building,
  Building2,
  Eye,
  KeyRound,
  LayoutGrid,
  List,
  Network,
  Pencil,
  Plus,
  ChevronDown,
  ChevronRight,
  CheckCircle2,
  FileText,
  Play,
  RefreshCw,
  Save,
  ShieldCheck,
  Trash2,
  Users,
  XCircle,
  Sparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import {
  Item,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemTitle,
} from "@/components/ui/item";
import { Controller, useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { EntityAvatar } from "@/components/shared/controls";
import {
  DataTable,
  EditorDialog,
  ErrorBanner,
  errorText,
  ListSearch,
  RowActions,
  ShortDate,
  StatusBadge,
  EmptyState,
  SuccessNotice,
  ScopeLabel,
  type AdminColumn,
} from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import { useConfiguration } from "@/features/governance/runtime";
import { PermissionMatrix } from "@/features/identity/permission-matrix";
import { Checkbox } from "@/components/ui/checkbox";
import type {
  PermissionDefinition,
  PermissionGrant,
} from "@/api/generated/models";
import {
  previewIdentityRole,
  runtimeExecute,
  runtimeRead,
} from "@/lib/capabilities";
import { ApiError } from "@/api/client/request";
import { validationText } from "@/lib/error-text";
import { RegisteredControl } from "../components";
import { MarkdownDisplay } from "../markdown";
import { evaluate, mapInput, referencesPath, type Json } from "../expression";
import { formSchema } from "../form-schema";
import { FormField } from "@/components/shared/form-field";
import type {
  RuntimeFormV2,
  RuntimeFieldV2,
  RuntimeMapping,
} from "@/api/generated/runtime";
import { pathValue } from "../expression";
import { ProtocolRuntimeContext, useProtocolRuntime } from "./runtime-context";
import { invalidateRuntimeData } from "./runtime-invalidation";
import { useWorkspaceActive, useWorkspaceDraft } from "../workspace";
import { coerceProviderInput } from "./data-resolver";
import { ProtocolErrorDialog } from "./error-dialog";
import {
  ActionControl,
  useContentFields,
  type ContentField,
  type ContentAction,
} from "./content-components";
import {
  AIResult,
  aiSnapshot,
  localNowRFC3339,
  requestAI,
  useAIAnalysis,
} from "./ai-components";
import { observeAIResult, useAIFormAdoption } from "./ai-feedback";
import { AgentVersionPicker } from "./ai-agent-version-picker";
import { AIFormAssistant } from "./ai-form-assistant";
import { useRuntimeTableColumns } from "./table-columns";
import { runtimeAIAnalysisSpecSchema } from "@/api/generated/runtime";
import type { ComponentRendererProps } from "./component-registry";
import type { ProtocolRecord } from "./types";
import { ListFilters, FilterableHeading } from "./list-filters";
import { withoutLegacyPanelClass } from "./legacy-panel-class";

type Translator = (key: string, values?: Record<string, unknown>) => string;

function useProtocolTranslation(): Translator {
  const { i18n } = useTranslation();
  return (key, values) =>
    i18n.t(key, { defaultValue: key, ...values }) as string;
}

function text(value: unknown): string {
  return value === undefined || value === null ? "" : String(value);
}

function records(value: unknown): ProtocolRecord[] {
  return Array.isArray(value)
    ? value.filter(
        (item): item is ProtocolRecord => !!item && typeof item === "object",
      )
    : [];
}

function dataset(data: unknown, path: string): ProtocolRecord[] {
  return records(path ? pathValue(data, path) : data);
}

function label(
  t: Translator,
  item: ProtocolRecord,
  configuration: { field?: string; fallbackField?: string },
  references: Record<string, ProtocolRecord[]>,
  referenceName?: string,
): string {
  const direct = configuration.field ? item[configuration.field] : undefined;
  if (direct !== undefined && direct !== null && direct !== "")
    return text(direct);
  const id = configuration.fallbackField
    ? item[configuration.fallbackField]
    : undefined;
  const found = referenceName
    ? references[referenceName]?.find((row) => String(row.id) === String(id))
    : undefined;
  return found ? text(found.name ?? found.code) : t("admin:fields.unassigned");
}

const icons = {
  building: Building,
  building2: Building2,
  eye: Eye,
  key: KeyRound,
  grid: LayoutGrid,
  list: List,
  network: Network,
  pencil: Pencil,
  shield: ShieldCheck,
  trash: Trash2,
  plus: Plus,
  users: Users,
  file: FileText,
  check: CheckCircle2,
  reject: XCircle,
  play: Play,
  refresh: RefreshCw,
} as const;

function Icon({ name, size = 14 }: { name?: string; size?: number }) {
  const Component =
    name && name in icons ? icons[name as keyof typeof icons] : undefined;
  return Component ? <Component size={size} /> : null;
}

type FormDialogPresentation = {
  titleKey: string;
  descriptionKey: string;
  wide?: boolean;
  submitKey?: string;
  savedKey?: string;
  errorKeys?: Record<string, string>;
  reloadOnConflict?: boolean;
  aiDraftField?: string;
};

function RuntimeFormDialog({
  definition,
  mode,
  record,
  optionsData,
  titleKey,
  descriptionKey,
  wide,
  onClose,
  onSaved,
  onReload,
  aiContext,
  presentation,
}: {
  definition: RuntimeFormV2;
  mode: string;
  record?: ProtocolRecord;
  optionsData?: unknown;
  titleKey: string;
  descriptionKey: string;
  wide?: boolean;
  onClose: () => void;
  onSaved?: () => void;
  onReload?: () => void;
  aiContext?: FormAIContext;
  presentation?: FormDialogPresentation;
}) {
  const t = useProtocolTranslation();
  const reload = useRef(false);
  function close() {
    onClose();
    if (reload.current) onReload?.();
  }
  return (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t(titleKey)}
      description={t(descriptionKey, {
        name: record?.fullName ?? record?.name,
      })}
      wide={wide}
    >
      <ProtocolRecordForm
        key={JSON.stringify([definition.id, mode, record?.id])}
        aiContext={aiContext}
        presentation={presentation}
        definition={definition}
        mode={mode}
        record={record}
        optionsData={optionsData}
        onClose={close}
        onSaved={onSaved}
        onReload={() => {
          reload.current = true;
        }}
      />
    </EditorDialog>
  );
}

function useWorkbenchCommand() {
  const runtime = useContext(ProtocolRuntimeContext);
  const client = useQueryClient();
  return async (
    name: string,
    version: string,
    input: ProtocolRecord,
    key: string,
  ) => {
    if (!runtime || runtime.readOnly) return;
    const result = await runtimeExecute(
      name,
      version,
      input,
      key,
      runtime.correlationId,
      runtime.invocation,
    );
    if (result.status === "succeeded")
      await invalidateRuntimeData(client, runtime, name);
    return result;
  };
}

function useRecordDeletion(
  props: ComponentRendererProps["props"],
  emit: ComponentRendererProps["emit"],
  blocked: boolean,
) {
  const t = useProtocolTranslation();
  const execute = useWorkbenchCommand();
  const key = useOperationKey();
  const [pending, setPending] = useState(false);
  const [deleting, setDeleting] = useState<ProtocolRecord | null>(null);
  const [notice, setNotice] = useState("");
  const [actionError, setActionError] = useState<unknown>(null);

  // A confirmation must not survive a stale definition or a changed binding.
  if (blocked && deleting) setDeleting(null);
  async function remove() {
    const configuration = props.delete as
      | {
          capability?: string;
          version?: string;
          idField?: string;
          event?: string;
        }
      | undefined;

    if (blocked || pending || !deleting || !configuration) return;
    setPending(true);
    try {
      if (configuration.event) {
        if (await emit(configuration.event, deleting)) setDeleting(null);
        return;
      }
      const { capability } = configuration;
      if (!capability) return;
      const version = configuration.version || "1.0.0";
      const field = configuration.idField || "id";
      const input = { [field]: deleting[field] };
      const result = await execute(
        capability,
        version,
        input,
        key.get([capability, version, input]),
      );
      if (!result) return;
      if (
        result.status !== "succeeded" &&
        result.status !== "awaiting_approval"
      )
        throw ApiError.fromResult(result);
      key.clear();
      setDeleting(null);
      setNotice(
        t(
          result.status === "succeeded"
            ? "admin:feedback.deleted"
            : "runtime:approvalPrefix",
        ),
      );
    } catch (cause) {
      setActionError(cause);
      setDeleting(null);
    } finally {
      setPending(false);
    }
  }
  return {
    open(row: ProtocolRecord) {
      if (!blocked && !pending && props.delete) setDeleting(row);
    },
    feedback: (
      <>
        {!blocked && deleting && (
          <EditorDialog
            open
            onOpenChange={(open) => {
              if (!open && !pending) setDeleting(null);
            }}
            title={t("admin:feedback.deleteTitle")}
            description={t(
              text(props.deleteDescriptionKey) ||
                "admin:feedback.deleteDescription",
              {
                name: text(
                  deleting[props.deleteLabelField as string] ?? deleting.name,
                ),
                title: text(
                  deleting[props.deleteLabelField as string] ?? deleting.name,
                ),
              },
            )}
          >
            <div className="editor-footer">
              <Button
                type="button"
                variant="outline"
                disabled={pending}
                onClick={() => setDeleting(null)}
              >
                {t("admin:actions.cancel")}
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={pending}
                onClick={() => void remove()}
              >
                {t("admin:actions.delete")}
              </Button>
            </div>
          </EditorDialog>
        )}
        {notice && (
          <SuccessNotice message={notice} onClose={() => setNotice("")} />
        )}
        {actionError !== null && (
          <ProtocolErrorDialog
            error={actionError}
            onClose={() => setActionError(null)}
          />
        )}
      </>
    ),
  };
}

export function TablePanelComponent({
  listFilter,
  props,
  data,
  dataMap,
  readOnly,
  emit,
  componentId,
  panelId,
  events,
  dataRefreshing,
  dataUnavailable,
  filtersReadOnly = readOnly,
  children,
  footer,
  nativeListInput,
  renderRowActions,
  onOpenRow,
}: ComponentRendererProps & {
  panelId?: string;
  footer?: ReactNode;
  nativeListInput?: Record<string, unknown>;
  renderRowActions?: (row: ProtocolRecord) => ReactNode;
  onOpenRow?: (row: ProtocolRecord) => void;
}) {
  const t = useProtocolTranslation();
  const { i18n } = useTranslation();
  const { field } = useContentFields(dataMap);
  const eventActions = (props.eventActions ?? []) as ContentAction[];
  const session = useSession();
  const active = useWorkspaceActive();
  const location = useLocation();
  const [params, setParams] = useSearchParams();
  const route = useParams();
  const deletion = useRecordDeletion(
    props,
    emit,
    readOnly || !!dataRefreshing || !!dataUnavailable,
  );
  const [loadedRecords, setLoadedRecords] = useState<
    Record<string, ProtocolRecord>
  >({});
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set());
  const [actionError, setActionError] = useState<unknown>(null);
  const analysis = useAIAnalysis(emit, componentId);
  const [selection, setSelection] = useState<{
    scope: string;
    ids: Set<number>;
  }>();
  const [batchRunning, setBatchRunning] = useState(false);
  const [batchSummary, setBatchSummary] = useState<{
    column: string;
    done: number;
    failed: number;
    skipped: number;
  }>();
  const rows = useMemo(
    () => dataset(data, text(props.rowsPath)),
    [data, props.rowsPath],
  );
  const references = useMemo(() => {
    const result: Record<string, ProtocolRecord[]> = {};
    const configured = (props.references ?? {}) as Record<string, string>;
    for (const [name, path] of Object.entries(configured)) {
      const local = dataset(data, path);
      const ids = new Set(local.map((row) => String(row.id)));
      result[name] = [
        ...local,
        ...dataset(dataMap, path).filter((row) => !ids.has(String(row.id))),
      ];
    }
    return result;
  }, [data, dataMap, props.references]);
  const searchParam = text(props.searchParam) || "q";
  const search = params.get(searchParam) ?? "";
  const tabConfig = props.tabs as
    | {
        param?: string;
        field?: string;
        options?: { value: string; labelKey?: string }[];
      }
    | undefined;
  const tabParam = tabConfig?.param ?? "";
  const defaultTabValue = tabConfig?.options?.some(
    (option) => option.value === "all",
  )
    ? "all"
    : "";
  const tabValue = params.get(tabParam) || defaultTabValue;
  const selectConfig = props.select as
    | {
        param?: string;
        field?: string;
        options?: { value: string; labelKey?: string }[];
      }
    | undefined;
  const selectParam = selectConfig?.param ?? "";
  const filterOptions = selectConfig?.options;
  const defaultFilter = filterOptions?.find((option) => option.value === "all");
  const selectValue = params.get(selectParam) || defaultFilter?.value || "";
  const serverPage = props.serverPage === true;
  const serverSearch = serverPage && props.serverSearch === true;
  const pageParam = text(props.pageParam) || "page";
  const pageSizeParam = text(props.pageSizeParam) || "pageSize";
  const defaultPageSize = Number(props.defaultPageSize ?? 20) || 20;
  const page = Math.max(1, Number(params.get(pageParam) ?? 1) || 1);
  const pageSize = Math.min(
    100,
    Math.max(
      1,
      Number(params.get(pageSizeParam) ?? defaultPageSize) || defaultPageSize,
    ),
  );
  const total = Number(
    pathValue(data, text(props.totalPath) || "total") ?? rows.length,
  );

  function changeParam(key: string, value: string) {
    setParams((old) => {
      const next = new URLSearchParams(old);
      if (value && value !== "all") next.set(key, value);
      else next.delete(key);
      if (serverPage && key !== pageParam) next.delete(pageParam);
      return next;
    });
  }

  function pageHref(nextPage: number) {
    const next = new URLSearchParams(params);
    if (nextPage > 1) next.set(pageParam, String(nextPage));
    else next.delete(pageParam);
    if (pageSize !== defaultPageSize) next.set(pageSizeParam, String(pageSize));
    else next.delete(pageSizeParam);
    return { search: next.toString() };
  }

  const parentField = text(props.parentField) || "parentId";
  const keyField = text(props.keyField) || "id";
  const tableRows = useMemo(() => {
    const searchFields = (props.searchFields as string[]) ?? [];
    const keyword = search.toLowerCase();
    const matches = (row: ProtocolRecord) => {
      const tabOk =
        !tabConfig?.field ||
        !tabValue ||
        tabValue === "all" ||
        text(row[tabConfig.field]) === tabValue;
      const selectOk =
        !selectConfig?.field ||
        !selectValue ||
        selectValue === "all" ||
        text(row[selectConfig.field]) === selectValue;
      const searchOk = serverSearch
        ? true
        : !searchFields.length ||
          searchFields.some((field) =>
            text(row[field]).toLowerCase().includes(keyword),
          );
      return tabOk && selectOk && searchOk;
    };
    const hierarchical: ProtocolRecord[] = [];
    if (props.hierarchical === true) {
      const children = new Map<number, ProtocolRecord[]>();
      const ids = new Set(rows.map((row) => String(row.id)));
      const shown = new Set<string>();
      for (const row of rows) {
        const parent = Number(row[parentField]);
        if (Number.isNaN(parent)) continue;
        const siblings = children.get(parent);
        if (siblings) siblings.push(row);
        else children.set(parent, [row]);
      }
      const add = (row: ProtocolRecord, depth: number) => {
        if (!matches(row)) return;
        shown.add(String(row.id));
        hierarchical.push({ ...row, depth });
      };
      const append = (parent: number, depth: number) => {
        for (const row of children.get(parent) ?? []) {
          add(row, depth);
          if (!collapsed.has(Number(row.id)) || search)
            append(Number(row.id), depth + 1);
        }
      };
      append(0, 0);
      for (const row of rows) {
        if (!shown.has(String(row.id)) && !ids.has(String(row[parentField]))) {
          add(row, 0);
          append(Number(row.id), 1);
        }
      }
    }
    const filtered =
      props.hierarchical === true ? hierarchical : rows.filter(matches);
    return filtered.map((row, index) => {
      const value = Number(row[keyField] ?? row.id ?? index);
      return { ...row, id: Number.isFinite(value) ? value : index };
    });
  }, [
    rows,
    keyField,
    props.searchFields,
    props.hierarchical,
    serverSearch,
    tabConfig?.field,
    tabValue,
    selectConfig?.field,
    selectValue,
    parentField,
    collapsed,
    search,
  ]);
  const dynamicColumns = useRuntimeTableColumns({
    nativeListInput,
    componentId,
    panelId,
    policy: props.columnManagement,
    rowsPath: text(props.rowsPath),
    readOnly: Boolean(readOnly),
    route,
  });
  const baseColumns = ((props.columns as WorkbenchColumn[]) ?? []).filter(
    (column) =>
      runtimeAllows(session.permissions, column.permission) &&
      (column.display !== "ai" ||
        readOnly ||
        Boolean(events?.includes(column.analysis?.action ?? ""))),
  );
  const columns = baseColumns.filter(
    (column) => !dynamicColumns.hidden.has(column.name),
  );
  const hasAIColumns =
    dynamicColumns.hasAI || columns.some((column) => column.display === "ai");
  const selectionScope = JSON.stringify([
    page,
    pageSize,
    search,
    tabValue,
    selectValue,
    params.get("sort"),
    listFilter?.filters,
  ]);
  if (selection && (selection.scope !== selectionScope || dataUnavailable))
    setSelection(undefined);
  if (dataUnavailable && Object.keys(loadedRecords).length)
    setLoadedRecords({});
  const selectedIds =
    selection?.scope === selectionScope ? selection.ids : new Set<number>();
  async function analyzeRows(
    column: WorkbenchColumn,
    candidates: ProtocolRecord[],
  ) {
    const parsed = runtimeAIAnalysisSpecSchema.safeParse(column.analysis);
    if (!parsed.success || batchRunning || dataRefreshing) return;
    const spec = parsed.data;
    setBatchRunning(true);
    setBatchSummary(undefined);
    const result = { column: column.name, done: 0, failed: 0, skipped: 0 };
    try {
      const rows = candidates.map((row) => {
        const recordId = Number(row.id);
        const snapshot = aiSnapshot(row, spec);
        const previous = analysis.value(column.name, recordId, snapshot);
        observeAIResult(
          previous?.invocationId,
          "regenerated",
          previous?.recordId,
        );
        return { recordId, snapshot };
      });
      const outcomes = await analysis.runRows(column.name, spec, rows);
      if (!outcomes) result.skipped = rows.length;
      else
        for (const outcome of outcomes) {
          if (outcome === "succeeded") result.done++;
          else result.failed++;
        }
      setBatchSummary(result);
    } finally {
      setBatchRunning(false);
    }
  }
  function toggleCollapse(id: number) {
    setCollapsed((old) => {
      const next = new Set(old);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }
  const openEvent = text(props.openEvent);
  const tableColumns: AdminColumn<ProtocolRecord>[] = columns.map((column) => ({
    id: column.name,
    header: column.labelKey ? t(column.labelKey) : column.name,
    renderHeader:
      column.display === "ai"
        ? (visible) => {
            const selectedRows = visible.filter((row) =>
              selectedIds.has(Number(row.id)),
            );
            const allowed =
              selectedRows.length > 0 && selectedRows.length <= 20;
            const label = allowed
              ? t("runtime:ai.analyzeSelected", { count: selectedRows.length })
              : t("runtime:columns.selectRows");
            return (
              <span className="inline-flex items-center gap-2" title={label}>
                {column.labelKey ? t(column.labelKey) : column.name}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="ai-action"
                  disabled={
                    readOnly || dataRefreshing || batchRunning || !allowed
                  }
                  aria-label={label}
                  title={label}
                  onClick={() => void analyzeRows(column, selectedRows)}
                >
                  {batchRunning ? (
                    <Spinner
                      aria-hidden="true"

                      className="size-[14px] motion-safe:animate-spin"
                    />
                  ) : (
                    <Sparkles aria-hidden="true" size={14} />
                  )}
                </Button>
                {batchSummary?.column === column.name && (
                  <small role="status" className="text-muted-foreground">
                    {t("runtime:columns.generationSummary", batchSummary)}
                  </small>
                )}
              </span>
            );
          }
        : listFilter && !filtersReadOnly
          ? () => (
              <FilterableHeading state={listFilter} name={column.name}>
                {column.labelKey ? t(column.labelKey) : column.name}
              </FilterableHeading>
            )
          : undefined,
    className: column.className,
    style: column.width ? { width: column.width } : undefined,
    cell:
      column.display === "ai"
        ? (row) => {
            const spec = column.analysis;
            if (!spec) return <AIResult compact />;
            const snapshot = aiSnapshot(row, spec);
            return (
              <AIResult
                compact
                feedback={!readOnly}
                value={analysis.value(column.name, Number(row.id), snapshot)}
                retry={
                  readOnly || dataRefreshing || batchRunning
                    ? undefined
                    : () =>
                        void analysis.run(
                          column.name,
                          spec,
                          Number(row.id),
                          snapshot,
                        )
                }
              />
            );
          }
        : column.fields
          ? (row) =>
              column.fields?.map((config, index) => (
                <Fragment key={index}>{field(config, row)}</Fragment>
              ))
          : (onOpenRow || openEvent) && column.display === "entity-link"
            ? (row) => (
                <Button
                  variant="ghost"
                  type="button"
                  className="entity-link"
                  disabled={readOnly}
                  onClick={() =>
                    onOpenRow ? onOpenRow(row) : void emit(openEvent, row)
                  }
                >
                  <strong>
                    {text(
                      row[
                        column.languageFields?.[i18n.resolvedLanguage ?? ""] ??
                          column.name
                      ] || row[column.name],
                    ) || (column.emptyKey ? t(column.emptyKey) : "")}
                  </strong>
                  {column.subtitleField && (
                    <small>{text(row[column.subtitleField])}</small>
                  )}
                </Button>
              )
            : column.display === "account"
              ? (row) => {
                  const subtitleField =
                    column.subtitleField ?? column.fallbackField ?? "";
                  const name = text(row[column.titleField ?? "name"]);
                  return (
                    <Button
                      variant="ghost"
                      type="button"
                      className="account-cell"
                      disabled={readOnly}
                      onClick={() =>
                        setParams((old) => {
                          const next = new URLSearchParams(old);
                          next.set("dialog", "view");
                          next.set("id", String(row[keyField]));
                          return next;
                        })
                      }
                    >
                      <EntityAvatar name={name} seed={Number(row.id ?? 0)} />
                      <span>
                        <strong>
                          {name}
                          {column.flagField &&
                          row[column.flagField] === true ? (
                            <ShieldCheck size={13} />
                          ) : null}
                        </strong>
                        <small>{text(row[subtitleField])}</small>
                      </span>
                    </Button>
                  );
                }
              : column.display === "tree"
                ? (row) => {
                    const hasChildren = rows.some(
                      (item) => String(item[parentField]) === String(row.id),
                    );
                    return (
                      <div
                        className="department-name"
                        style={{ paddingLeft: Number(row.depth ?? 0) * 19 }}
                      >
                        {hasChildren ? (
                          <Button
                            variant="ghost"
                            aria-label={
                              collapsed.has(Number(row.id))
                                ? t("admin:actions.expand")
                                : t("admin:actions.collapseDepartment")
                            }
                            onClick={() => toggleCollapse(Number(row.id))}
                          >
                            {collapsed.has(Number(row.id)) ? (
                              <ChevronRight size={13} />
                            ) : (
                              <ChevronDown size={13} />
                            )}
                          </Button>
                        ) : (
                          <span className="tree-spacer" />
                        )}
                        <span className="entity-symbol">
                          <Icon name={column.icon || "network"} size={15} />
                        </span>
                        <span>
                          <strong>{text(row[column.name])}</strong>
                          {column.subtitleField ? (
                            <small>{text(row[column.subtitleField])}</small>
                          ) : null}
                        </span>
                      </div>
                    );
                  }
                : (row) => renderWorkbenchCell(column, row, references, t),
  }));
  const actionConfig = (props.rowActions as WorkbenchAction[]) ?? [];
  const optionsData = useMemo(
    () =>
      data && typeof data === "object" && !Array.isArray(data)
        ? { ...(data as ProtocolRecord), ...dataMap }
        : { ...dataMap },
    [data, dataMap],
  );
  const dialog = params.get("dialog");
  const dialogId = Number(params.get("id")) || 0;
  const selected =
    loadedRecords[String(dialogId)] ??
    rows.find((row) => Number(row[keyField]) === dialogId);
  const membershipOwner = rows.find(
    (row) => Number(row[keyField]) === dialogId,
  );
  const membershipAction =
    dialog === "membership" && membershipOwner
      ? actionConfig.find(
          (action) =>
            action.mode === "membership" &&
            workbenchActionVisible(action, membershipOwner, session),
        )
      : undefined;
  const forms = (props.forms ?? {}) as Record<string, RuntimeFormV2>;
  const dialogMode =
    dialog && ["create", "edit", "access", "view"].includes(dialog)
      ? dialog
      : undefined;
  const accessAllowed =
    dialogMode !== "access" ||
    (selected &&
      actionConfig.some(
        (action) =>
          action.mode === "access" &&
          workbenchActionVisible(action, selected, session),
      ));
  const activeDefinition =
    dialogMode && dialogMode !== "create" ? forms[dialogMode] : forms.create;
  const formMeta = (props.dialogTitles ?? {}) as Record<
    string,
    FormDialogPresentation
  >;
  const can = (value?: string) => runtimeAllows(session.permissions, value);

  function closeDialog() {
    setParams((old) => {
      const next = new URLSearchParams(old);
      next.delete("dialog");
      next.delete("id");
      return next;
    });
  }

  const heading = props.panelHeading as
    { titleKey?: string; icon?: string } | undefined;
  const showSearch = props.search !== false;
  const columnEditor = dynamicColumns.editor(baseColumns);
  const showTotal = Boolean(props.totalKey) && !heading;
  const summaryCount = serverPage ? total : tableRows.length;
  const summary =
    dataUnavailable || !props.totalKey
      ? null
      : dataRefreshing
        ? t("admin:feedback.loading")
        : t(text(props.totalKey), { count: summaryCount });
  const filterLabel = baseColumns.find(
    (column) => (column.field ?? column.name) === selectConfig?.field,
  )?.labelKey;
  const filterName = t(filterLabel ?? "admin:actions.filter");
  const showCreate =
    Boolean(props.createKey) &&
    can(props.createPermission as string) &&
    !readOnly;
  const showToolbarActions = Boolean(
    columnEditor || showTotal || filterOptions || showCreate,
  );

  const listContent = (
    <>
      {(children || showSearch || showToolbarActions || listFilter) && (
        <div
          className={listFilter ? "table-toolbar flex-wrap" : "table-toolbar"}
        >
          {children}
          {listFilter && (
            <ListFilters state={listFilter} readOnly={filtersReadOnly} />
          )}
          {showSearch && (
            <ListSearch
              value={search}
              serverSearch={serverSearch && active}
              navigationKey={location.key}
              onChange={(value) => changeParam(searchParam, value)}
            />
          )}
          {showToolbarActions && (
            <div className="toolbar-right ml-auto">
              {showTotal && <span className="muted-text">{summary}</span>}
              {filterOptions && filterOptions.length > 0 && (
                <ChoiceSelect
                  className="toolbar-select"
                  aria-label={filterName}
                  placeholder={filterName}
                  value={selectValue}
                  onChange={(nextValue) => changeParam(selectParam, nextValue)}
                  options={filterOptions.map((option) => ({
                    value: String(option.value),
                    label: option.labelKey ? t(option.labelKey) : option.value,
                  }))}
                />
              )}
              {showCreate && (
                <Button
                  onClick={() =>
                    setParams((old) => {
                      const next = new URLSearchParams(old);
                      next.set("dialog", "create");
                      return next;
                    })
                  }
                >
                  <Icon name={text(props.createIcon) || "plus"} size={15} />
                  {t(props.createKey as string)}
                </Button>
              )}
              {columnEditor}
            </div>
          )}
        </div>
      )}
      <DataTable
        rows={tableRows}
        loading={Boolean(dataRefreshing)}
        unavailable={dataUnavailable}
        selectable={props.selectable === true || (hasAIColumns && !readOnly)}
        selection={hasAIColumns ? selectedIds : undefined}
        onSelectionChange={
          hasAIColumns
            ? (ids) => setSelection({ scope: selectionScope, ids })
            : undefined
        }
        columns={[
          ...tableColumns,
          ...dynamicColumns.grid(selectedIds, dataRefreshing),
          ...(!readOnly && eventActions.length
            ? [
                {
                  id: "event-actions",
                  header: t("admin:fields.actions"),
                  cell: (row: ProtocolRecord) =>
                    eventActions.map((action) => (
                      <ActionControl
                        key={action.id}
                        action={action}
                        record={row}
                        dataMap={dataMap}
                        readOnly={readOnly}
                        emit={emit}
                      />
                    )),
                },
              ]
            : []),
          ...(renderRowActions && !readOnly
            ? [
                {
                  id: "custom-actions",
                  header: t("admin:fields.actions"),
                  cell: renderRowActions,
                },
              ]
            : []),
          ...(actionConfig.length && !readOnly
            ? [
                {
                  id: "actions",
                  header: t("admin:fields.actions"),
                  className: "actions-column",
                  cell: (row: ProtocolRecord) => (
                    <RowActions
                      actions={actionConfig
                        .filter((action) =>
                          workbenchActionVisible(action, row, session),
                        )
                        .map((action) => ({
                          label: t(action.labelKey),
                          icon: <Icon name={action.icon} />,
                          danger: action.mode === "delete",
                          onClick: () => {
                            if (action.mode === "delete") {
                              deletion.open(row);
                              return;
                            }
                            if (
                              action.mode === "edit" &&
                              text(props.detailCapability)
                            ) {
                              const detailInput = mapInput(
                                (props.detailInput ?? []) as RuntimeMapping[],
                                {
                                  record: row as Record<string, Json>,
                                  route: route as Record<string, Json>,
                                  query: {},
                                  context: {},
                                },
                              );
                              void runtimeRead(
                                text(props.detailCapability),
                                detailInput,
                                undefined,
                                text(props.detailVersion) || "1.0.0",
                              )
                                .then((detail) => {
                                  if (
                                    detail &&
                                    typeof detail === "object" &&
                                    !Array.isArray(detail)
                                  ) {
                                    const record = detail as ProtocolRecord;
                                    setLoadedRecords((old) => ({
                                      ...old,
                                      [String(row[keyField])]: record,
                                    }));
                                    setParams((old) => {
                                      const next = new URLSearchParams(old);
                                      next.set("dialog", action.mode);
                                      next.set("id", String(row[keyField]));
                                      return next;
                                    });
                                  }
                                })
                                .catch((cause) => setActionError(cause));
                              return;
                            }
                            if (action.mode === "event" && action.event) {
                              emit(action.event, row);
                              return;
                            }
                            setParams((old) => {
                              const next = new URLSearchParams(old);
                              next.set("dialog", action.mode);
                              next.set("id", String(row[keyField]));
                              return next;
                            });
                          },
                        }))}
                    />
                  ),
                },
              ]
            : []),
        ]}
        serverPage={serverPage || props.cursorPagination === true}
      />
      {serverPage && !dataUnavailable && (
        <PageControls
          className="table-pagination"
          compact
          summary={
            dataRefreshing
              ? undefined
              : t("admin:feedback.rows", {
                  from: total ? (page - 1) * pageSize + 1 : 0,
                  to: Math.min(page * pageSize, total),
                  total,
                })
          }
          current={
            dataRefreshing
              ? t("admin:feedback.loading")
              : t("admin:feedback.page", {
                  page,
                  total: Math.max(1, Math.ceil(total / pageSize)),
                })
          }
          previous={{
            label: t("admin:actions.previous"),
            disabled: dataRefreshing || page <= 1,
            to: pageHref(page - 1),
          }}
          next={{
            label: t("admin:actions.next"),
            disabled: dataRefreshing || page >= Math.ceil(total / pageSize),
            to: pageHref(page + 1),
          }}
        />
      )}
      {footer}
    </>
  );

  return (
    <Card
      render={<section />}
      variant="flush"
      className={withoutLegacyPanelClass(text(props.className))}
    >
      {heading && (
        <div className="panel-heading">
          <div>
            <h2>
              {text(props.panelHeadingTitle) || t(heading.titleKey ?? "")}
            </h2>
            <p>{summary}</p>
          </div>
          <Icon name={heading.icon} size={18} />
        </div>
      )}
      {tabConfig?.options?.length ? (
        <Tabs
          value={tabValue}
          onValueChange={(value) => changeParam(tabParam, value)}
          className="min-w-0 gap-0"
        >
          <TabsList
            variant="line"
            className="panel-tabs"
            aria-label={t("admin:fields.status")}
          >
            {tabConfig.options.map((option) => (
              <TabsTrigger key={option.value} value={option.value}>
                {option.labelKey ? t(option.labelKey) : option.value}
                {!serverPage && !dataRefreshing && !dataUnavailable && (
                  <span className="panel-tab-count">
                    {
                      rows.filter(
                        (row) =>
                          option.value === "all" ||
                          (tabConfig.field &&
                            text(row[tabConfig.field]) === option.value),
                      ).length
                    }
                  </span>
                )}
              </TabsTrigger>
            ))}
          </TabsList>
          <TabsContent value={tabValue} className="min-w-0">
            {listContent}
          </TabsContent>
        </Tabs>
      ) : (
        listContent
      )}
      {!readOnly &&
        accessAllowed &&
        (!dataRefreshing || dialogMode === "create") &&
        dialogMode &&
        activeDefinition &&
        formMeta[dialogMode] && (
          <RuntimeFormDialog
            aiContext={{ componentId, events, emit }}
            definition={
              dialogMode === "access" && forms.access
                ? forms.access
                : activeDefinition
            }
            mode={dialogMode}
            record={dialogMode === "create" ? undefined : selected}
            optionsData={optionsData}
            titleKey={formMeta[dialogMode].titleKey}
            descriptionKey={formMeta[dialogMode].descriptionKey}
            wide={formMeta[dialogMode].wide}
            presentation={formMeta[dialogMode]}
            onClose={closeDialog}
          />
        )}
      {!readOnly &&
        membershipAction?.owner &&
        membershipAction.reference &&
        membershipOwner && (
          <DepartmentMembershipDialog
            key={`${membershipAction.owner}-${dialogId}`}
            owner={membershipAction.owner}
            record={membershipOwner}
            options={references[membershipAction.reference] ?? []}
            supervisors={dataset(
              optionsData,
              membershipAction.owner === "account"
                ? "supervisors"
                : "_departments.supervisors",
            )}
            canSetSupervisor={
              Boolean(events?.includes("setSupervisor")) &&
              can("identity.departmentMembership.setSupervisor") &&
              can("identity.account.options")
            }
            canAdd={
              Boolean(events?.includes("addMembership")) &&
              can("identity.departmentMembership.add")
            }
            canRemove={
              Boolean(events?.includes("removeMembership")) &&
              can("identity.departmentMembership.remove")
            }
            emit={emit}
            onClose={closeDialog}
          />
        )}
      {deletion.feedback}
      {actionError !== null && (
        <ProtocolErrorDialog
          error={actionError}
          onClose={() => setActionError(null)}
        />
      )}
    </Card>
  );
}

export function SearchPickerPanelComponent({
  props,
  dataRefreshing,
  dataMap,
  readOnly,
  emit,
  componentId,
  panelId,
}: ComponentRendererProps & { panelId?: string }) {
  const t = useProtocolTranslation();
  const session = useSession();
  const runtime = useProtocolRuntime();
  const route = useParams();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [results, setResults] = useState<ProtocolRecord[]>([]);
  const [searched, setSearched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const providerId = text(props.provider);
  const provider = runtime.application.providers.find(
    (item) => item.id === providerId,
  );
  const existingPath = text(props.existingPath);
  const existingKey = text(props.existingKeyField) || "id";
  const existingIds = new Set(
    dataset(dataMap, existingPath).map((row) => String(row[existingKey])),
  );
  const resultKey = text(props.resultKeyField) || "id";
  const resultTitle = text(props.resultTitleField) || "name";
  const resultSubtitle = text(props.resultSubtitleField) || "email";
  const addEvent = text(props.addEvent);

  async function search() {
    const value = keyword.trim();
    if (!provider || value === "") return;
    setBusy(true);
    setError(undefined);
    try {
      const input = coerceProviderInput(
        mapInput((props.searchInput ?? []) as RuntimeMapping[], {
          route: route as Record<string, Json>,
          event: { keyword: value } as unknown as Record<string, Json>,
          query: {},
          context: {},
        }),
        provider.inputSchema,
      );
      const raw = await runtimeRead(
        provider.capability.name,
        input,
        undefined,
        provider.capability.version,
      );
      const path = provider.resultPath || "items";
      setResults(records(provider.resultPath ? pathValue(raw, path) : raw));
      setSearched(true);
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  }

  const tableProps = (props.table ?? {}) as Record<string, unknown>;
  return (
    <>
      <div className="table-toolbar">
        <p className="muted-text">{t(text(props.descriptionKey))}</p>
        <div className="toolbar-right">
          {text(props.addLabelKey) &&
            !readOnly &&
            runtimeAllows(session.permissions, text(props.addPermission)) && (
              <Button
                type="button"
                disabled={dataRefreshing}
                onClick={() => setOpen(true)}
              >
                <Icon name={text(props.addIcon) || "plus"} size={15} />
                {t(text(props.addLabelKey))}
              </Button>
            )}
        </div>
      </div>
      <TablePanelComponent
        props={tableProps}
        dataRefreshing={dataRefreshing}
        componentId={componentId}
        panelId={panelId}
        data={dataMap}
        dataMap={dataMap}
        readOnly={readOnly}
        emit={emit}
      />
      {open && !readOnly && !dataRefreshing && (
        <EditorDialog
          open
          onOpenChange={(next) => {
            if (!next) {
              setOpen(false);
              setResults([]);
              setSearched(false);
              setKeyword("");
              setError(undefined);
            }
          }}
          title={t(text(props.addLabelKey))}
          description={t(text(props.descriptionKey))}
        >
          <div className="entity-form">
            {error !== undefined && <ErrorBanner error={error} />}
            <form
              className="editor-grid"
              onSubmit={(event) => {
                event.preventDefault();
                void search();
              }}
            >
              <FormField label={t(text(props.searchLabelKey))}>
                <div className="member-search">
                  <Input
                    aria-label={t(text(props.searchLabelKey))}
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                  />
                  <Button
                    type="submit"
                    variant="outline"
                    disabled={busy || keyword.trim() === ""}
                  >
                    {busy
                      ? t("admin:actions.saving")
                      : t(text(props.searchButtonKey))}
                  </Button>
                </div>
              </FormField>
            </form>
            <div>
              {results.map((row) => {
                const id = String(row[resultKey]);
                const already = existingIds.has(id);
                return (
                  <div className="member-result" key={id}>
                    <span>
                      <strong>{text(row[resultTitle])}</strong>
                      <small>{text(row[resultSubtitle])}</small>
                    </span>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={already || readOnly || !addEvent}
                      onClick={() => {
                        emit(addEvent, row);
                        setOpen(false);
                        setResults([]);
                        setSearched(false);
                        setKeyword("");
                      }}
                    >
                      {t(
                        already
                          ? text(props.alreadyLabelKey)
                          : text(props.addLabelKey),
                      )}
                    </Button>
                  </div>
                );
              })}
              {searched && results.length === 0 && (
                <p className="muted-text">{t(text(props.emptyKey))}</p>
              )}
            </div>
            <div className="editor-footer">
              <Button
                type="button"
                variant="outline"
                onClick={() => setOpen(false)}
              >
                {t("admin:actions.close")}
              </Button>
            </div>
          </div>
        </EditorDialog>
      )}
    </>
  );
}

type WorkbenchCondition = RuntimeFormV2["create"]["when"];

type DetailField = {
  name: string;
  labelKey?: string;
  display?: string;
  emptyKey?: string;
  valueLabelPrefix?: string;
};

type DetailSection = {
  titleKey?: string;
  fields?: DetailField[];
  className?: string;
};

type DetailAction = {
  labelKey: string;
  icon?: string;
  variant?: "default" | "outline" | "ghost" | "destructive";
  permission?: string;
  when?: WorkbenchCondition;
  mode?: "event" | "dialog";
  dialog?: string;
  event?: string;
  confirmKey?: string;
};

function renderDetailValue(
  field: DetailField,
  record: ProtocolRecord,
  t: Translator,
): ReactNode {
  const value = record[field.name];
  switch (field.display) {
    case "status":
      return <StatusBadge status={text(value)} />;
    case "date":
      return value ? (
        <ShortDate value={text(value)} />
      ) : (
        <>{t(field.emptyKey || "protocol.empty")}</>
      );
    case "mono":
      return <span className="mono-muted">{text(value)}</span>;
    case "enumBadge":
      return (
        <Badge variant="outline" className="neutral-badge">
          {t((field.valueLabelPrefix ?? "") + text(value))}
        </Badge>
      );
    case "markdown":
      return value ? (
        <MarkdownDisplay value={value} />
      ) : (
        <span className="muted-text">
          {t(field.emptyKey || "protocol.empty")}
        </span>
      );
    case "badges":
      return (
        <div className="cell-tags">
          {records(value).map((item, index) => (
            <Badge variant="outline" className="neutral-badge" key={index}>
              {text(item.name ?? item.label ?? item)}
            </Badge>
          ))}
        </div>
      );
    default:
      return value === undefined || value === null || value === ""
        ? t(field.emptyKey || "protocol.empty")
        : text(value);
  }
}

export function DetailPanelComponent({
  props,
  data,
  dataMap,
  readOnly,
  componentId,
  events,
  emit,
}: ComponentRendererProps) {
  const t = useProtocolTranslation();
  const runtime = useContext(ProtocolRuntimeContext);
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const [confirming, setConfirming] = useState<DetailAction | null>(null);
  if (readOnly && confirming) setConfirming(null);
  const [savedRecordId, setSavedRecordId] = useState<unknown>();
  const client = useQueryClient();
  const rawRecord = text(props.recordPath)
    ? pathValue(data, text(props.recordPath))
    : data;
  const record =
    rawRecord && typeof rawRecord === "object" && !Array.isArray(rawRecord)
      ? (rawRecord as ProtocolRecord)
      : undefined;
  if (!record)
    return (
      <Card render={<section />} variant="flush">
        <EmptyState />
      </Card>
    );

  const actions = (props.actions as DetailAction[] | undefined) ?? [];
  const visibleActions = actions.filter((action) => {
    if (!runtimeAllows(session.permissions, action.permission)) return false;
    if (!action.when || action.when.kind === "") return true;
    return Boolean(
      evaluate(action.when, {
        record: record as Record<string, Json>,
        context: { accountId: session.account.id },
      }),
    );
  });
  function execute(action: DetailAction) {
    if (readOnly) return;
    if (action.mode === "dialog" && action.dialog) {
      setParams((old) => {
        const next = new URLSearchParams(old);
        next.set("dialog", action.dialog ?? "");
        return next;
      });
      return;
    }
    if (!action.event) return;
    if (action.confirmKey) {
      setConfirming(action);
      return;
    }
    emit(action.event, record);
  }

  const sections = (props.sections as DetailSection[] | undefined) ?? [];
  const forms = (props.forms ?? {}) as Record<string, RuntimeFormV2>;
  const dialogMode = ["create", "edit", "view", "access"].includes(
    params.get("dialog") ?? "",
  )
    ? (params.get("dialog") as "create" | "edit" | "view" | "access")
    : undefined;
  const activeForm = dialogMode ? forms[dialogMode] : undefined;
  const formMeta = (props.dialogTitles ?? {}) as Record<
    string,
    FormDialogPresentation
  >;
  const optionsData =
    data && typeof data === "object" && !Array.isArray(data)
      ? { ...(data as ProtocolRecord), ...dataMap }
      : { ...dataMap };
  return (
    <Card
      render={<section />}
      variant="flush"
      className={
        withoutLegacyPanelClass(text(props.className)) || "detail-panel"
      }
    >
      <div className="detail-heading">
        <div>
          <h2>{text(record[text(props.titleField) || "title"])}</h2>
          {text(props.subtitleField) && (
            <p>{text(record[text(props.subtitleField)])}</p>
          )}
        </div>
        {text(props.statusField) &&
          (text(props.statusValuePrefix) ? (
            <Badge variant="outline" className="neutral-badge">
              {t(
                text(props.statusValuePrefix) +
                  text(record[text(props.statusField)]),
              )}
            </Badge>
          ) : (
            <StatusBadge status={text(record[text(props.statusField)])} />
          ))}
      </div>
      {visibleActions.length > 0 && (
        <div className="detail-actions">
          {visibleActions.map((action) => (
            <Button
              key={action.labelKey}
              type="button"
              variant={action.variant ?? "outline"}
              disabled={readOnly}
              onClick={() => execute(action)}
            >
              <Icon name={action.icon} size={15} />
              {t(action.labelKey)}
            </Button>
          ))}
        </div>
      )}
      {savedRecordId === record.id && forms.edit && formMeta.edit?.savedKey && (
        <p role="status">{t(formMeta.edit.savedKey)}</p>
      )}
      {text(props.bodyField) && (
        <div className="detail-body">
          {text(props.bodyTitleKey) && <h3>{t(text(props.bodyTitleKey))}</h3>}
          <MarkdownDisplay value={record[text(props.bodyField)]} />
        </div>
      )}
      {sections.length > 0 && (
        <div className="detail-sections">
          {sections.map((section, sectionIndex) => (
            <section className={section.className} key={sectionIndex}>
              {section.titleKey && <h3>{t(section.titleKey)}</h3>}
              <dl>
                {(section.fields ?? []).map((field) => (
                  <div key={field.name}>
                    <dt>{t(field.labelKey ?? field.name)}</dt>
                    <dd>{renderDetailValue(field, record, t)}</dd>
                  </div>
                ))}
              </dl>
            </section>
          ))}
        </div>
      )}
      {!readOnly && confirming?.confirmKey && (
        <EditorDialog
          open
          onOpenChange={(open) => {
            if (!open) setConfirming(null);
          }}
          title={t("admin:feedback.deleteTitle")}
          description={t(confirming.confirmKey)}
        >
          <div className="editor-footer">
            <Button
              type="button"
              variant="outline"
              onClick={() => setConfirming(null)}
            >
              {t("admin:actions.cancel")}
            </Button>
            <Button
              type="button"
              variant="destructive"
              onClick={() => {
                if (confirming.event) emit(confirming.event, record);
                setConfirming(null);
              }}
            >
              {t("runtime:confirm")}
            </Button>
          </div>
        </EditorDialog>
      )}
      {!readOnly && dialogMode && activeForm && formMeta[dialogMode] && (
        <RuntimeFormDialog
          aiContext={{ componentId, events, emit }}
          definition={activeForm}
          mode={dialogMode}
          record={record}
          optionsData={optionsData}
          titleKey={formMeta[dialogMode].titleKey}
          descriptionKey={formMeta[dialogMode].descriptionKey}
          wide={formMeta[dialogMode].wide}
          presentation={formMeta[dialogMode]}
          onSaved={() => setSavedRecordId(record.id)}
          onReload={() => void invalidateRuntimeData(client, runtime)}
          onClose={() =>
            setParams((old) => {
              const next = new URLSearchParams(old);
              next.delete("dialog");
              return next;
            })
          }
        />
      )}
    </Card>
  );
}

export function RecordFormPanelComponent({
  props,
  data,
  dataMap,
  readOnly,
  componentId,
  events,
  emit,
}: ComponentRendererProps) {
  const t = useProtocolTranslation();
  const navigate = useNavigate();
  const rawRecord = text(props.recordPath)
    ? pathValue(data, text(props.recordPath))
    : data;
  const record =
    rawRecord && typeof rawRecord === "object" && !Array.isArray(rawRecord)
      ? (rawRecord as ProtocolRecord)
      : undefined;
  const form = props.form as RuntimeFormV2 | undefined;
  if (!form)
    return (
      <Card render={<section />} variant="flush">
        <EmptyState />
      </Card>
    );
  const optionsData =
    data && typeof data === "object" && !Array.isArray(data)
      ? { ...(data as ProtocolRecord), ...dataMap }
      : { ...dataMap };
  const target = text(props.successTarget);
  const cancelTarget = text(props.cancelTarget);
  function toTarget(route: string) {
    return route.replace(/:([a-zA-Z][a-zA-Z0-9]*)/g, (_match, key: string) =>
      encodeURIComponent(text(record?.[key] ?? "")),
    );
  }
  return (
    <Card
      render={<section />}
      variant="flush"
      className={withoutLegacyPanelClass(text(props.className)) || "form-panel"}
    >
      <div className="panel-heading">
        <div>
          <h2>{t(text(props.titleKey))}</h2>
          {text(props.descriptionKey) && <p>{t(text(props.descriptionKey))}</p>}
        </div>
      </div>
      <ProtocolRecordForm
        aiContext={{ componentId, events, emit }}
        definition={form}
        mode={text(props.mode) || "create"}
        record={record}
        optionsData={optionsData}
        readOnly={readOnly}
        onCancel={() => cancelTarget && navigate(toTarget(cancelTarget))}
        onSaved={() => target && navigate(toTarget(target))}
      />
    </Card>
  );
}

type WorkbenchAction = {
  labelKey: string;
  icon?: string;
  mode: "view" | "edit" | "access" | "delete" | "event" | "copy" | "membership";
  owner?: "account" | "department";
  reference?: string;
  event?: string;
  permission?: string;
  requirePermissions?: string[];
  notFlagField?: string;
  notFlagUnlessSelf?: boolean;
  notSelf?: boolean;
  when?: WorkbenchCondition;
};

function workbenchActionVisible(
  action: WorkbenchAction,
  row: ProtocolRecord,
  session: { account: { id: number }; permissions: string[] },
) {
  if (!runtimeAllows(session.permissions, action.permission)) return false;
  if (
    action.when?.kind &&
    !evaluate(action.when, { record: row as Record<string, Json> })
  )
    return false;
  if (
    action.requirePermissions?.some(
      (value) => !runtimeAllows(session.permissions, value),
    )
  )
    return false;
  if (action.notFlagField && row[action.notFlagField] === true) return false;
  if (action.notSelf && String(row.id) === String(session.account.id))
    return false;
  return true;
}

type WorkbenchColumn = {
  name: string;
  permission?: string;
  analysis?: import("@/api/generated/runtime").RuntimeAIAnalysisSpec;
  languageFields?: Record<string, string>;
  fields?: ContentField[];
  labelKey?: string;
  display?: string;
  className?: string;
  width?: number;
  titleField?: string;
  subtitleField?: string;
  flagField?: string;
  icon?: string;
  reference?: string;
  field?: string;
  fallbackField?: string;
  itemsField?: string;
  itemTextField?: string;
  itemFallbackField?: string;
  templateKey?: string;
  countFields?: string[];
  emptyKey?: string;
  flagLabelKey?: string;
  relationField?: string;
  relationReference?: string;
  prefixKey?: string;
  valueLabelPrefix?: string;
};

function renderWorkbenchCell(
  column: WorkbenchColumn,
  row: ProtocolRecord,
  references: Record<string, ProtocolRecord[]>,
  t: Translator,
): ReactNode {
  const value = row[column.name];
  switch (column.display) {
    case "avatar": {
      const flagField = column.flagField;
      const subtitleField = column.subtitleField ?? column.field ?? "";
      const name = text(row[column.titleField ?? "name"]);
      return (
        <span className="entity-name">
          <EntityAvatar name={name} seed={Number(row.id ?? 0)} />
          <span>
            <strong>
              {name}
              {flagField && row[flagField] === true ? (
                <ShieldCheck size={13} />
              ) : null}
            </strong>
            {subtitleField ? <small>{text(row[subtitleField])}</small> : null}
          </span>
        </span>
      );
    }
    case "icon": {
      const subtitleField = column.subtitleField;
      const iconField = column.flagField;
      return (
        <div className="entity-name">
          <span className="entity-symbol">
            <Icon
              name={
                iconField
                  ? text(row[iconField]) === "company"
                    ? "building"
                    : "building2"
                  : column.icon
              }
              size={17}
            />
          </span>
          <div>
            <strong>{text(value)}</strong>
            {subtitleField ? <small>{text(row[subtitleField])}</small> : null}
          </div>
        </div>
      );
    }
    case "lookup": {
      const direct = column.field ? row[column.field] : undefined;
      const found = column.reference
        ? references[column.reference]?.find(
            (item) =>
              String(item.id) ===
              String(row[column.fallbackField ?? column.name]),
          )
        : undefined;
      if (found) return <>{text(found.name ?? found.code ?? found.id)}</>;
      if (direct !== undefined && direct !== null && direct !== "")
        return <>{text(direct)}</>;
      return <>{t(column.emptyKey || "admin:fields.unassigned")}</>;
    }
    case "enumBadge":
      return (
        <Badge variant="outline" className="neutral-badge">
          {t((column.prefixKey ?? column.valueLabelPrefix ?? "") + text(value))}
        </Badge>
      );
    case "yesno":
      return <>{value === true ? t("runtime:yes") : t("runtime:no")}</>;
    case "fallback":
      return (
        <>{value ? text(value) : t(column.emptyKey || "protocol.empty")}</>
      );
    case "status":
      return <StatusBadge status={text(value)} />;
    case "date":
      return <ShortDate value={text(value)} />;
    case "mono":
      return <span className="mono-muted">{text(value)}</span>;
    case "scope":
      return (
        <div className="cell-tags">
          {Array.isArray(value)
            ? [
                ...new Set(
                  value.map((item) =>
                    item && typeof item === "object"
                      ? text((item as ProtocolRecord).scope)
                      : text(item),
                  ),
                ),
              ].map((scope) => <ScopeLabel key={scope} scope={scope} />)
            : null}
        </div>
      );
    case "relatedBadges": {
      if (column.flagField && row[column.flagField] === true)
        return (
          <div className="cell-tags">
            <Badge variant="outline" className="neutral-badge">
              <ShieldCheck size={11} />
              {t(column.flagLabelKey || "protocol.empty")}
            </Badge>
          </div>
        );
      const groups = records(row[column.itemsField ?? ""]);
      const relationField = column.relationField ?? "";
      const values: string[] = [];
      for (const group of groups) {
        const department = label(
          t,
          group,
          { fallbackField: column.itemFallbackField },
          references,
          column.reference,
        );
        for (const id of records(group[relationField]).length
          ? []
          : Array.isArray(group[relationField])
            ? group[relationField]
            : []) {
          const role = references[column.relationReference ?? ""]?.find(
            (item) => String(item.id) === String(id),
          );
          values.push(`${department}:${role ? text(role.name) : ""}`);
        }
      }
      if (!values.length)
        return (
          <span className="muted-text">
            {t(column.emptyKey || "protocol.empty")}
          </span>
        );
      return (
        <div className="cell-tags">
          {values.map((value) => (
            <Badge variant="outline" className="neutral-badge" key={value}>
              {value.replace(":", " · ")}
            </Badge>
          ))}
        </div>
      );
    }
    case "badges": {
      const items = row[column.itemsField ?? column.name];
      const referenceIds =
        column.reference &&
        Array.isArray(items) &&
        items.every((id) => typeof id === "number" || typeof id === "string")
          ? new Set<unknown>(items)
          : undefined;
      const values =
        referenceIds && column.reference
          ? (references[column.reference] ?? []).filter((option) =>
              referenceIds.has(option.id),
            )
          : records(items);
      if (!values.length)
        return (
          <span className="muted-text">
            {t(column.emptyKey || "protocol.empty")}
          </span>
        );
      return (
        <div className="cell-tags">
          {values.map((item, index) => (
            <Badge variant="outline" className="neutral-badge" key={index}>
              {referenceIds
                ? text(item.name ?? item.code ?? item.id)
                : column.reference
                  ? label(
                      t,
                      item,
                      { fallbackField: column.itemFallbackField },
                      references,
                      column.reference,
                    )
                  : column.templateKey
                    ? t(column.templateKey, {
                        value: text(item[column.itemTextField ?? ""]),
                      })
                    : text(
                        item[
                          column.itemTextField ??
                            column.itemFallbackField ??
                            "name"
                        ],
                      )}
            </Badge>
          ))}
        </div>
      );
    }
    case "membershipCount": {
      const accounts = references[column.reference ?? ""];
      const count = (accounts ?? []).filter((account) =>
        records(account.memberships).some(
          (membership) =>
            String(membership[column.field ?? "departmentId"]) ===
            String(row.id),
        ),
      ).length;
      return (
        <span className="member-count">
          <Users size={13} />
          {count}
        </span>
      );
    }
    case "countText":
      return (
        <>
          {t(column.templateKey ?? "", {
            count: Number(row[column.field ?? "count"] ?? 0),
          })}
        </>
      );
    case "progress":
      return (
        <>
          {t(column.templateKey ?? "", {
            done: Number(row.taskDoneCount ?? 0),
            total: Number(row[column.field ?? "taskCount"] ?? 0),
          })}
        </>
      );
    case "count":
      return (
        <span className="member-count">
          <Users size={13} />
          {(column.countFields ?? []).reduce(
            (count, field) => count + records(row[field]).length,
            0,
          )}
        </span>
      );
    default:
      return <>{text(value)}</>;
  }
}

function treeCount(
  item: ProtocolRecord,
  data: unknown,
  tree: { countPath?: string; countField?: string; countMode?: string },
) {
  const values = dataset(data, tree.countPath ?? "");
  if (tree.countMode === "memberships")
    return values.filter((account) =>
      records(account.memberships).some(
        (membership) =>
          String(membership[tree.countField ?? "departmentId"]) ===
          String(item.id),
      ),
    ).length;
  return values.filter(
    (row) => String(row[tree.countField ?? "id"]) === String(item.id),
  ).length;
}

export function TreeTablePanelComponent({
  props,
  data,
  readOnly,
  emit,
  componentId,
  panelId,
}: ComponentRendererProps & { panelId?: string }) {
  const t = useProtocolTranslation();
  const [params, setParams] = useSearchParams();
  const tree = (props.tree ?? {}) as {
    titleKey?: string;
    allLabelKey?: string;
    itemsPath?: string;
    countPath?: string;
    parentField?: string;
    selectedParam?: string;
    footnoteKey?: string;
    filterField?: string;
    filterValue?: unknown;
    countField?: string;
    countMode?: string;
    chevron?: boolean;
  };
  const treeItems = dataset(data, tree.itemsPath ?? "");
  const filteredTree = tree.filterField
    ? treeItems.filter(
        (item) => text(item[tree.filterField ?? ""]) === text(tree.filterValue),
      )
    : treeItems;
  const selectedParam = tree.selectedParam ?? "selected";
  const selected = Number(params.get(selectedParam)) || 0;
  const parentField = tree.parentField ?? "parentId";
  const roots = filteredTree.filter(
    (item) =>
      Number(item[parentField]) === 0 ||
      !filteredTree.some(
        (parent) => String(parent.id) === String(item[parentField]),
      ),
  );
  const rows = dataset(data, text(props.rowsPath));
  const rowParentField = text(props.treeRowParentField) || parentField;
  const visibleRows = selected
    ? rows.filter((row) => {
        const value = Number(row[rowParentField]);
        return (
          value === selected ||
          rows.some(
            (row2) =>
              Number(row2.id) === value &&
              Number(row2[rowParentField]) === selected,
          )
        );
      })
    : rows;
  const selectedRecord = filteredTree.find(
    (item) => Number(item.id) === selected,
  );
  const scopedData = {
    ...(data as ProtocolRecord),
    protocolScopedRows: visibleRows,
    protocolSelectedTitle: selectedRecord?.name,
  };
  return (
    <div className="management-split">
      <Card render={<aside />} variant="flush" className="tree-panel">
        <div className="tree-title">
          <Icon name={text(props.treeIcon) || "network"} size={16} />
          {t(tree.titleKey ?? "")}
        </div>
        <Button
          variant="ghost"
          className={`tree-node ${selected === 0 ? "selected" : ""}`}
          aria-pressed={selected === 0}
          onClick={() =>
            setParams((old) => {
              const next = new URLSearchParams(old);
              next.delete(selectedParam);
              return next;
            })
          }
        >
          {tree.chevron ? <Icon name="chevron" size={12} /> : null}
          <Icon name="grid" size={15} />
          <span>{t(tree.allLabelKey ?? "")}</span>
          <small>{rows.length}</small>
        </Button>
        <div className="organization-tree">
          {roots.map((item) => (
            <div key={String(item.id)}>
              <Button
                variant="ghost"
                className={`tree-node ${selected === Number(item.id) ? "selected" : ""}`}
                aria-pressed={selected === Number(item.id)}
                onClick={() =>
                  setParams((old) => {
                    const next = new URLSearchParams(old);
                    next.set(selectedParam, String(item.id));
                    return next;
                  })
                }
              >
                {tree.chevron ? <Icon name="chevron" size={12} /> : null}
                <Icon
                  name={text(props.treeItemIcon) || "building2"}
                  size={15}
                />
                <span>{text(item.name)}</span>
                {tree.countPath ? (
                  <small>{treeCount(item, data, tree)}</small>
                ) : null}
              </Button>
              {filteredTree
                .filter(
                  (child) => String(child[parentField]) === String(item.id),
                )
                .map((child) => (
                  <Button
                    variant="ghost"
                    key={String(child.id)}
                    className={`tree-node tree-child ${selected === Number(child.id) ? "selected" : ""}`}
                    aria-pressed={selected === Number(child.id)}
                    onClick={() =>
                      setParams((old) => {
                        const next = new URLSearchParams(old);
                        next.set(selectedParam, String(child.id));
                        return next;
                      })
                    }
                  >
                    <Icon
                      name={text(props.treeChildIcon) || "building"}
                      size={14}
                    />
                    <span>{text(child.name)}</span>
                  </Button>
                ))}
            </div>
          ))}
        </div>
        <div className="tree-footnote">
          <Icon name={text(props.treeFootnoteIcon) || "network"} size={15} />
          {t(tree.footnoteKey ?? "")}
        </div>
      </Card>
      <TablePanelComponent
        componentId={componentId}
        panelId={panelId}
        props={{
          ...props,
          rowsPath: "protocolScopedRows",
          search: props.search,
        }}
        data={scopedData}
        readOnly={readOnly}
        emit={emit}
      />
    </div>
  );
}

export function CardGridPanelComponent({
  props,
  data,
  readOnly,
  emit,
  componentId,
  panelId,
}: ComponentRendererProps & { panelId?: string }) {
  const t = useProtocolTranslation();
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const [view, setView] = useState<"grid" | "list">("grid");
  const [selectedRows, setSelectedRows] = useState<Set<number>>(new Set());
  const dynamic = useRuntimeTableColumns({
    componentId: view === "list" ? componentId : undefined,
    panelId,
    rowsPath: text(props.rowsPath),
    readOnly,
  });
  const deletion = useRecordDeletion(props, emit, readOnly);
  const rows = dataset(data, text(props.rowsPath));
  const search = params.get(text(props.searchParam) || "q") ?? "";
  const fields = (props.searchFields as string[]) ?? [];
  const filtered = rows.filter(
    (row) =>
      !fields.length ||
      fields.some((field) =>
        text(row[field]).toLowerCase().includes(search.toLowerCase()),
      ),
  );
  const actionConfig = (props.rowActions as WorkbenchAction[]) ?? [];
  const dialog = params.get("dialog");
  const dialogMode =
    dialog && ["create", "edit", "access", "view", "copy"].includes(dialog)
      ? dialog
      : undefined;
  const dialogId = Number(params.get("id")) || 0;
  const selected = rows.find((row) => Number(row.id) === dialogId);
  const forms = (props.forms ?? {}) as Record<string, RuntimeFormV2>;
  const formMeta = (props.dialogTitles ?? {}) as Record<
    string,
    { titleKey: string; descriptionKey: string; wide?: boolean }
  >;
  const columns = (props.columns as WorkbenchColumn[]) ?? [];
  const columnEditor = dynamic.editor(columns);
  const keyField = text(props.keyField) || "id";

  function closeDialog() {
    setParams((old) => {
      const next = new URLSearchParams(old);
      next.delete("dialog");
      next.delete("id");
      return next;
    });
  }

  function actionsFor(row: ProtocolRecord) {
    if (readOnly) return null;
    return (
      <RowActions
        actions={actionConfig
          .filter((action) => workbenchActionVisible(action, row, session))
          .map((action) => ({
            label: t(action.labelKey),
            icon: <Icon name={action.icon} />,
            danger: action.mode === "delete",
            onClick: () => {
              if (action.mode === "delete") {
                deletion.open(row);
                return;
              }
              setParams((old) => {
                const next = new URLSearchParams(old);
                next.set("dialog", action.mode);
                next.set("id", String(row[keyField]));
                return next;
              });
            },
          }))}
      />
    );
  }

  return (
    <>
      <div className="standalone-toolbar">
        <ListSearch
          value={search}
          onChange={(value) =>
            setParams((old) => {
              const next = new URLSearchParams(old);
              if (value) next.set("q", value);
              else next.delete("q");
              return next;
            })
          }
        />
        <div className="toolbar-right">
          <span className="muted-text">
            {t(text(props.totalKey), { count: filtered.length })}
          </span>
          <div className="view-toggle">
            <Button
              variant="ghost"
              className={view === "grid" ? "active" : ""}
              aria-pressed={view === "grid"}
              aria-label={t("admin:actions.grid")}
              onClick={() => setView("grid")}
            >
              <LayoutGrid size={15} />
            </Button>
            <Button
              variant="ghost"
              className={view === "list" ? "active" : ""}
              aria-pressed={view === "list"}
              aria-label={t("admin:actions.list")}
              onClick={() => setView("list")}
            >
              <List size={15} />
            </Button>
          </div>
          {!readOnly &&
            Boolean(props.createKey) &&
            runtimeAllows(
              session.permissions,
              text(props.createPermission),
            ) && (
              <Button
                onClick={() =>
                  setParams((old) => {
                    const next = new URLSearchParams(old);
                    next.set("dialog", "create");
                    return next;
                  })
                }
              >
                <Icon name={text(props.createIcon) || "plus"} size={15} />
                {t(text(props.createKey))}
              </Button>
            )}
        </div>
      </div>
      {view === "grid" ? (
        <div className="role-card-grid">
          {filtered.map((row) => (
            <Card
              render={<article />}
              variant="flush"
              className="role-card"
              key={String(row.id)}
            >
              <div className="role-card-top">
                <span className={`role-symbol tone-${Number(row.id) % 5}`}>
                  <ShieldCheck size={22} />
                </span>
                {actionsFor(row)}
              </div>
              <h2>{text(row.name)}</h2>
              <p>{text(row.description)}</p>
              <div className="role-card-scopes">
                {records(row.grants)
                  .map((grant) => text(grant.scope))
                  .filter(
                    (scope, index, values) => values.indexOf(scope) === index,
                  )
                  .map((scope) => (
                    <ScopeLabel key={scope} scope={scope} />
                  ))}
              </div>
              <div className="role-card-meta">
                <span>
                  <Users size={14} />
                  {t("admin:roles.members", {
                    count: Number(row.memberCount ?? 0),
                  })}
                </span>
                <span>
                  <KeyRound size={14} />
                  {t("admin:roles.permissions", {
                    count: records(row.grants).length,
                  })}
                </span>
              </div>
              <div className="role-card-footer">
                <StatusBadge status={text(row.status)} />
                {!readOnly && (
                  <Link
                    to={text(props.detailHref).replace(":id", String(row.id))}
                  >
                    {t("admin:actions.manageAccess")}
                  </Link>
                )}
              </div>
            </Card>
          ))}
        </div>
      ) : (
        <Card render={<section />} variant="flush">
          {columnEditor && (
            <div className="table-toolbar">
              <div className="toolbar-right ml-auto">{columnEditor}</div>
            </div>
          )}
          <DataTable
            selectable={!readOnly && dynamic.hasAI}
            selection={dynamic.hasAI ? selectedRows : undefined}
            onSelectionChange={dynamic.hasAI ? setSelectedRows : undefined}
            rows={filtered.map((row, index) => {
              const value = Number(row[keyField] ?? row.id ?? index);
              return { ...row, id: Number.isFinite(value) ? value : index };
            })}
            columns={[
              ...columns
                .filter((column) => !dynamic.hidden.has(column.name))
                .map((column) => ({
                  id: column.name,
                  header: column.labelKey ? t(column.labelKey) : column.name,
                  className: column.className,
                  cell: (row: ProtocolRecord) =>
                    renderWorkbenchCell(column, row, {}, t),
                })),
              ...dynamic.grid(selectedRows),
              ...(!readOnly
                ? [
                    {
                      id: "actions",
                      header: t("admin:fields.actions"),
                      className: "actions-column",
                      cell: actionsFor,
                    },
                  ]
                : []),
            ]}
          />
        </Card>
      )}
      {!readOnly && dialogMode && forms[dialogMode] && formMeta[dialogMode] && (
        <RuntimeFormDialog
          definition={forms[dialogMode]}
          mode={dialogMode}
          record={dialogMode === "create" ? undefined : selected}
          optionsData={data}
          titleKey={formMeta[dialogMode].titleKey}
          descriptionKey={formMeta[dialogMode].descriptionKey}
          wide={formMeta[dialogMode].wide}
          onClose={closeDialog}
        />
      )}
      {deletion.feedback}
    </>
  );
}

type WorkbenchPanel = {
  id: string;
  labelKey: string;
  icon?: string;
  permission?: string;
  type:
    | "table"
    | "tree-table"
    | "cards"
    | "master-detail"
    | "detail"
    | "search-picker";
  props: Record<string, unknown>;
};

export function PageTabsComponent({
  props,
  data,
  dataMap,
  readOnly,
  emit,
  events,
  componentId,
}: ComponentRendererProps) {
  const namedData = Object.fromEntries(Object.entries(dataMap ?? {}));
  const scopedData = { ...namedData, primary: data };
  const t = useProtocolTranslation();
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const panels = (props.panels as WorkbenchPanel[]) ?? [];
  const allowed = panels.filter((panel) =>
    runtimeAllows(session.permissions, panel.permission),
  );
  const param = text(props.param);
  const active =
    allowed.find((panel) => panel.id === params.get(param)) ?? allowed[0];
  function renderPanel(panel: WorkbenchPanel) {
    const renderer = {
      props: (panel.props ?? panel) as Record<string, unknown>,
      data: scopedData,
      dataMap: scopedData,
      readOnly,
      emit,
      events,
    };
    if (panel.type === "detail")
      return <DetailPanelComponent {...renderer} data={data} />;
    if (panel.type === "search-picker")
      return (
        <SearchPickerPanelComponent
          {...renderer}
          componentId={componentId}
          panelId={panel.id}
        />
      );
    if (panel.type === "tree-table")
      return (
        <TreeTablePanelComponent
          {...renderer}
          componentId={componentId}
          panelId={panel.id}
        />
      );
    if (panel.type === "cards")
      return (
        <CardGridPanelComponent
          {...renderer}
          componentId={componentId}
          panelId={panel.id}
        />
      );
    if (panel.type === "master-detail")
      return <MasterDetailPanelComponent {...renderer} />;
    return (
      <TablePanelComponent
        {...renderer}
        componentId={componentId}
        panelId={panel.id}
      />
    );
  }
  return (
    <>
      {allowed.length > 1 && (
        <div className="admin-page-tabs">
          {allowed.map((panel) => (
            <Button
              variant="ghost"
              key={panel.id}
              className={active?.id === panel.id ? "active" : ""}
              onClick={() =>
                setParams((old) => {
                  const next = new URLSearchParams(old);
                  next.set(param, panel.id);
                  return next;
                })
              }
            >
              <Icon name={panel.icon} size={15} />
              {t(panel.labelKey)}
            </Button>
          ))}
        </div>
      )}
      {active && renderPanel(active)}
    </>
  );
}

export function MasterDetailPanelComponent({
  props,
  data,
  readOnly,
}: ComponentRendererProps) {
  const t = useProtocolTranslation();
  const [params] = useSearchParams();
  const [notice, setNotice] = useState("");
  const rows = dataset(data, text(props.rowsPath));
  const keyField = text(props.keyField) || "id";
  const selectedParam = text(props.selectedParam) || "id";
  const selected =
    Number(params.get(selectedParam)) || Number(rows[0]?.[keyField]) || 0;
  const record = rows.find((row) => Number(row[keyField]) === selected);
  const titleField = text(props.titleField) || "name";
  const subtitleField = text(props.subtitleField) || "code";
  const title = t(text(props.titleKey));
  const itemIcon = text(props.itemIcon);
  const form = props.form as RuntimeFormV2 | undefined;
  const mode = text(props.mode) || "edit";
  return (
    <div className="management-split permissions-split">
      <Card
        render={<nav />}
        variant="flush"
        aria-label={title}
        className="permission-subjects"
      >
        <h2 className="px-2 pb-2 text-xs font-medium">{title}</h2>
        <ItemGroup className="gap-1">
          {rows.map((row) => {
            const id = text(row[keyField]);
            const subtitle = text(row[subtitleField]);
            const next = new URLSearchParams(params);
            next.set(selectedParam, id);
            return (
              <div key={id} role="listitem">
                <Item
                  size="xs"
                  className="flex-nowrap items-start hover:bg-muted/50 aria-[current=true]:border-border aria-[current=true]:bg-muted"
                  render={<Link to={{ search: next.toString() }} />}
                  aria-current={row === record ? "true" : undefined}
                >
                  {itemIcon && (
                    <ItemMedia
                      variant="icon"
                      className="size-7 translate-y-0 rounded-md border border-border bg-background"
                      aria-hidden="true"
                    >
                      <Icon name={itemIcon} size={16} />
                    </ItemMedia>
                  )}
                  <ItemContent className="min-w-0 wrap-anywhere">
                    <ItemTitle className="w-full text-xs line-clamp-none">
                      {text(row[titleField])}
                    </ItemTitle>
                    {subtitle && (
                      <ItemDescription className="line-clamp-none">
                        {subtitle}
                      </ItemDescription>
                    )}
                  </ItemContent>
                </Item>
              </div>
            );
          })}
        </ItemGroup>
      </Card>
      <Card render={<section />} variant="flush" className="permission-detail">
        {record && form ? (
          <>
            <div className="permission-detail-heading">
              <div>
                <h2>{text(record[titleField])}</h2>
                <p>{text(record[subtitleField])}</p>
              </div>
              <StatusBadge status={text(record.status)} />
            </div>
            <ProtocolRecordForm
              key={JSON.stringify([form.id, selected])}
              readOnly={readOnly}
              definition={form}
              record={record}
              mode={mode}
              optionsData={data}
              onSaved={() => setNotice(t("admin:feedback.saved"))}
            />
          </>
        ) : (
          <EmptyState />
        )}
      </Card>
      {notice && (
        <SuccessNotice message={notice} onClose={() => setNotice("")} />
      )}
    </div>
  );
}

type FormAIContext = Pick<
  ComponentRendererProps,
  "componentId" | "events" | "emit"
>;

function ProtocolRecordForm({
  definition,
  mode,
  record,
  optionsData,
  onClose,
  onCancel,
  readOnly: formReadOnly = false,
  onSaved,
  aiContext,
  presentation,
  onReload,
}: {
  definition: RuntimeFormV2;
  mode: string;
  record?: ProtocolRecord;
  optionsData?: unknown;
  onClose?: () => void;
  onCancel?: () => void;
  readOnly?: boolean;
  onSaved?: () => void;
  aiContext?: FormAIContext;
  presentation?: FormDialogPresentation;
  onReload?: () => void;
}) {
  const { t } = useTranslation(["runtime", "admin"]);
  const runtime = useProtocolRuntime();
  const execute = useWorkbenchCommand();
  const readOnly = formReadOnly || runtime.readOnly;
  useWorkspaceDraft(mode !== "view");
  const session = useSession();
  const route = useParams();
  const [params] = useSearchParams();
  const command = mode === "create" ? definition.create : definition.edit;
  const permissionField = command.fields.find(
    (field) => field.component === "permission-matrix",
  );
  const roleUpdate = command.capability.name === "identity.role.update";
  const roleAssignment =
    command.capability.name === "identity.roleGrant.create";
  const submissionKey = useOperationKey();
  const editRolePermissions =
    roleUpdate && Boolean(permissionField) && mode === "edit";
  const rolePermissionsReadOnly =
    editRolePermissions &&
    !["access:manage", "identity.role.preview", "identity.role.update"].every(
      (permission) => session.permissions.includes(permission),
    );
  const config = useConfiguration();
  const passwordMin = Number(config.value("security.passwordMin", 12));
  const { referencePaths: formPaths = {}, referenceFilters = {} } =
    definition as RuntimeFormV2 & {
      referencePaths?: Record<string, string>;
      referenceFilters?: Record<
        string,
        { optionField?: string; formField?: string; value?: string }[]
      >;
    };
  const [activeGroup, setActiveGroup] = useState(
    () =>
      (definition.groups ?? []).find((group) => group.type === "tabs")?.id ??
      "",
  );
  const [error, setError] = useState<unknown>(null);
  const [originalRecord] = useState(record);
  const errorCode = error instanceof ApiError ? error.code : undefined;
  const errorKey =
    errorCode &&
    !(error instanceof ApiError && error.issue) &&
    presentation?.errorKeys &&
    Object.hasOwn(presentation.errorKeys, errorCode)
      ? presentation.errorKeys[errorCode]
      : undefined;
  const reloadRequired =
    presentation?.reloadOnConflict === true &&
    (errorCode === "conflict" || errorCode === "not_found");
  const [busy, setBusy] = useState(false);
  const [rolePreview, setRolePreview] = useState<{
    input: string;
    result: IdentityRolePreviewOutput;
  }>();
  const [notice, setNotice] = useState("");
  const aiAdoption = useAIFormAdoption();
  const [appliedRevisions, setAppliedRevisions] = useState<
    Record<string, number>
  >({});
  const defaults = useMemo(() => {
    const values: Record<string, unknown> = {};
    for (const field of command.fields) {
      let value = record?.[field.name];
      if (field.component === "membership-editor" && record?.memberships) {
        value = records(record.memberships)
          .filter(
            (membership) =>
              String(membership.departmentId) !== String(record.departmentId),
          )
          .map((membership) => ({
            organizationId: membership.organizationId,
            departmentId: membership.departmentId,
            roleIds: membership.roleIds ?? [],
            overrides: membership.overrides ?? [],
          }));
      }
      values[field.name] =
        value ??
        (field.default.kind ? evaluate(field.default, {}) : undefined) ??
        (field.type === "array" || field.multiple
          ? []
          : field.type === "boolean"
            ? false
            : field.type === "reference" ||
                field.type === "integer" ||
                field.type === "number"
              ? 0
              : "");
    }
    return values;
  }, [command.fields, record]);
  const form = useForm<Record<string, unknown>>({
    resolver: zodResolver(
      formSchema(command.fields, {}).superRefine((values, context) => {
        if (command.capability.name !== "identity.account.create") return;
        const password = values.password;
        if (
          typeof password === "string" &&
          [...password].length < passwordMin
        ) {
          context.addIssue({
            code: "custom",
            path: ["password"],
            message: "passwordPolicy",
          });
        }
      }),
    ),
    defaultValues: defaults,
  });
  const watched = useWatch({ control: form.control }) as Record<
    string,
    unknown
  >;
  const canSubmit =
    !readOnly && mode !== "view" && !reloadRequired && !rolePermissionsReadOnly;
  const tabGroups = (definition.groups ?? []).filter(
    (group) => group.type === "tabs",
  );
  const membershipField = command.fields.find(
    (field) => field.component === "membership-editor",
  );
  const visibleFields = command.fields.filter(
    (field) =>
      !field.hidden &&
      (field.display !== "agentVersion" ||
        runtimeAllows(session.permissions, "ai.config.read")) &&
      evaluate(field.visibleWhen, {
        record: (record ?? {}) as Record<string, Json>,
        form: form.getValues() as Record<string, Json>,
      }),
  );
  const fields = (
    activeGroup
      ? visibleFields.filter((field) => (field.group ?? "") === activeGroup)
      : visibleFields
  ).filter((field) => field.component !== "membership-editor");
  const isFieldDisabled = (field: RuntimeFieldV2) =>
    busy ||
    readOnly ||
    rolePermissionsReadOnly ||
    mode === "view" ||
    field.readOnly ||
    (field.disabledWhen?.kind
      ? Boolean(
          evaluate(field.disabledWhen, {
            record: (record ?? {}) as Record<string, Json>,
            form: watched as Record<string, Json>,
          }),
        )
      : false);
  const assistant = definition.aiAssistant;
  const scopeRecordId = Number(
    mode === "create" ? (route.projectId ?? route.id) : record?.id,
  );
  // A create form may suggest from the draft before any record exists; edit
  // still needs the record to authorize the provider read on the server.
  const hasRecordScope =
    Number.isSafeInteger(scopeRecordId) && scopeRecordId > 0;
  const aiField = (name: string) =>
    command.fields.find((field) => field.name === name);
  // A target may be conditionally visible (the schedule kind decides which
  // time component applies), so it must resolve outside the current visible
  // set. Input fields still need a visible value the model can read.
  const showAssistant =
    assistant &&
    aiContext?.componentId &&
    aiContext.events?.includes(assistant.action) &&
    (mode === "create" || mode === "edit") &&
    !readOnly &&
    (mode === "create" || hasRecordScope) &&
    assistant.inputFields.every((name) =>
      visibleFields.some((field) => field.name === name),
    ) &&
    assistant.targetFields.every((name) => aiField(name));
  // Existing definitions can supply a textarea used exclusively as AI input.
  // Render it inside the assistant when it has no write binding.
  const assistantSource = showAssistant
    ? fields.find(
        (field) =>
          field.type === "string" &&
          field.component === "textarea" &&
          !field.required &&
          !field.group &&
          !field.readOnly &&
          !field.disabledWhen?.kind &&
          !field.visibleWhen?.kind &&
          assistant.inputFields.includes(field.name) &&
          !assistant.targetFields.includes(field.name) &&
          !command.input.some(({ value }) =>
            referencesPath(value, `form.${field.name}`),
          ),
      )
    : undefined;
  const draftField = command.fields.find(
    (field) => field.name === presentation?.aiDraftField,
  );
  const sourceField = draftField ?? assistantSource;
  const editorFields = fields.filter(
    (field) => field.name !== assistantSource?.name,
  );
  const referenceOptions = (
    field: RuntimeFieldV2,
  ): { value: Json; label: string }[] => {
    if (field.reference) {
      const provider = runtime.application.providers.find(
        (item) => item.id === field.reference,
      );
      const path = formPaths[field.reference];
      let rows = path ? dataset(optionsData, path) : [];
      for (const filter of referenceFilters[field.name] ?? []) {
        const optionField = filter.optionField;
        if (!optionField) continue;
        const formField = filter.formField;
        const expected = filter.value;
        rows = rows.filter((row) =>
          formField
            ? String(row[optionField]) === String(watched[formField])
            : expected === undefined || String(row[optionField]) === expected,
        );
      }
      return [
        { value: 0, label: t("runtime:none") },
        ...rows.map((row) => ({
          value: row[provider?.keyField ?? "id"] as Json,
          label: text(
            row[provider?.labelField ?? "name"] ??
              row[provider?.keyField ?? "id"],
          ),
        })),
      ];
    }
    return (field.enum ?? []).map((value) => ({
      value,
      label: field.valueLabelPrefix ? t(field.valueLabelPrefix + value) : value,
    }));
  };

  async function submit(values: Record<string, unknown>) {
    if (busy || !canSubmit) return;
    setBusy(true);
    setError(null);
    setNotice("");
    try {
      const active: Record<string, unknown> = {};
      for (const field of command.fields) {
        const value = values[field.name];
        if (
          value === undefined ||
          ((field.type === "integer" ||
            field.type === "number" ||
            field.type === "reference") &&
            (value === "" || value === null))
        )
          continue;
        active[field.name] =
          field.component === "membership-editor"
            ? { memberships: Array.isArray(value) ? value : [] }
            : value;
      }
      const input = mapInput(command.input, {
        record: ((presentation?.reloadOnConflict ? originalRecord : record) ??
          {}) as Record<string, Json>,
        form: active as Record<string, Json>,
        route: route as Record<string, Json>,
        query: Object.fromEntries(params.entries()) as Record<string, Json>,
        selection: { ids: [] },
        context: { accountId: session.account.id },
      });
      const submission = { ...input };
      if (roleUpdate) {
        const signature = JSON.stringify(input);
        if (rolePreview?.input !== signature) {
          setRolePreview(undefined);
          const preview = await previewIdentityRole(input);
          setRolePreview({ input: signature, result: preview.data });
          return;
        }
        submission.revision = rolePreview.result.revision;
      }
      const result = await execute(
        command.capability.name,
        command.capability.version,
        submission,
        submissionKey.get([command.capability, submission]),
      );
      if (!result) return;
      if (!roleAssignment || result.status === "succeeded")
        submissionKey.clear();
      if (result.status === "awaiting_approval") {
        setNotice(t("runtime:approvalPrefix"));
        return;
      }
      if (result.status !== "succeeded") throw ApiError.fromResult(result);
      aiAdoption.saved(result.invocationId, active);
      onSaved?.();
      onClose?.();
    } catch (cause) {
      setRolePreview(undefined);
      const invalidField = cause instanceof ApiError && cause.issue?.field;
      if (
        invalidField &&
        command.fields.some(({ name }) => name === invalidField)
      ) {
        form.setError(invalidField, {
          type: "server",
          message: errorText(cause, t),
        });
        return;
      }
      setError(cause);
      if (
        presentation?.reloadOnConflict &&
        cause instanceof ApiError &&
        (cause.code === "conflict" || cause.code === "not_found")
      )
        onReload?.();
    } finally {
      setBusy(false);
    }
  }

  const submitButton = (
    <Button type="submit" disabled={busy || !canSubmit}>
      {roleAssignment && <KeyRound aria-hidden />}
      {editRolePermissions &&
        (rolePreview ? <ShieldCheck aria-hidden /> : <Save aria-hidden />)}
      {busy
        ? t("admin:actions.saving")
        : roleUpdate && rolePreview
          ? t("admin:roleReview.apply")
          : roleUpdate && !editRolePermissions
            ? t("admin:roleReview.preview")
            : t(presentation?.submitKey ?? "admin:actions.save")}
    </Button>
  );

  return (
    <form
      className="entity-form"
      noValidate
      onSubmit={form.handleSubmit(submit)}
    >
      {errorKey ? (
        <Alert variant="destructive" className="text-sm text-destructive">
          {t(errorKey)}
        </Alert>
      ) : (
        error !== null && (
          <ProtocolErrorDialog error={error} onClose={() => setError(null)} />
        )
      )}
      {notice && <div role="status">{notice}</div>}
      {editRolePermissions && (
        <div className="sticky top-0 z-10 mb-4 grid gap-2 rounded-md border bg-card p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-sm text-muted-foreground">
              {rolePermissionsReadOnly
                ? t("admin:roleReview.permissionsReadOnly")
                : t("admin:roleReview.saveHint")}
            </p>
            {submitButton}
          </div>
          {rolePreview && (
            <div className="max-h-[35dvh] overflow-auto">
              <RoleChangePreview result={rolePreview.result} />
            </div>
          )}
        </div>
      )}
      {showAssistant && aiContext && (
        <AIFormAssistant
          spec={assistant}
          allowAttachments={!draftField}
          draftSource={
            sourceField && {
              label: t(sourceField.labelKey),
              value: String(watched[sourceField.name] ?? ""),
              maxLength: sourceField.maxLength,
              onChange: (value) =>
                form.setValue(sourceField.name, value, {
                  shouldDirty: true,
                  shouldValidate: true,
                }),
            }
          }
          disabled={
            busy ||
            assistant.targetFields.every((name) => {
              const field = aiField(name);
              return !field || isFieldDisabled(field);
            })
          }
          request={(source) =>
            requestAI(aiContext.emit, assistant.action, {
              ...source,
              now: localNowRFC3339(),
              componentId: aiContext.componentId,
              sceneId: definition.id,
              recordId: hasRecordScope ? scopeRecordId : 0,
              mode,
              draft: Object.fromEntries(
                assistant.inputFields.map((name) => [
                  name,
                  form.getValues(name),
                ]),
              ),
            })
          }
          current={(name) => watched[name]}
          currentValue={(name) => form.getValues(name)}
          label={(name) => t(aiField(name)?.labelKey ?? name)}
          onApplied={aiAdoption.add}
          canApply={({ field, value }) => {
            const config = aiField(field);
            return Boolean(
              config &&
              !isFieldDisabled(config) &&
              formSchema([config], {}).safeParse({
                ...form.getValues(),
                [field]: value,
              }).success,
            );
          }}
          apply={({ field, value }) => {
            form.setValue(field, value, {
              shouldDirty: true,
              shouldValidate: true,
            });
            if (aiField(field)?.component === "markdown")
              setAppliedRevisions((current) => ({
                ...current,
                [field]: (current[field] ?? 0) + 1,
              }));
          }}
        />
      )}
      {tabGroups.length > 0 && (
        <div className="editor-tabs">
          {tabGroups.map((group) => (
            <Button
              variant="ghost"
              key={group.id}
              type="button"
              className={activeGroup === group.id ? "active" : ""}
              aria-selected={activeGroup === group.id}
              data-active={activeGroup === group.id}
              onClick={() => setActiveGroup(group.id)}
            >
              {t(group.labelKey)}
            </Button>
          ))}
        </div>
      )}
      {membershipField && (
        <Controller
          control={form.control}
          name={membershipField.name}
          render={({ field: controlled }) => (
            <MembershipEditor
              value={records(controlled.value)}
              onChange={(next) =>
                controlled.onChange(next as unknown as Json[])
              }
              form={form}
              optionsData={optionsData}
              record={record}
              disabled={busy || readOnly || mode === "view"}
              onSelectMembership={() => setActiveGroup("access")}
              showAccess={tabGroups.length === 0 || activeGroup === "access"}
            />
          )}
        />
      )}
      <div className="editor-grid">
        {editorFields.map((field) => (
          <Controller
            key={field.name}
            control={form.control}
            name={field.name}
            render={({
              field: controlled,
              fieldState: { error: fieldError },
            }) => (
              <>
                {field.component === "permission-matrix" ? (
                  <div className="field-wide">
                    <div className="editor-section-heading">
                      <h3>{t("admin:permissions.matrix")}</h3>
                    </div>
                    {fieldError && (
                      <p className="field-error" role="alert">
                        {fieldError.message}
                      </p>
                    )}
                    <PermissionMatrix
                      catalog={
                        records(
                          pathValue(
                            optionsData,
                            formPaths.catalog ?? "catalog",
                          ),
                        ) as unknown as PermissionDefinition[]
                      }
                      grants={(controlled.value as PermissionGrant[]) ?? []}
                      disabled={isFieldDisabled(field)}
                      onChange={(next) => {
                        controlled.onChange(next);
                        setRolePreview(undefined);
                      }}
                    />
                  </div>
                ) : field.display === "agentVersion" ? (
                  <fieldset
                    className="editor-field"
                    disabled={isFieldDisabled(field)}
                  >
                    <AgentVersionPicker
                      label={t(field.labelKey)}
                      value={text(controlled.value)}
                      onChange={(next) => {
                        controlled.onChange(next);
                        if (fieldError?.type === "server")
                          form.clearErrors(field.name);
                      }}
                    />
                    {fieldError && (
                      <p className="field-error" role="alert">
                        {validationText(fieldError.message, t)}
                      </p>
                    )}
                  </fieldset>
                ) : (
                  <FormField
                    label={t(field.labelKey)}
                    error={fieldError?.message}
                    wide={
                      field.component === "textarea" ||
                      field.component === "subtable" ||
                      field.component === "markdown"
                    }
                  >
                    {field.name === "managerAccountId" &&
                    definition.id === "department.form" ? (
                      <AccountReference
                        label={t(field.labelKey)}
                        id={Number(controlled.value) || 0}
                        disabled={isFieldDisabled(field)}
                        onChange={(id) => {
                          controlled.onChange(id);
                          if (fieldError?.type === "server")
                            form.clearErrors(field.name);
                        }}
                      />
                    ) : (
                      <RegisteredControl
                        key={appliedRevisions[field.name] ?? 0}
                        definition={field}
                        id={`${definition.id}-${field.name}`}
                        name={field.name}
                        value={controlled.value as Json | undefined}
                        onChange={(value) => {
                          controlled.onChange(value);
                          if (controlled.value === value) return;
                          if (fieldError?.type === "server")
                            form.clearErrors(field.name);
                          for (const [name, filters] of Object.entries(
                            referenceFilters,
                          )) {
                            if (
                              filters.some(
                                (filter) => filter.formField === field.name,
                              )
                            )
                              form.setValue(name, 0, { shouldDirty: true });
                          }
                        }}
                        onBlur={controlled.onBlur}
                        disabled={isFieldDisabled(field)}
                        options={referenceOptions(field)}
                      />
                    )}
                  </FormField>
                )}
              </>
            )}
          />
        ))}
      </div>
      {(!editRolePermissions || onCancel || onClose) && (
        <div className="editor-footer">
          {onCancel && (
            <Button
              type="button"
              variant="outline"
              onClick={onCancel}
              disabled={busy}
            >
              {t("admin:actions.cancel")}
            </Button>
          )}
          {onClose && (
            <Button
              type="button"
              variant="outline"
              onClick={onClose}
              disabled={busy}
            >
              {t("admin:actions.cancel")}
            </Button>
          )}
          {!editRolePermissions && (
            <>
              {rolePreview && <RoleChangePreview result={rolePreview.result} />}
              {submitButton}
            </>
          )}
        </div>
      )}
    </form>
  );
}

type MembershipValue = ProtocolRecord;

function MembershipEditor({
  value,
  onChange,
  form,
  optionsData,
  record,
  disabled,
  onSelectMembership,
  showAccess,
}: {
  value: MembershipValue[];
  onChange: (value: MembershipValue[]) => void;
  form: ReturnType<typeof useForm<Record<string, unknown>>>;
  optionsData?: unknown;
  record?: ProtocolRecord;
  disabled: boolean;
  onSelectMembership: () => void;
  showAccess: boolean;
}) {
  const { t } = useTranslation(["runtime", "admin"]);
  const session = useSession();
  const snapshot =
    (pathValue(optionsData, "_accounts") as ProtocolRecord | undefined) ??
    (optionsData as ProtocolRecord | undefined);
  const departments = records(snapshot?.departments);
  const organizations = records(snapshot?.organizations);
  const roles = records(snapshot?.roles);
  const catalog = records(
    snapshot?.catalog,
  ) as unknown as PermissionDefinition[];
  const [selectedIndex, setSelectedIndex] = useState(-1);
  const [additionalDepartment, setAdditionalDepartment] = useState(0);
  const primaryDepartment = Number(form.getValues("departmentId") ?? 0);
  const selectedMembership = value[selectedIndex];
  const canManage =
    !disabled &&
    session.permissions.includes("access:manage") &&
    (!record?.isAdmin || record.id === session.account.id);
  const canGrant =
    canManage && (!record?.isAdmin || Boolean(selectedMembership));
  const roleIds = (selectedMembership?.roleIds ??
    form.getValues("roleIds")) as Json[];
  const overrides = (selectedMembership?.overrides ??
    form.getValues("overrides")) as PermissionGrant[];
  function departmentName(id: unknown): string {
    const department = departments.find(
      (item) => String(item.id) === String(id),
    );
    return department ? text(department.name) : t("admin:fields.unassigned");
  }

  function setRoles(next: Json[]) {
    if (!selectedMembership) {
      form.setValue("roleIds", next, {
        shouldDirty: true,
        shouldValidate: true,
      });
      return;
    }
    onChange(
      value.map((membership, index) =>
        index === selectedIndex ? { ...membership, roleIds: next } : membership,
      ),
    );
  }

  function setGrants(next: PermissionGrant[]) {
    if (!selectedMembership) {
      form.setValue("overrides", next, {
        shouldDirty: true,
        shouldValidate: true,
      });
      return;
    }
    onChange(
      value.map((membership, index) =>
        index === selectedIndex
          ? { ...membership, overrides: next }
          : membership,
      ),
    );
  }

  function addMembership() {
    const department = departments.find(
      (item) => String(item.id) === String(additionalDepartment),
    );
    if (!department || value.length >= 49) return;
    onChange([
      ...value,
      {
        organizationId: department.organizationId,
        departmentId: department.id,
        roleIds: [],
        overrides: [],
      },
    ]);
    setSelectedIndex(value.length);
    setAdditionalDepartment(0);
    onSelectMembership();
  }

  return (
    <section className="membership-editor">
      <div className="editor-section-heading">
        <h3>{t("admin:memberships.title")}</h3>
        <p>{t("admin:memberships.hint")}</p>
      </div>
      <div className="cell-tags">
        <Button
          variant="ghost"
          type="button"
          className="neutral-badge"
          aria-pressed={selectedIndex === -1}
          onClick={() => {
            setSelectedIndex(-1);
            onSelectMembership();
          }}
        >
          {t("admin:memberships.primaryLabel", {
            department: departmentName(primaryDepartment),
          })}
        </Button>
        {value.map((membership, index) => (
          <Button
            variant="ghost"
            type="button"
            className="neutral-badge"
            key={String(membership.departmentId)}
            aria-pressed={selectedIndex === index}
            onClick={() => {
              setSelectedIndex(index);
              onSelectMembership();
            }}
          >
            {departmentName(membership.departmentId)}
          </Button>
        ))}
      </div>
      {canManage && (
        <div className="membership-actions">
          <FormField label={t("admin:memberships.additional")}>
            <ChoiceSelect
              value={String(additionalDepartment)}
              onChange={(nextValue) =>
                setAdditionalDepartment(Number(nextValue))
              }
              options={[
                { value: String(0), label: t("admin:fields.select") },
                ...departments
                  .filter(
                    (department) =>
                      department.status === "active" &&
                      String(department.id) !== String(primaryDepartment) &&
                      !value.some(
                        (membership) =>
                          String(membership.departmentId) ===
                          String(department.id),
                      ),
                  )
                  .map((department) => ({
                    value: String(Number(department.id)),
                    label: t("admin:memberships.option", {
                      organization:
                        organizations.find(
                          (organization) =>
                            String(organization.id) ===
                            String(department.organizationId),
                        )?.name ?? t("admin:fields.unassigned"),
                      department: String(department.name),
                    }),
                  })),
              ]}
            />
          </FormField>
          <Button
            type="button"
            variant="outline"
            disabled={!additionalDepartment || value.length >= 49}
            onClick={addMembership}
          >
            {t("admin:memberships.add")}
          </Button>
          {selectedMembership && (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                onChange(value.filter((_, index) => index !== selectedIndex));
                setSelectedIndex(-1);
              }}
            >
              {t("admin:memberships.remove")}
            </Button>
          )}
        </div>
      )}
      {!disabled && !canManage && (
        <p className="form-hint">{t("admin:memberships.restricted")}</p>
      )}
      {showAccess && (
        <>
          <div className="editor-section-heading">
            <h3>{t("admin:accounts.roles")}</h3>
            <p>{t("admin:accounts.roleHint")}</p>
          </div>
          <div className="role-options">
            {roles.map((role) => {
              const id = role.id as Json;
              const grants = records(role.grants);
              return (
                <label key={String(role.id)}>
                  <Checkbox
                    disabled={!canGrant}
                    checked={roleIds.includes(id)}
                    onCheckedChange={(checked) =>
                      setRoles(
                        checked
                          ? [...roleIds, id]
                          : roleIds.filter((value) => value !== id),
                      )
                    }
                  />
                  <span className="role-option-content">
                    <strong>{String(role.name)}</strong>
                    <small>
                      {t("admin:roles.permissions", { count: grants.length })}
                    </small>
                  </span>
                  <ScopeLabel scope={String(grants[0]?.scope ?? "OWN")} />
                </label>
              );
            })}
          </div>
          <div className="editor-section-heading">
            <h3>{t("admin:accounts.overrides")}</h3>
            <p>{t("admin:accounts.overrideHint")}</p>
          </div>
          {Boolean(record?.isAdmin) && !selectedMembership && (
            <p className="form-hint admin-protection">
              {t("admin:memberships.adminHint")}
            </p>
          )}
          <PermissionMatrix
            key={String(selectedMembership?.departmentId ?? primaryDepartment)}
            catalog={catalog}
            grants={overrides}
            account
            disabled={!canGrant}
            onChange={setGrants}
          />
        </>
      )}
    </section>
  );
}
