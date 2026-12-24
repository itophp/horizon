import type { UsageResult } from "./usage-result";
import { ChevronRight } from "lucide-react";
import { useTranslation } from "react-i18next";
import type {
  AiUsageBreakdownOutput,
  AiUsageSeriesOutput,
  AiUsageSummaryOutput,
} from "@/api/generated/capability-ai-config";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { RuntimeMetric } from "@/features/application-runtime/protocol/dashboard-components";
import {
  UsageChart,
  usageMeasures,
  type UsageBucket,
  type UsageMeasure,
} from "./charts";
import { usageRateFormat } from "./cache-usage";
import {
  AgentNameRetry,
  QueryState,
  SelectField,
  UsageCard,
  usageLabel,
} from "./controls";

type OverviewProps = {
  summary?: AiUsageSummaryOutput;
  trend: UsageResult<AiUsageSeriesOutput>;
  ranking: UsageResult<AiUsageBreakdownOutput>;
  distribution: string;
  distributionQuery: UsageResult<AiUsageBreakdownOutput>;
  canSeeTrend: boolean;
  canSeeBreakdown: boolean;
  coverage?: number;
  change?: number;
  format: (value: number) => string;
  percent: (value: number) => string;
  bucketLabel: (row: UsageBucket) => string;
  measure: UsageMeasure;
  onMeasure: (value: string) => void;
  onBucket?: (row: UsageBucket) => void;
  agentLabel: (row: UsageBucket) => string;
  onAgent: (row: UsageBucket) => void;
  onRankings: () => void;
  onDistribution: (value: string) => void;
  onDistributionRow?: (row: UsageBucket) => void;
  origin: (value: string) => string;
};

export function UsageMetrics({
  summary,
  coverage,
  change,
  format,
  percent,
}: Pick<
  OverviewProps,
  "summary" | "coverage" | "change" | "format" | "percent"
>) {
  const { t, i18n } = useTranslation("ai");
  const text = (label: string) => t("usage." + label);
  const totals = summary?.current;
  const unknown = text("unknown");
  const coverageFormat = usageRateFormat(i18n.resolvedLanguage);
  const metrics = totals
    ? [
        {
          label: "total",
          value: totals.measured ? format(totals.totalTokens) : unknown,
          detail:
            change === undefined
              ? undefined
              : t("usage.compare", { change: percent(change) }),
        },
        {
          label: "input",
          value: totals.inputMeasured ? format(totals.inputTokens) : unknown,
        },
        {
          label: "output",
          value: totals.outputMeasured ? format(totals.outputTokens) : unknown,
        },
        { label: "runs", value: format(totals.runs) },
        { label: "requests", value: format(totals.requests) },
        {
          label: "coverage",
          value:
            coverage === undefined ? unknown : coverageFormat.format(coverage),
          detail: t("usage.coverageDetail", {
            reported: format(totals.reported),
            requests: format(totals.requests),
          }),
        },
      ]
    : [];
  return (
    <div className="grid min-w-0 gap-4">
      {metrics.length > 0 && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
          {metrics.map(({ label, value, detail }) => (
            <UsageCard key={label}>
              <RuntimeMetric
                title={text(label)}
                value={value}
                detail={detail}
              />
            </UsageCard>
          ))}
        </div>
      )}
      {totals && (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <UsageCard>
            <RuntimeMetric
              title={text("cached")}
              value={
                totals.cachedTokens === undefined
                  ? unknown
                  : format(totals.cachedTokens)
              }
            />
          </UsageCard>
          <UsageCard>
            <RuntimeMetric
              title={text("uncached")}
              value={
                totals.uncachedTokens === undefined
                  ? unknown
                  : format(totals.uncachedTokens)
              }
            />
          </UsageCard>
          <UsageCard>
            <RuntimeMetric
              title={text("cacheRate")}
              value={
                totals.cacheRate === undefined
                  ? unknown
                  : coverageFormat.format(totals.cacheRate)
              }
              detail={
                totals.cacheMeasuredRequests === undefined
                  ? undefined
                  : t("usage.cacheCoverageDetail", {
                      measured: format(totals.cacheMeasuredRequests),
                      requests: format(totals.requests),
                    })
              }
            />
          </UsageCard>
        </div>
      )}
      {!!summary?.legacy?.runs && (
        <Alert>
          <AlertDescription>
            <strong>{text("historical")}</strong>
            <p>
              {t("usage.historicalDescription", {
                runs: format(summary.legacy.runs),
                input: format(summary.legacy.inputTokens),
                output: format(summary.legacy.outputTokens),
              })}
            </p>
          </AlertDescription>
        </Alert>
      )}
    </div>
  );
}

