import { useUsageAgentLabel } from "./agent-names";
import type { UsageResult } from "./usage-result";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import type {
  AiUsageSummaryInput,
  AiUsageListOutput,
  AiUsageGetOutput,
} from "@/api/generated/capability-ai-config";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Checkbox } from "@/components/ui/checkbox";
import { FieldLabel } from "@/components/ui/field";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";
import {
  cacheUsageColumns,
  requestCacheUsage,
  usageRateFormat,
} from "./cache-usage";
import {
  AgentNameRetry,
  Pager,
  QueryState,
  UsageCard,
  usageTableProps,
} from "./controls";
import { RequestSheet } from "./request-sheet";

type Range = AiUsageSummaryInput;
const pageSize = 30;
type RequestViewProps = {
  base: Range;
  formatTime: (value: string) => string;
  format: (value: number) => string;
};

function useRequestKey() {
  const session = useSession();
  return useAiKey(
    "usage-requests",
    session.portal ?? "",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
}

export function UsageRequests(props: RequestViewProps) {
  const { base } = props;
  const key = useRequestKey();
  const [sort, setSort] = useState(base.runRef ? "sequence" : "time");
  const [cursors, setCursors] = useState<string[]>([]);
  const [unverifiedOnly, setUnverifiedOnly] = useState(false);
  const cursor = cursors.at(-1);
  const list = useQuery({
    queryKey: [...key, base, sort, cursor, unverifiedOnly],
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.list",
        { ...base, limit: pageSize, cursor, sort, unverifiedOnly },
        signal,
      )) as AiUsageListOutput,
  });
  return (
    <UsageRequestList
      {...props}
      unverifiedOnly={unverifiedOnly}
      setUnverifiedOnly={(checked) => {
        setUnverifiedOnly(checked);
        setCursors([]);
      }}
      list={list}
      sort={sort}
      cursors={cursors}
      setSort={(value) => {
        setSort(value);
        setCursors([]);
      }}
      setCursors={setCursors}
    />
  );
}

type RequestListProps = RequestViewProps & {
  unverifiedOnly: boolean;
  setUnverifiedOnly?: (checked: boolean) => void;
  list: UsageResult<AiUsageListOutput>;
  sort: string;
  cursors: string[];
  setSort: (sort: string) => void;
  setCursors: (cursors: string[]) => void;
};

export function UsageRequestList(props: RequestListProps) {
  const canView = useSession().permissions.includes("ai.usage.get");
  const scope = useRequestKey();
  return (
    <RequestTable
      key={JSON.stringify([scope, canView])}
      scope={scope}
      canView={canView}
      {...props}
    />
  );
}

