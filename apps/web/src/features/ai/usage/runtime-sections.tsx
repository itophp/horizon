import { useContext, type ReactNode } from "react";
import {
  BindingScope,
  ComponentDataRef,
} from "@/features/application-runtime/protocol/layout-renderer";
import { useTranslation } from "react-i18next";
import type {
  AiUsageBreakdownOutput,
  AiUsageListOutput,
  AiUsageSeriesOutput,
  AiUsageSummaryOutput,
} from "@/api/generated/capability-ai-config";
import type {
  ComponentRegistry,
  ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { useUsageAgentLabel } from "./agent-names";
import { UsageRankings, UsageRuns } from "./breakdowns";
import type { UsageBucket } from "./charts";
import { UsageCard } from "./controls";
import {
  UsageDistribution,
  UsageMetrics,
  UsageTopAgents,
  UsageTrend,
} from "./overview";
import { UsageRequestList } from "./requests";
import { RuntimeUsageFilters } from "./runtime-filters";
import { useRuntimeUsageLocation } from "./runtime-location";
import type { UsageResult } from "./usage-result";

// Provider failures, pending states and retry actions are rendered by ComponentNode.
function useBoundResult<T>(data: unknown): UsageResult<T> {
  const ref = useContext(ComponentDataRef);
  const state = useContext(BindingScope)[ref ?? ""];
  return {
    data: data as T | undefined,
    isSuccess: data != null,
    isError: Boolean(state?.error),
    isLoading: Boolean(state?.pending),
    refetch: () => state?.refetch(),
  };
}

function Metrics({ data }: ComponentRendererProps) {
  const summary = data as AiUsageSummaryOutput | undefined;
  const { format, percent } = useRuntimeUsageLocation();
  const current = summary?.current;
  const previous = summary?.previous;
  return (
    <UsageMetrics
      summary={summary}
      format={format}
      percent={(value) => percent.format(value)}
      coverage={
        current?.requests ? current.reported / current.requests : undefined
      }
      change={
        current && previous?.totalTokens
          ? (current.totalTokens - previous.totalTokens) / previous.totalTokens
          : undefined
      }
    />
  );
}

function Trend({ data, dataMap }: ComponentRendererProps) {
  const { can, update, changeFilters, measure, bucketLabel } =
    useRuntimeUsageLocation();
  return (
    <UsageTrend
      summary={dataMap?.summary as AiUsageSummaryOutput | undefined}
      trend={useBoundResult<AiUsageSeriesOutput>(data)}
      bucketLabel={bucketLabel}
      measure={measure}
      onMeasure={(value) => update({ measure: value })}
      onBucket={
        can("list")
          ? (row) =>
              changeFilters({
                view: "requestsTab",
                bucketFrom: row.bucketStart,
                bucketTo: row.bucketEnd,
                runRef: undefined,
              })
          : undefined
      }
    />
  );
}

function useRankingActions() {
  const location = useRuntimeUsageLocation();
  const label = useUsageAgentLabel();
  return {
    ...location,
    agentLabel: label,
    onAgent: (row: UsageBucket) =>
      row.dimension &&
      location.changeFilters({
        view: "runsTab",
        agent: row.dimension,
        agentVersion: row.version || undefined,
        runRef: undefined,
      }),
  };
}

function TopAgents({ data }: ComponentRendererProps) {
  const { agentLabel, onAgent, changeFilters } = useRankingActions();
  return (
    <UsageTopAgents
      ranking={useBoundResult<AiUsageBreakdownOutput>(data)}
      agentLabel={agentLabel}
      onAgent={onAgent}
      onRankings={() => changeFilters({ view: "rankings" })}
    />
  );
}

function Distribution({ data }: ComponentRendererProps) {
  const { distribution, update, changeFilters, can, origin } =
    useRuntimeUsageLocation();
  return (
    <UsageDistribution
      distribution={distribution}
      distributionQuery={useBoundResult<AiUsageBreakdownOutput>(data)}
      onDistribution={(value) => update({ distribution: value })}
      onDistributionRow={
        can("list")
          ? (row) =>
              changeFilters({
                view: "requestsTab",
                [distribution]: row.dimension,
              })
          : undefined
      }
      origin={origin}
    />
  );
}

function Rankings({ data }: ComponentRendererProps) {
  const { format, percent, agentLabel, onAgent } = useRankingActions();
  return (
    <UsageRankings
      ranking={useBoundResult<AiUsageBreakdownOutput>(data)}
      format={format}
      percent={(value) => percent.format(value)}
      agentLabel={agentLabel}
      onAgent={onAgent}
    />
  );
}

function Runs({ data }: ComponentRendererProps) {
  const {
    page,
    update,
    changeFilters,
    can,
    format,
    formatTime,
    origin,
    status,
  } = useRuntimeUsageLocation();
  return (
    <UsageRuns
      runs={useBoundResult<AiUsageBreakdownOutput>(data)}
      page={page}
      onPage={(value) => update({ runPage: value ? String(value) : undefined })}
      format={format}
      formatTime={formatTime}
      origin={origin}
      status={status}
      onRun={
        can("list")
          ? (row) =>
              changeFilters({ view: "requestsTab", runRef: row.dimension })
          : undefined
      }
    />
  );
}

function Requests({ data }: ComponentRendererProps) {
  const { base, sort, cursors, update, setCursors, format, formatTime, input } =
    useRuntimeUsageLocation();
  const supportsFilter =
    useContext(BindingScope)._requests?.providerInput?.unverifiedOnly !==
    undefined;
  return (
    <UsageRequestList
      key={JSON.stringify([base, input.unverifiedOnly])}
      unverifiedOnly={supportsFilter && input.unverifiedOnly}
      setUnverifiedOnly={
        supportsFilter
          ? (checked) =>
              update({
                unverifiedOnly: checked ? "true" : undefined,
                requestCursors: undefined,
              })
          : undefined
      }
      base={base}
      list={useBoundResult<AiUsageListOutput>(data)}
      sort={sort}
      cursors={cursors}
      setSort={(value) =>
        update({ requestSort: value, requestCursors: undefined })
      }
      setCursors={setCursors}
      format={format}
      formatTime={formatTime}
    />
  );
}

function Section({
  label,
  children,
  preview,
  refreshing,
}: {
  label: string;
  children: ReactNode;
  preview: boolean;
  refreshing?: boolean;
}) {
  const { t } = useTranslation("ai");
  const { input } = useRuntimeUsageLocation();
  const dataRef = useContext(ComponentDataRef);
  const binding = useContext(BindingScope)[dataRef ?? ""];
  if (preview)
    return (
      <UsageCard titleKey={`ai:usage.${label}`}>
        {t("runtime:design.preview")}
      </UsageCard>
    );
  if (refreshing || !binding?.matchesLocalData?.({ _usageInput: input }))
    return <p role="status">{t("usage.loading")}</p>;
  return children;
}

export function registerUsageSections(registry: ComponentRegistry) {
  registry.register("ai-usage-filters", "1.0", RuntimeUsageFilters);
  const sections = [
    ["metrics", "overview", Metrics],
    ["trend", "trend", Trend],
    ["top-agents", "rankings", TopAgents],
    ["distribution", "byOrigin", Distribution],
    ["rankings", "rankings", Rankings],
    ["runs", "runsTab", Runs],
    ["requests", "requestsTab", Requests],
  ] as const;
  for (const [kind, label, Component] of sections) {
    registry.register(`ai-usage-${kind}`, "1.0", (props) => (
      <Section
        label={label}
        preview={props.readOnly}
        refreshing={props.dataRefreshing}
      >
        <Component {...props} />
      </Section>
    ));
  }
}