export function UsageTrend({
  summary,
  trend,
  bucketLabel,
  measure,
  onMeasure,
  onBucket,
}: Pick<
  OverviewProps,
  "summary" | "trend" | "bucketLabel" | "measure" | "onMeasure" | "onBucket"
>) {
  const { t } = useTranslation("ai");
  const text = (label: string) => t("usage." + label);
  const requests = summary?.current?.requests;
  return (
    <UsageCard titleKey="ai:usage.trend">
      <div className="flex justify-end">
        <SelectField
          label={text("measure")}
          value={measure}
          options={usageMeasures.map((value) => ({
            value,
            label: text(value === "tokens" ? "total" : value),
          }))}
          onChange={onMeasure}
        />
      </div>
      <QueryState
        loading={trend.isLoading}
        error={trend.isError}
        empty={trend.isSuccess && !requests}
        retry={() => void trend.refetch()}
      />
      {trend.data && !!requests && (
        <>
          {onBucket && (
            <p className="text-xs text-muted-foreground">{text("drillHint")}</p>
          )}
          <UsageChart
            rows={trend.data.items}
            label={bucketLabel}
            titleKey="ai:usage.trend"
            measure={measure}
            onSelect={onBucket}
          />
        </>
      )}
    </UsageCard>
  );
}

export function UsageTopAgents({
  ranking,
  agentLabel,
  onAgent,
  onRankings,
}: Pick<OverviewProps, "ranking" | "agentLabel" | "onAgent" | "onRankings">) {
  const { t } = useTranslation("ai");
  const text = (label: string) => t("usage." + label);
  const rankingRows = ranking.data?.items ?? [];
  return (
    <UsageCard titleKey="ai:usage.rankings">
      <QueryState
        loading={ranking.isLoading}
        error={ranking.isError}
        empty={ranking.isSuccess && !rankingRows.length}
        retry={() => void ranking.refetch()}
      />
      {rankingRows.some((row) => row.agentNameStatus === "error") && (
        <AgentNameRetry retry={ranking.refetch} />
      )}
      {rankingRows.length > 0 && (
        <>
          <UsageChart
            rows={rankingRows.slice(0, 8)}
            label={agentLabel}
            titleKey="ai:usage.rankings"
            onSelect={onAgent}
            horizontal
          />
          <Button
            className="justify-self-start"
            variant="ghost"
            onClick={onRankings}
          >
            <ChevronRight aria-hidden />
            {text("rankings")}
          </Button>
        </>
      )}
    </UsageCard>
  );
}

export function UsageDistribution({
  distribution,
  distributionQuery,
  onDistribution,
  onDistributionRow,
  origin,
}: Pick<
  OverviewProps,
  | "distribution"
  | "distributionQuery"
  | "onDistribution"
  | "onDistributionRow"
  | "origin"
>) {
  const { t } = useTranslation("ai");
  const text = (label: string) => t("usage." + label);
  const distributionRows = distributionQuery.data?.items ?? [];
  const distributionTitle = distribution === "origin" ? "byOrigin" : "byModel";
  return (
    <UsageCard titleKey={usageLabel(distributionTitle)}>
      <div className="flex justify-end">
        <SelectField
          label={text("rankBy")}
          value={distribution}
          onChange={onDistribution}
          options={["origin", "model"].map((value) => ({
            value,
            label: text(value),
          }))}
        />
      </div>
      <QueryState
        loading={distributionQuery.isLoading}
        error={distributionQuery.isError}
        empty={distributionQuery.isSuccess && !distributionRows.length}
        retry={() => void distributionQuery.refetch()}
      />
      {distributionRows.length > 0 && (
        <UsageChart
          rows={distributionRows}
          label={(row) =>
            distribution === "origin" ? origin(row.dimension) : row.dimension
          }
          titleKey={usageLabel(distributionTitle)}
          onSelect={onDistributionRow}
          horizontal
        />
      )}
    </UsageCard>
  );
}

export function UsageOverview(props: OverviewProps) {
  return (
    <div className="grid min-w-0 gap-4">
      <UsageMetrics {...props} />
      {(props.canSeeTrend || props.canSeeBreakdown) && (
        <div
          className={
            props.canSeeTrend && props.canSeeBreakdown
              ? "grid min-w-0 gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]"
              : "grid min-w-0"
          }
        >
          {props.canSeeTrend && <UsageTrend {...props} />}
          {props.canSeeBreakdown && <UsageTopAgents {...props} />}
        </div>
      )}
      {props.canSeeBreakdown && <UsageDistribution {...props} />}
    </div>
  );
}
