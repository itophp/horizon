import { Alert } from "@/components/ui/alert";
import { useContext, useEffect, useId, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  Calculator,
  Check,
  Columns3,
  Pencil,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Trash2,
  X,
} from "lucide-react";
import type {
  ApplicationRuntimeTableColumnsGenerateInput,
  ApplicationRuntimeTableColumnsGenerateOutput,
  ApplicationRuntimeTableColumnsReadInput,
  ApplicationRuntimeTableColumnsReadOutput,
  ApplicationRuntimeTableColumnsSavePersonalInput,
} from "@/api/generated/capability-table-columns";
import {
  runtimeTableColumnPolicySchema,
  type RuntimeTableColumnPolicy,
} from "@/api/generated/runtime";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { AIResultFeedback } from "./ai-result-feedback";
import {
  errorText,
  EditorDialog,
  type AdminColumn,
} from "@/features/identity/shared";
import { runtimeExecute, runtimeRead, runtimeSave } from "@/lib/capabilities";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { useWorkspaceActive } from "../workspace";
import { ProtocolRuntimeContext } from "./runtime-context";
import { BindingScope, ComponentDataRef } from "./layout-renderer";
import { observeAIResult } from "./ai-feedback";
import { tableColumnFormula } from "./table-column-formula";
import type { ProtocolRecord } from "./types";

type Snapshot = ApplicationRuntimeTableColumnsReadOutput;
type Scope = "personal" | "global";
type Revision = Snapshot[Scope];
type SavedColumn = Revision["columns"][number];
type Column =
  ApplicationRuntimeTableColumnsSavePersonalInput["columns"][number];
type BaseColumn = { name: string; labelKey?: string; label?: string };
type Cell = {
  signature: string;
  status: "running" | "failed" | "done";
  value?: string;
  error?: ApiError;
  recordId?: number;
  agentRef?: string;
  tools?: string[];
  invocationId?: string;
};

const capability = "application.runtime.tableColumns.";
const selectionLimit = 20;

function GeneratedColumnValue({ cell }: { cell: Cell }) {
  const { invocationId, recordId, agentRef, tools, value } = cell;
  useEffect(
    () => observeAIResult(invocationId, "displayed", recordId),
    [invocationId, recordId],
  );
  return (
    <div className="grid gap-1">
      <span className="whitespace-pre-wrap break-words">{value}</span>
      {agentRef && (
        <small className="text-muted-foreground">
          {[agentRef, ...(tools ?? [])].join(" · ")}
        </small>
      )}
      {invocationId && (
        <AIResultFeedback
          key={invocationId}
          compact
          invocationId={invocationId}
          recordId={recordId}
        />
      )}
    </div>
  );
}

function ColumnManagerButton({
  onClick,
  loading = false,
  retry = false,
}: {
  onClick: () => void;
  loading?: boolean;
  retry?: boolean;
}) {
  const { t } = useTranslation("runtime");
  return (
    <Button
      type="button"
      variant="outline"
      size="icon"
      aria-label={t("columns.manage")}
      title={t(retry ? "columns.reload" : "columns.manage")}
      aria-busy={loading}
      disabled={loading}
      onClick={onClick}
    >
      <Columns3 aria-hidden />
    </Button>
  );
}

function tableColumnSnapshot(value: unknown): Snapshot {
  const data = value as Partial<Snapshot> | null | undefined;
  if (
    typeof data?.canManageGlobal !== "boolean" ||
    typeof data.canGenerate !== "boolean" ||
    ![data.global, data.personal].every(
      (revision) =>
        typeof revision?.revision === "number" &&
        Array.isArray(revision.hidden) &&
        Array.isArray(revision.columns),
    )
  ) {
    throw new ApiError("table_columns_result_invalid", 502);
  }
  return data as Snapshot;
}

