import { useUsageAgentLabel } from "./agent-names";
import type { UsageResult } from "./usage-result";
import { useTranslation } from "react-i18next";
import type { AiUsageBreakdownOutput } from "@/api/generated/capability-ai-config";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import type { UsageBucket } from "./charts";
import { cacheUsageColumns, usageRateFormat } from "./cache-usage";
import {
  AgentNameRetry,
  Pager,
  QueryState,
  UsageCard,
  usageTableProps,
} from "./controls";

export function UsageRankings({
  ranking,
  format,
  percent,
  onAgent,
  agentLabel,
}: {
  ranking: UsageResult<AiUsageBreakdownOutput>;
  format: (value: number) => string;
  percent: (value: number) => string;
  onAgent: (row: UsageBucket) => void;
  agentLabel: (row: UsageBucket) => string;
}) {
  const { t, i18n } = useTranslation("ai");
  const text = (label: string) => t("usage." + label);
  const coverageFormat = usageRateFormat(i18n.resolvedLanguage);
  const unknown = text("unknown");
  const cacheColumns = cacheUsageColumns(
    (value) => (value === undefined ? unknown : format(value)),
    (value) => (value === undefined ? unknown : coverageFormat.format(value)),
  );
  const rows = ranking.data?.items ?? [];
  const metrics = [
    { field: "runs", cell: (row: UsageBucket) => format(row.runs) },
    { field: "requests", cell: (row: UsageBucket) => format(row.requests) },
    {
      field: "input",
      cell: (row: UsageBucket) =>
        row.inputMeasured ? format(row.inputTokens) : text("unknown"),
    },
    ...cacheColumns,
    {
      field: "output",
      cell: (row: UsageBucket) =>
        row.outputMeasured ? format(row.outputTokens) : text("unknown"),
    },
    {
      field: "total",
      cell: (row: UsageBucket) =>
        row.measured ? format(row.totalTokens) : text("unknown"),
    },
    {
      field: "mean",
      cell: (row: UsageBucket) =>
        row.measuredRuns ? format(row.averageRunTokens) : text("unknown"),
    },
    {
      field: "p95",
      cell: (row: UsageBucket) =>
        row.measuredRuns ? format(row.p95RunTokens) : text("unknown"),
    },
    {
      field: "failedTokens",
      cell: (row: UsageBucket) => format(row.failedTokens),
    },
    {
      field: "coverage",
      cell: (row: UsageBucket) =>
        row.requests
          ? coverageFormat.format(row.reported / row.requests)
          : text("unknown"),
    },
    {
      field: "periodChange",
      cell: (row: UsageBucket) =>
        row.previousTotal
          ? percent((row.totalTokens - row.previousTotal) / row.previousTotal)
          : text("unknown"),
    },
  ];
  if (ranking.isError) {
    return (
      <UsageCard>
        <QueryState
          loading={ranking.isLoading}
          error={ranking.isError}
          retry={() => void ranking.refetch()}
        />
      </UsageCard>
    );
  }
  return (
    <>
      {rows.some((row) => row.agentNameStatus === "error") && (
        <AgentNameRetry retry={ranking.refetch} />
      )}
      <TablePanelComponent
        dataRefreshing={ranking.isLoading}
        {...usageTableProps({
          rows,
          columns: [{ field: "agent", cell: agentLabel }, ...metrics],
          openField: "agent",
          onOpenRow: onAgent,
        })}
      />
    </>
  );
}

export function UsageRuns({
  runs,
  page,
  onPage,
  format,
  formatTime,
  origin,
  status,
  onRun,
}: {
  runs: UsageResult<AiUsageBreakdownOutput>;
  page: number;
  onPage: (page: number) => void;
  format: (value: number) => string;
  formatTime: (value: string) => string;
  origin: (value: string) => string;
  status: (value: string) => string;
  onRun?: (row: UsageBucket) => void;
}) {
  const { t, i18n } = useTranslation("ai");
  const agentLabel = useUsageAgentLabel();
  const unknown = t("usage.unknown");
  const rateFormat = usageRateFormat(i18n.resolvedLanguage);
  const cacheColumns = cacheUsageColumns(
    (value) => (value === undefined ? unknown : format(value)),
    (value) => (value === undefined ? unknown : rateFormat.format(value)),
  );
  const rows = runs.data?.items ?? [];
  const startField = onRun ? "runStart" : "firstAt";
  if (runs.isError) {
    return (
      <UsageCard>
        <QueryState
          loading={runs.isLoading}
          error={runs.isError}
          retry={() => void runs.refetch()}
        />
      </UsageCard>
    );
  }
  return (
    <>
      {rows.some((row) => row.agentNameStatus === "error") && (
        <AgentNameRetry retry={runs.refetch} />
      )}
      <TablePanelComponent
        dataRefreshing={runs.isLoading}
        footer={
          (runs.isLoading || page > 0 || rows.length > 0) && (
            <Pager
              loading={runs.isLoading}
              page={page}
              next={runs.data?.hasMore === true}
              onPage={onPage}
            />
          )
        }
        {...usageTableProps({
          rows,
          openField: startField,
          onOpenRow: onRun,
          columns: [
            {
              field: startField,
              cell: (row) => (row.firstAt ? formatTime(row.firstAt) : unknown),
            },
            { field: "agent", cell: agentLabel },
            {
              field: "version",
              cell: (row) =>
                row.runVersion ||
                (row.agentNameStatus === "multiple" ? "—" : unknown),
            },
            { field: "origin", cell: (row) => origin(row.runOrigin ?? "") },
            { field: "scene", cell: (row) => row.runScene || unknown },
            {
              field: "runOutcome",
              cell: (row) =>
                row.outcomes
                  ?.split(",")
                  .filter(Boolean)
                  .map(status)
                  .join(" · ") || unknown,
            },
            { field: "requests", cell: (row) => format(row.requests) },
            {
              field: "input",
              cell: (row) =>
                row.inputMeasured ? format(row.inputTokens) : unknown,
            },
            ...cacheColumns,
            {
              field: "output",
              cell: (row) =>
                row.outputMeasured ? format(row.outputTokens) : unknown,
            },
            {
              field: "total",
              cell: (row) => (row.measured ? format(row.totalTokens) : unknown),
            },
            {
              field: "duration",
              cell: (row) =>
                row.finishedAt && row.firstAt
                  ? t("usage.durationValue", {
                      value: format(
                        Date.parse(row.finishedAt) - Date.parse(row.firstAt),
                      ),
                    })
                  : unknown,
            },
            {
              field: "usageStatus",
              prefixKey: "ai:usage.statuses.",
              cell: (row) =>
                row.reported === row.requests
                  ? "reported"
                  : row.measured
                    ? "partial"
                    : "unknown",
            },
          ],
        })}
      />
    </>
  );
}