function RequestTable({
  base,
  unverifiedOnly,
  setUnverifiedOnly,
  formatTime,
  format,
  list,
  sort,
  cursors,
  setSort,
  setCursors,
  scope,
  canView,
}: RequestListProps & {
  scope: ReturnType<typeof useRequestKey>;
  canView: boolean;
}) {
  const { t, i18n } = useTranslation("ai");
  const { permissions } = useSession();
  const startField = canView ? "requestStart" : "firstAt";
  const tableScope = JSON.stringify([base, sort, cursors, unverifiedOnly]);
  const [selection, setSelection] = useState<{ scope: string; id: string }>();
  const selected = selection?.scope === tableScope ? selection.id : undefined;
  if (selection && !selected) setSelection(undefined);
  const setSelected = (id?: string) =>
    setSelection(id ? { scope: tableScope, id } : undefined);
  const detail = useQuery({
    queryKey: [...scope, "detail", base, selected],
    enabled: !!selected && canView,
    gcTime: 0,
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.get",
        { ...base, id: selected },
        signal,
      )) as AiUsageGetOutput,
  });
  const agentLabel = useUsageAgentLabel();
  const source = (row: AiUsageGetOutput) =>
    t(`usage.sources.${row.agentSource ?? "unrecorded"}`);
  const purpose = (row: AiUsageGetOutput) =>
    t(`usage.purposes.${row.purpose ?? "unrecorded"}`);
  const text = (label: string) => t(`usage.${label}`);
  const unknown = text("unknown");
  const token = (value: number | undefined) =>
    value === undefined ? unknown : format(value);
  const rateFormat = usageRateFormat(i18n.resolvedLanguage);
  const rate = (value: number | undefined) =>
    value === undefined ? unknown : rateFormat.format(value);
  const origin = (value: string) =>
    t(`usage.origins.${value}`, { defaultValue: value || unknown });
  const status = (value: string) =>
    t(`usage.statuses.${value}`, { defaultValue: value || unknown });
  const detailRow = selected && detail.isSuccess ? detail.data : undefined;
  const detailCache = detailRow && requestCacheUsage(detailRow);
  const rows = (list.data?.items ?? []).map((row) => ({
    ...row,
    ...requestCacheUsage(row),
  }));
  return (
    <>
      {setUnverifiedOnly &&
        (permissions.includes("assistant:use") ||
          permissions.includes("ai.config.read")) && (
          <div className="flex flex-wrap items-center gap-3">
            <FieldLabel>
              <Checkbox
                checked={unverifiedOnly}
                onCheckedChange={(value) => setUnverifiedOnly(value === true)}
              />
              {text("unverifiedOnly")}
            </FieldLabel>
            {unverifiedOnly && (
              <span className="text-xs text-muted-foreground">
                {text("unverifiedScope")}
              </span>
            )}
          </div>
        )}
      {rows.some((row) => row.agentNameStatus === "error") && (
        <AgentNameRetry retry={list.refetch} />
      )}
      {list.isError ? (
        <UsageCard>
          <QueryState
            loading={list.isLoading}
            error={list.isError}
            retry={() => void list.refetch()}
          />
        </UsageCard>
      ) : (
        <TablePanelComponent
          dataRefreshing={list.isLoading}
          footer={
            (list.isLoading || cursors.length > 0 || rows.length > 0) && (
              <Pager
                loading={list.isLoading}
                page={cursors.length}
                next={!!list.data?.nextCursor}
                onPage={(page) => {
                  if (page < cursors.length) setCursors(cursors.slice(0, page));
                  else if (list.data?.nextCursor)
                    setCursors([...cursors, list.data.nextCursor]);
                }}
              />
            )
          }
          {...usageTableProps({
            rows,
            openField: startField,
            onOpenRow: canView ? (row) => setSelected(row.id) : undefined,
            columns: [
              {
                field: startField,
                cell: (row) => formatTime(row.startedAt),
              },
              { field: "agent", cell: (row) => agentLabel(row) },
              { field: "version", cell: (row) => row.version || unknown },
              { field: "agentSource", cell: (row) => source(row) },
              { field: "purpose", cell: (row) => purpose(row) },
              { field: "origin", cell: (row) => origin(row.origin) },
              { field: "scene", cell: (row) => row.scene || unknown },
              { field: "provider", cell: (row) => row.provider || unknown },
              { field: "model", cell: (row) => row.model || unknown },
              { field: "input", cell: (row) => token(row.inputTokens) },
              ...cacheUsageColumns(token, rate),
              { field: "output", cell: (row) => token(row.outputTokens) },
              { field: "total", cell: (row) => token(row.totalTokens) },
              {
                field: "duration",
                cell: (row) =>
                  row.durationMs === undefined
                    ? unknown
                    : t("usage.durationValue", {
                        value: format(row.durationMs),
                      }),
              },
              { field: "status", cell: (row) => status(row.status) },
              {
                field: "usageStatus",
                prefixKey: "ai:usage.statuses.",
                cell: (row) => row.usageStatus || "unknown",
              },
            ],
          })}
        >
          <div className="toolbar-right ml-auto">
            <ChoiceSelect
              className="toolbar-select"
              aria-label={text("sort")}
              value={sort}
              options={[
                { value: "sequence", label: text("requestOrder") },
                { value: "time", label: text("recent") },
                { value: "tokens", label: text("largest") },
              ]}
              onChange={setSort}
            />
          </div>
        </TablePanelComponent>
      )}
      <RequestSheet
        selected={selected}
        onSelect={setSelected}
        sequence={base.runRef && sort === "sequence" ? rows : []}
        detail={detail}
      >
        {detailRow && (
          <>
            {detailRow.agentNameStatus === "error" && (
              <AgentNameRetry retry={() => void detail.refetch()} />
            )}
            <dl className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 text-sm">
              {[
                ["requestID", detailRow.id],
                ["agent", agentLabel(detailRow)],
                ["version", detailRow.version],
                ["agentSource", source(detailRow)],
                ["purpose", purpose(detailRow)],
                ["firstAt", formatTime(detailRow.startedAt)],
                [
                  "finishedAt",
                  detailRow.finishedAt
                    ? formatTime(detailRow.finishedAt)
                    : undefined,
                ],
                ["origin", origin(detailRow.origin)],
                ["scene", detailRow.scene],
                ["provider", detailRow.provider],
                ["model", detailRow.model],
                ["input", token(detailRow.inputTokens)],
                ["cached", token(detailRow.cachedTokens)],
                ["uncached", token(detailCache?.uncachedTokens)],
                ["cacheRate", rate(detailCache?.cacheRate)],
                ["output", token(detailRow.outputTokens)],
                ["total", token(detailRow.totalTokens)],
                ["reasoning", token(detailRow.reasoningTokens)],
                ["status", status(detailRow.status)],
                ["usageStatus", status(detailRow.usageStatus)],
                ["httpStatus", detailRow.httpStatus],
                ["runRef", detailRow.runRef],
                ["invocation", detailRow.invocationId],
                ["modelConfig", detailRow.modelConfiguration],
              ].map(([label, value]) => (
                <div key={label} className="contents">
                  <dt className="text-muted-foreground">
                    {text(String(label))}
                  </dt>
                  <dd className="min-w-0 break-all">{value || unknown}</dd>
                </div>
              ))}
            </dl>
          </>
        )}
      </RequestSheet>
    </>
  );
}