export function useRuntimeTableColumns({
  componentId,
  panelId,
  policy: rawPolicy,
  rowsPath,
  readOnly,
  route = {},
}: {
  componentId?: string;
  panelId?: string;
  policy?: unknown;
  rowsPath?: string;
  readOnly: boolean;
  route?: Readonly<Record<string, string | undefined>>;
}) {
  const context = useContext(ProtocolRuntimeContext);
  const componentDataRef = useContext(ComponentDataRef);
  const panelDataRef = panelId ? rowsPath?.split(".")[0] : undefined;
  const source =
    useContext(BindingScope)[
      (panelDataRef && panelDataRef !== "primary"
        ? panelDataRef
        : componentDataRef) ?? ""
    ];
  const metadataVersion = context?.invocation?.metadataVersion;
  const input: ApplicationRuntimeTableColumnsReadInput | undefined =
    context && componentId && metadataVersion
      ? {
          applicationId: context.application.id,
          pageId: context.pageId,
          componentId,
          metadataVersion,
          ...(panelId ? { panelId } : {}),
        }
      : undefined;
  const query = useQuery({
    queryKey: ["runtime-table-columns", context?.identity, input],
    enabled: useWorkspaceActive() && Boolean(input) && !readOnly,
    queryFn: async ({ signal }) =>
      tableColumnSnapshot(
        await runtimeRead(capability + "read", { ...input }, signal),
      ),
  });
  const { t, i18n } = useTranslation("runtime");
  const [cells, setCells] = useState<Record<string, Cell>>({});
  const [loading, setLoading] = useState(false);
  const [batch, setBatch] = useState<{
    columnId: string;
    done: number;
    failed: number;
    skipped: number;
  }>();
  const pending = useRef(new Set<string>());
  const data = query.data;
  const policy = runtimeTableColumnPolicySchema.safeParse(
    data?.policy ?? rawPolicy,
  ).data;
  const hidden = new Set([
    ...(data?.global.hidden ?? []),
    ...(data?.personal.hidden ?? []),
  ]);
  const parentId = Number(route[policy?.ai?.parentRoute ?? ""]);
  const providerInput = policy?.ai?.list ? source?.providerInput : undefined;
  const locale = i18n.resolvedLanguage === "zh-CN" ? "zh-CN" : "en";
  const canGenerate = Boolean(
    policy?.ai &&
    data?.canGenerate &&
    (policy.ai.list || (Number.isSafeInteger(parentId) && parentId > 0)) &&
    !readOnly,
  );
  const columns = [
    ...(data?.global.columns ?? []),
    ...(data?.personal.columns ?? []),
  ].filter((column) => !hidden.has(column.id));
  const hasAI =
    canGenerate &&
    columns.some((column) => column.kind === "ai" && !column.unavailable);

  function cellIdentity(
    column: SavedColumn,
    row: ProtocolRecord,
    revision: number,
  ) {
    return {
      key: JSON.stringify([
        context?.identity,
        componentId,
        panelId,
        metadataVersion,
        parentId,
        providerInput,
        locale,
        column.id,
        row.id,
      ]),
      signature: JSON.stringify([
        revision,
        row.updatedAt,
        ...(column.fields ?? []).map((field) => row[field]),
      ]),
    };
  }

  async function generate(
    column: SavedColumn,
    rows: ProtocolRecord[],
    revision: number,
    fromHeader = false,
  ) {
    if (!input || !canGenerate || source?.pending) return;
    const entries = rows.map((row) => {
      const { key, signature } = cellIdentity(column, row, revision);
      return {
        key,
        signature,
        recordId: Number(row.id),
        requestKey: JSON.stringify([key, signature]),
      };
    });
    if (
      entries.some(
        ({ requestKey, recordId }) =>
          pending.current.has(requestKey) ||
          !Number.isSafeInteger(recordId) ||
          recordId <= 0,
      )
    )
      return;
    if (fromHeader) {
      setLoading(true);
      setBatch(undefined);
    }
    for (const { key, requestKey } of entries) {
      pending.current.add(requestKey);
      observeAIResult(
        cells[key]?.invocationId,
        "regenerated",
        cells[key]?.recordId,
      );
    }
    setCells((current) => {
      const next =
        Object.keys(current).length >= 500
          ? Object.fromEntries(Object.entries(current).slice(-400))
          : { ...current };
      for (const { key, signature } of entries)
        next[key] = { signature, status: "running" };
      return next;
    });
    const payload: ApplicationRuntimeTableColumnsGenerateInput = {
      ...input,
      columnId: column.id,
      revision,
      locale,
      ...(fromHeader
        ? { recordIds: entries.map((e) => e.recordId) }
        : { recordId: entries[0].recordId }),
      ...(policy?.ai?.list ? {} : { parentId }),
      ...(providerInput && Object.keys(providerInput).length
        ? { providerInput }
        : {}),
    };
    const states: Record<string, Cell> = {};
    try {
      const requestId = crypto.randomUUID();
      const result = await runtimeExecute(
        capability + "generate",
        "1.0.0",
        payload,
        requestId,
        requestId,
      );
      if (result.status !== "succeeded") throw ApiError.fromResult(result);
      const data = result.data as ApplicationRuntimeTableColumnsGenerateOutput;
      for (const { key, recordId, signature } of entries) {
        const row =
          "results" in data
            ? data.results.find((item) => item.recordId === recordId)
            : data;
        if (!row) throw new ApiError("runtime_ai_records", 400);
        const value =
          "reason" in row && row.status === "insufficient"
            ? row.reason
            : row.value;
        if (!value) throw new ApiError("runtime_analysis_output", 400);
        states[key] = {
          signature,
          status: "done",
          value,
          invocationId: result.invocationId,
          recordId: fromHeader ? recordId : undefined,
          agentRef: row.agentRef,
          tools: row.tools,
        };
      }
    } catch (error) {
      for (const { key, signature } of entries)
        states[key] = {
          signature,
          status: "failed",
          error: error instanceof ApiError ? error : undefined,
        };
      if (error instanceof ApiError && error.code === "conflict")
        void query.refetch();
    } finally {
      for (const { requestKey } of entries) pending.current.delete(requestKey);
      if (fromHeader) setLoading(false);
    }
    setCells((current) => {
      const next = { ...current };
      for (const [key, state] of Object.entries(states))
        if (current[key]?.signature === state.signature) next[key] = state;
      return next;
    });
    if (fromHeader) {
      const done = Object.values(states).filter(
        (cell) => cell.status === "done",
      ).length;
      setBatch({
        columnId: column.id,
        done,
        failed: entries.length - done,
        skipped: 0,
      });
    }
  }

  function grid(
    selected: Set<number>,
    refreshing?: boolean,
  ): AdminColumn<ProtocolRecord>[] {
    return columns.map((column) => {
      const revision =
        (column.id.startsWith("global/") ? data?.global : data?.personal)
          ?.revision ?? 0;
      return {
        id: column.id,
        header: column.name,
        renderHeader:
          column.kind === "ai" && canGenerate && !column.unavailable
            ? (rows) => {
                const targets = rows.filter((row) =>
                  selected.has(Number(row.id)),
                );
                const title =
                  !targets.length || targets.length > selectionLimit
                    ? t("columns.selectRows")
                    : t("columns.generateSelected", {
                        count: targets.length,
                      });
                return (
                  <span
                    className="inline-flex items-center gap-2"
                    title={title}
                  >
                    {column.name}
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      title={title}
                      aria-label={title}
                      disabled={
                        loading ||
                        refreshing ||
                        source?.pending ||
                        targets.length === 0 ||
                        targets.length > selectionLimit
                      }
                      onClick={() =>
                        void generate(column, targets, revision, true)
                      }
                    >
                      <Sparkles aria-hidden />
                    </Button>
                    {batch?.columnId === column.id && (
                      <small role="status" className="text-muted-foreground">
                        {t("columns.generationSummary", batch)}
                      </small>
                    )}
                  </span>
                );
              }
            : undefined,
        cell: (row) => {
          if (column.unavailable)
            return (
              <span className="muted-text">{t("columns.unavailable")}</span>
            );
          if (column.kind === "formula") {
            try {
              const value = tableColumnFormula(column.program ?? [], row);
              if (value == null)
                return (
                  <span title={t("columns.empty")}>{t("columns.empty")}</span>
                );
              if (typeof value === "boolean")
                return t(value ? "columns.yes" : "columns.no");
              if (typeof value === "number")
                return new Intl.NumberFormat(locale, {
                  maximumFractionDigits: 12,
                }).format(value);
              return value;
            } catch {
              return (
                <span className="muted-text">{t("columns.formulaError")}</span>
              );
            }
          }
          if (!canGenerate)
            return (
              <span className="muted-text">{t("columns.aiRestricted")}</span>
            );
          const { key, signature } = cellIdentity(column, row, revision);
          const cell = cells[key];
          const current = cell?.signature === signature ? cell : undefined;
          const label =
            current?.status === "done" || (cell && !current)
              ? t("columns.regenerate")
              : t("columns.generate");
          return (
            <div className="flex min-w-32 flex-wrap items-center gap-1">
              {current?.status === "done" && (
                <GeneratedColumnValue cell={current} />
              )}
              {current?.status === "failed" && (
                <span role="status">
                  {current.error ? errorText(current.error, t) : t("ai.failed")}
                </span>
              )}
              {current?.status === "running" ? (
                <span role="status">{t("ai.running")}</span>
              ) : (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={refreshing || source?.pending}
                  aria-label={t("columns.generateCell", {
                    action: label,
                    column: column.name,
                  })}
                  onClick={() => void generate(column, [row], revision)}
                >
                  {label}
                </Button>
              )}
            </div>
          );
        },
      };
    });
  }

  return {
    hidden,
    hasAI,
    grid,
    editor: (base: BaseColumn[]) =>
      input && !readOnly ? (
        data && policy ? (
          <TableColumnManager
            key={JSON.stringify([context?.identity, input])}
            input={input}
            policy={policy}
            data={data}
            base={base}
            reload={() => query.refetch()}
          />
        ) : (
          <ColumnManagerButton
            loading={query.isFetching}
            retry={query.isError}
            onClick={() => void query.refetch()}
          />
        )
      ) : null,
  };
}

