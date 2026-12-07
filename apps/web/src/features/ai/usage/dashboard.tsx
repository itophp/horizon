import { useEffect, useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import type { AiUsageExportOutput } from "@/api/generated/capability-ai-config";
import { ApiError } from "@/api/client/request";
import {
  RuntimeTabs,
  TabsContent,
} from "@/features/application-runtime/protocol/runtime-tabs";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { downloadContent } from "@/features/governance/shared";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";
import { type UsageBucket } from "./charts";
import { QueryState } from "./controls";
import { useUsageAgentLabel } from "./agent-names";
import { UsageRequests } from "./requests";
import { UsageFilters } from "./dashboard-filters";
import { UsageOverview } from "./overview";
import { UsageRankings, UsageRuns } from "./breakdowns";
import { useUsageQueries } from "./dashboard-queries";
import { tabs } from "./dashboard-state";
import { useUsageLocation } from "./usage-location";

export function AIUsageDashboard({ readOnly }: ComponentRendererProps) {
  return readOnly ? null : <UsageDashboard />;
}

function UsageDashboard() {
  const { t } = useTranslation("ai");
  const session = useSession();
  const {
    base,
    params,
    setParams,
    today,
    period,
    from,
    to,
    tab,
    grainSelection,
    grain,
    measure,
    format,
    percent,
    text,
    status,
    origin,
    formatTime,
    can,
    update,
    bucketLabel,
  } = useUsageLocation();
  const [notice, setNotice] = useState<string>();
  const key = useAiKey(
    "usage",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const contextKey = JSON.stringify(key);
  const exportRequest = useRef<AbortController>(null);
  useEffect(() => {
    const controller = new AbortController();
    exportRequest.current = controller;
    return () => controller.abort();
  }, [contextKey]);
  function selectBucket(item: UsageBucket) {
    update({
      view: "requestsTab",
      bucketFrom: item.bucketStart,
      bucketTo: item.bucketEnd,
      runRef: undefined,
    });
  }
  const queries = useUsageQueries(key, base, grain, tab, can);
  const {
    summary,
    trend,
    ranking,
    distribution,
    distributionQuery,
    setDistribution,
    runs,
    currentRunPage,
    baseKey,
    setRunPage,
  } = queries;
  const agentLabel = useUsageAgentLabel(
    can("options") || can("breakdown") || can("list"),
  );
  const rankLabel = (row: UsageBucket) => agentLabel(row.dimension);
  const download = useMutation({
    mutationFn: async (signal: AbortSignal) =>
      (await runtimeRead(
        "ai.usage.export",
        base,
        signal,
      )) as AiUsageExportOutput,
    onSuccess: (result, signal) => {
      if (signal.aborted) return;
      downloadContent(
        `agent-usage-${today}.csv`,
        "\ufeff" + result.csv,
        "text/csv;charset=utf-8",
      );
      setNotice(t("usage.exported", { rows: format(result.rows) }));
    },
    onError: (error, signal) => {
      if (signal.aborted) return;
      setNotice(
        text(
          error instanceof ApiError &&
            error.code === "ai_usage_export_too_large"
            ? "exportLimit"
            : "exportError",
        ),
      );
    },
  });
  const totals = summary.data?.current;
  const previous = summary.data?.previous;
  const coverage = totals?.requests
    ? totals.reported / totals.requests
    : undefined;
  const change =
    totals && previous?.totalTokens
      ? (totals.totalTokens - previous.totalTokens) / previous.totalTokens
      : undefined;
  const selectAgent = (row: UsageBucket) =>
    update({
      view: "runsTab",
      agent: row.dimension,
      agentVersion: row.version || undefined,
      runRef: undefined,
    });
  const downloadClick = () => {
    const signal = exportRequest.current?.signal;
    if (!signal || signal.aborted) return;
    setNotice(undefined);
    download.mutate(signal);
  };

  return (
    <div className="grid min-w-0 gap-4">
      <UsageFilters
        base={base}
        period={period}
        grain={grainSelection}
        from={from}
        to={to}
        text={text}
        status={status}
        canSelectWorkspace={summary.data?.workspaceAvailable === true}
        lastAt={totals?.lastAt}
        formatTime={formatTime}
        canReset={[...params.keys()].length > 0}
        reset={() => setParams({})}
        update={update}
        exportAction={
          can("export")
            ? {
                disabled: download.isPending || !totals?.requests,
                run: downloadClick,
              }
            : undefined
        }
        notice={notice}
      />
      <QueryState
        loading={summary.isLoading}
        error={summary.isError}
        retry={() => void summary.refetch()}
      />
      <RuntimeTabs
        value={tab}
        label={text("title")}
        tabs={tabs.map((id) => ({ id, label: text(id) }))}
        onValueChange={(value) =>
          update({
            view: value,
            bucketFrom: undefined,
            bucketTo: undefined,
            runRef: undefined,
          })
        }
      >
        <TabsContent value="overview">
          <UsageOverview
            summary={summary.data}
            trend={trend}
            ranking={ranking}
            distribution={distribution}
            distributionQuery={distributionQuery}
            canSeeTrend={can("series")}
            canSeeBreakdown={can("breakdown")}
            coverage={coverage}
            change={change}
            format={format}
            percent={(value) => percent.format(value)}
            bucketLabel={bucketLabel}
            measure={measure}
            onMeasure={(value) => update({ measure: value })}
            onBucket={can("list") ? selectBucket : undefined}
            onAgent={selectAgent}
            onRankings={() => update({ view: "rankings" })}
            onDistribution={setDistribution}
            onDistributionRow={
              can("list")
                ? (row) =>
                    update({
                      view: "requestsTab",
                      [distribution]: row.dimension,
                    })
                : undefined
            }
            agentLabel={rankLabel}
            origin={origin}
          />
        </TabsContent>
        <TabsContent value="rankings">
          {can("breakdown") && (
            <UsageRankings
              ranking={ranking}
              format={format}
              percent={(value) => percent.format(value)}
              onAgent={selectAgent}
              agentLabel={rankLabel}
            />
          )}
        </TabsContent>
        <TabsContent value="runsTab">
          {can("breakdown") && (
            <UsageRuns
              runs={runs}
              page={currentRunPage}
              onPage={setRunPage}
              format={format}
              formatTime={formatTime}
              origin={origin}
              status={status}
              onRun={
                can("list")
                  ? (row) =>
                      update({ view: "requestsTab", runRef: row.dimension })
                  : undefined
              }
              agentLabel={agentLabel}
            />
          )}
        </TabsContent>
        <TabsContent value="requestsTab">
          {can("list") && (
            <UsageRequests
              key={baseKey}
              base={base}
              formatTime={formatTime}
              format={format}
              agentLabel={agentLabel}
            />
          )}
        </TabsContent>
      </RuntimeTabs>
    </div>
  );
}