function draftColumns(revision: Revision): Column[] {
  return revision.columns.map(
    ({
      id,
      name,
      kind,
      output,
      formula,
      prompt,
      fields,
      labels,
      agentRef,
      related,
    }) => ({
      id: id.slice(id.indexOf("/") + 1),
      name,
      kind,
      output,
      formula,
      prompt,
      agentRef,
      related,
      fields,
      labels,
    }),
  );
}

function TableColumnManager({
  input,
  policy,
  data,
  base,
  reload,
}: {
  input: ApplicationRuntimeTableColumnsReadInput;
  policy: RuntimeTableColumnPolicy;
  data: Snapshot;
  base: BaseColumn[];
  reload: () => Promise<{ data?: Snapshot }>;
}) {
  const { t } = useTranslation("runtime");
  const scopeId = useId();
  const outputId = useId();
  const agentId = useId();
  const aiSourceHintId = useId();
  const [open, setOpen] = useState(false);
  const [scope, setScope] = useState<Scope>("personal");
  const [revision, setRevision] = useState(0);
  const [hidden, setHidden] = useState<string[]>([]);
  const [columns, setColumns] = useState<Column[]>([]);
  const [editing, setEditing] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const writable = scope === "personal" || data.canManageGlobal;
  const baseOptions = base
    .filter(({ name }) => policy.hideable.includes(name))
    .map(({ name, labelKey, label }) => ({
      id: name,
      name: label ?? (labelKey ? t(labelKey) : name),
    }));
  const inherited =
    scope === "personal"
      ? [...baseOptions, ...data.global.columns]
      : baseOptions;
  const options = [
    ...inherited.map(({ id, name }) => ({
      id,
      name,
      hiddenGlobally: scope === "personal" && data.global.hidden.includes(id),
    })),
    ...columns.map((column) => ({
      id: scope + "/" + column.id,
      name:
        column.name ||
        t(column.kind === "ai" ? "columns.ai" : "columns.formula"),
      hiddenGlobally: false,
    })),
  ];
  const fieldName = (field: string) =>
    baseOptions.find(({ id }) => id === field)?.name ?? field;
  const active = columns.find((column) => column.id === editing);
  const blocked = data[scope].revision !== revision;
  const canAddColumns = writable && !saving && columns.length < 20;
  const hasAIFields = Boolean(policy.ai?.fields.length);

  function load(next: Scope, snapshot: Snapshot = data) {
    setScope(next);
    setRevision(snapshot[next].revision);
    setHidden(snapshot[next].hidden);
    setColumns(draftColumns(snapshot[next]));
    setEditing(undefined);
    setError("");
  }

  function update(changes: Partial<Column>) {
    setColumns((current) =>
      current.map((column) =>
        column.id === editing ? { ...column, ...changes } : column,
      ),
    );
  }

  function add(kind: Column["kind"]) {
    const id = crypto.randomUUID();
    setColumns((current) => [
      ...current,
      {
        id,
        name: "",
        kind,
        output: kind === "formula" ? "number" : "text",
      },
    ]);
    setEditing(id);
  }

  async function save() {
    setSaving(true);
    setError("");
    try {
      const payload: ApplicationRuntimeTableColumnsSavePersonalInput = {
        ...input,
        revision,
        hidden: hidden.filter((id) =>
          options.some((option) => option.id === id),
        ),
        columns: columns.map((column) => ({
          id: column.id,
          name: column.name.trim(),
          kind: column.kind,
          output: column.output,
          ...(column.kind === "formula"
            ? { formula: column.formula?.trim() }
            : {
                prompt: column.prompt?.trim(),
                agentRef: column.agentRef,
                related: column.related?.length ? column.related : undefined,
                fields: column.fields?.length ? column.fields : undefined,
                labels:
                  column.output === "label"
                    ? column.labels
                        ?.map((label) => label.trim())
                        .filter(Boolean)
                    : undefined,
              }),
        })),
      };
      await runtimeSave(
        capability + (scope === "global" ? "saveGlobal" : "savePersonal"),
        payload,
        crypto.randomUUID(),
      );
      await reload();
      setOpen(false);
    } catch (failure) {
      const conflict =
        failure instanceof ApiError && failure.code === "conflict";
      setError(conflict ? "columns.conflict" : "columns.saveError");
      if (conflict) void reload();
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <ColumnManagerButton
        onClick={() => {
          load("personal");
          setOpen(true);
        }}
      />
      <EditorDialog
        open={open}
        onOpenChange={(next) => {
          if (!saving) setOpen(next);
        }}
        title={t("columns.manage")}
        description={t("columns.description")}
      >
        <form
          className="runtime-column-form grid gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            void save();
          }}
        >
          <div className="runtime-column-body">
            {data.canManageGlobal && (
              <div className="runtime-column-scope">
                <label htmlFor={scopeId}>{t("columns.scope")}</label>
                <ChoiceSelect
                  id={scopeId}
                  className="min-w-36"
                  aria-label={t("columns.scope")}
                  value={scope}
                  disabled={saving}
                  options={[
                    { value: "personal", label: t("columns.personal") },
                    { value: "global", label: t("columns.global") },
                  ]}
                  onChange={(value) =>
                    load(value === "global" ? "global" : "personal")
                  }
                />
              </div>
            )}
            {options.length > 0 && (
              <fieldset className="runtime-column-section">
                <legend className="runtime-column-section-title">
                  {t("columns.visible")}
                </legend>
                <div className="runtime-column-options">
                  {options.map((column) => (
                    <label className="runtime-column-check" key={column.id}>
                      <Checkbox
                        checked={
                          !column.hiddenGlobally && !hidden.includes(column.id)
                        }
                        disabled={saving || !writable || column.hiddenGlobally}
                        onCheckedChange={(checked) =>
                          setHidden((current) =>
                            checked
                              ? current.filter((id) => id !== column.id)
                              : [...current, column.id],
                          )
                        }
                      />
                      <span>{column.name}</span>
                    </label>
                  ))}
                </div>
              </fieldset>
            )}
            <fieldset className="runtime-column-section">
              <legend className="runtime-column-section-title">
                {t("columns.custom")}
              </legend>
              {columns.map((column) => {
                const invalid = data[scope].columns.some(
                  (item) =>
                    item.id === scope + "/" + column.id && item.unavailable,
                );
                return (
                  <div key={column.id} className="runtime-column-draft">
                    <Button
                      type="button"
                      size="sm"
                      variant={column.id === editing ? "secondary" : "ghost"}
                      aria-pressed={column.id === editing}
                      disabled={saving}
                      onClick={() => setEditing(column.id)}
                    >
                      <Pencil aria-hidden />
                      {column.name ||
                        t(
                          column.kind === "ai"
                            ? "columns.ai"
                            : "columns.formula",
                        )}
                    </Button>
                    {invalid && (
                      <span className="muted-text">
                        {t("columns.unavailable")}
                      </span>
                    )}
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      disabled={saving || !writable}
                      aria-label={t("columns.removeNamed", {
                        name:
                          column.name ||
                          t(
                            column.kind === "ai"
                              ? "columns.ai"
                              : "columns.formula",
                          ),
                      })}
                      onClick={() => {
                        setColumns((current) =>
                          current.filter((item) => item.id !== column.id),
                        );
                        if (editing === column.id) setEditing(undefined);
                      }}
                    >
                      <Trash2 aria-hidden />
                      {t("columns.remove")}
                    </Button>
                  </div>
                );
              })}
              <div className="flex flex-wrap gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canAddColumns}
                  onClick={() => add("formula")}
                >
                  <Calculator aria-hidden />
                  {t("columns.addFormula")}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canAddColumns || !hasAIFields}
                  aria-describedby={hasAIFields ? undefined : aiSourceHintId}
                  onClick={() => add("ai")}
                >
                  <Sparkles aria-hidden />
                  {t("columns.addAI")}
                </Button>
              </div>
              {!hasAIFields && (
                <p
                  id={aiSourceHintId}
                  className="mt-2 text-xs text-muted-foreground"
                >
                  {t("columns.aiSourceUnavailable")}
                </p>
              )}
            </fieldset>
            {active && (
              <fieldset
                className="runtime-column-section runtime-column-editor"
                disabled={saving || !writable}
              >
                <legend className="runtime-column-section-title">
                  {t(active.kind === "ai" ? "columns.ai" : "columns.formula")}
                </legend>
                <label className="runtime-column-field">
                  {t("columns.name")}
                  <Input
                    maxLength={80}
                    value={active.name}
                    onChange={(event) => update({ name: event.target.value })}
                  />
                </label>
                <div className="runtime-column-field">
                  <label htmlFor={outputId}>{t("columns.output")}</label>
                  <ChoiceSelect
                    id={outputId}
                    className="w-full"
                    aria-label={t("columns.output")}
                    value={active.output}
                    disabled={saving || !writable}
                    options={
                      active.kind === "formula"
                        ? [
                            { value: "number", label: t("columns.number") },
                            { value: "text", label: t("columns.text") },
                            { value: "boolean", label: t("columns.boolean") },
                          ]
                        : [
                            { value: "text", label: t("columns.text") },
                            { value: "label", label: t("columns.label") },
                          ]
                    }
                    onChange={(output) => {
                      if (
                        output === "number" ||
                        output === "text" ||
                        output === "boolean" ||
                        output === "label"
                      )
                        update({ output });
                    }}
                  />
                </div>
                {active.kind === "formula" ? (
                  <>
                    <label className="runtime-column-field">
                      {t("columns.formula")}
                      <Textarea
                        maxLength={500}
                        value={active.formula ?? ""}
                        spellCheck={false}
                        onChange={(event) =>
                          update({ formula: event.target.value })
                        }
                      />
                      <small className="muted-text">
                        {t("columns.formulaHelp")}
                      </small>
                    </label>
                    <div className="flex flex-wrap gap-1.5">
                      {Object.keys(policy.formula).map((field) => (
                        <Button
                          type="button"
                          key={field}
                          variant="outline"
                          size="xs"
                          onClick={() =>
                            update({
                              formula:
                                (active.formula ?? "") + "[" + field + "]",
                            })
                          }
                        >
                          {fieldName(field)}
                        </Button>
                      ))}
                    </div>
                  </>
                ) : (
                  <>
                    <div className="runtime-column-field">
                      <label htmlFor={agentId}>{t("columns.agent")}</label>
                      {policy.ai?.agentRef || policy.ai?.agentSlot ? (
                        <span>{policy.ai.agentRef ?? policy.ai.agentSlot}</span>
                      ) : (
                        <ChoiceSelect
                          id={agentId}
                          aria-label={t("columns.agent")}
                          className="w-full"
                          value={active.agentRef ?? "scene"}
                          disabled={saving || !writable}
                          options={[
                            { value: "scene", label: t("columns.sceneAgent") },
                            ...(data.agents ?? []).map(({ name, ref }) => ({
                              value: ref,
                              label: name + " · " + ref,
                            })),
                            ...(active.agentRef &&
                            !data.agents?.some(
                              (agent) => agent.ref === active.agentRef,
                            )
                              ? [
                                  {
                                    value: active.agentRef,
                                    label: active.agentRef,
                                  },
                                ]
                              : []),
                          ]}
                          onChange={(value) =>
                            update({
                              agentRef: value === "scene" ? undefined : value,
                            })
                          }
                        />
                      )}
                    </div>
                    {policy.ai?.related?.length ? (
                      <fieldset className="grid gap-2">
                        <legend>{t("columns.related")}</legend>
                        {policy.ai.related.map(({ source, fields }) => (
                          <label key={source} className="runtime-column-check">
                            <Checkbox
                              checked={
                                active.related?.includes(source) ?? false
                              }
                              onCheckedChange={(checked) =>
                                update({
                                  related: checked
                                    ? [...(active.related ?? []), source]
                                    : active.related?.filter(
                                        (item) => item !== source,
                                      ),
                                })
                              }
                            />
                            {t("columns.relatedFields", {
                              source,
                              fields: fields.join(", "),
                            })}
                          </label>
                        ))}
                      </fieldset>
                    ) : null}
                    <label className="runtime-column-field">
                      {t("columns.prompt")}
                      <Textarea
                        maxLength={2000}
                        value={active.prompt ?? ""}
                        onChange={(event) =>
                          update({ prompt: event.target.value })
                        }
                      />
                    </label>
                    <fieldset className="grid gap-2">
                      <legend className="mb-2 text-sm">
                        {t("columns.fields")}
                      </legend>
                      <div className="flex flex-wrap gap-3">
                        {policy.ai?.fields.map((field) => (
                          <label className="runtime-column-check" key={field}>
                            <Checkbox
                              checked={active.fields?.includes(field) ?? false}
                              onCheckedChange={(checked) =>
                                update({
                                  fields: checked
                                    ? [...(active.fields ?? []), field]
                                    : active.fields?.filter(
                                        (item) => item !== field,
                                      ),
                                })
                              }
                            />
                            {fieldName(field)}
                          </label>
                        ))}
                      </div>
                    </fieldset>
                    {active.output === "label" && (
                      <label className="grid gap-1.5 text-sm">
                        {t("columns.labels")}
                        <Textarea
                          value={active.labels?.join("\n") ?? ""}
                          maxLength={610}
                          onChange={(event) =>
                            update({ labels: event.target.value.split("\n") })
                          }
                        />
                      </label>
                    )}
                  </>
                )}
              </fieldset>
            )}
          </div>
          {(error || blocked) && (
            <Alert variant="destructive" className="text-sm text-destructive">
              {t(blocked ? "columns.conflict" : error)}
            </Alert>
          )}
          <div className="runtime-column-footer">
            <Button
              type="button"
              variant="ghost"
              className="mr-auto"
              disabled={saving || !writable}
              onClick={() => {
                setHidden([]);
                setColumns([]);
                setEditing(undefined);
              }}
            >
              <RotateCcw aria-hidden />
              {t("columns.reset")}
            </Button>
            {blocked && (
              <Button
                type="button"
                variant="outline"
                onClick={() =>
                  void reload().then(
                    (result) => result.data && load(scope, result.data),
                  )
                }
              >
                <RefreshCw aria-hidden />
                {t("columns.reload")}
              </Button>
            )}
            <Button
              type="button"
              variant="outline"
              disabled={saving}
              onClick={() => setOpen(false)}
            >
              <X aria-hidden />
              {t("common:actions.cancel", {
                defaultValue: t("columns.cancel"),
              })}
            </Button>
            <Button
              type="submit"
              disabled={
                saving ||
                !writable ||
                blocked ||
                columns.some((column) => !column.name.trim())
              }
            >
              <Check aria-hidden />
              {t(saving ? "columns.saving" : "columns.save")}
            </Button>
          </div>
        </form>
      </EditorDialog>
    </>
  );
}
