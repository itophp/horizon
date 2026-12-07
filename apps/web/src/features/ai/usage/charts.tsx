import type { AiUsageSeriesOutput } from "@/api/generated/capability-ai-config";
import { RuntimeChart } from "@/features/application-runtime/protocol/shadcn-chart";
import { usageLabel } from "./controls";

export type UsageBucket = AiUsageSeriesOutput["items"][number];
export const usageMeasures = [
  "tokens",
  "requests",
  "runs",
  "cacheSplit",
  "cacheRate",
] as const;
export type UsageMeasure = (typeof usageMeasures)[number];

export function UsageChart({
  rows,
  label,
  titleKey,
  onSelect,
  measure = "tokens",
  horizontal = false,
}: {
  rows: UsageBucket[];
  label: (item: UsageBucket) => string;
  titleKey: string;
  onSelect?: (item: UsageBucket) => void;
  measure?: UsageMeasure;
  horizontal?: boolean;
}) {
  const tokens = measure === "tokens";
  const stackedTokens = tokens && !horizontal;
  const cacheSplit = measure === "cacheSplit";
  const cacheRate = measure === "cacheRate";
  const data = rows.map((row) => ({
    label: label(row),
    requests: row.requests,
    runs: row.runs,
    totalTokens: row.requests && !row.measured ? null : row.totalTokens,
    inputTokens: row.requests && !row.inputMeasured ? null : row.inputTokens,
    outputTokens: row.requests && !row.outputMeasured ? null : row.outputTokens,
    cachedTokens: row.cachedTokens,
    uncachedTokens: row.uncachedTokens,
    cacheRate: row.cacheRate,
    otherTokens: Math.max(
      0,
      row.totalTokens - row.inputTokens - row.outputTokens,
    ),
  }));
  const series = stackedTokens
    ? [
        { field: "inputTokens", labelKey: usageLabel("input") },
        { field: "outputTokens", labelKey: usageLabel("output") },
        ...(data.some((row) => row.otherTokens > 0)
          ? [{ field: "otherTokens", labelKey: usageLabel("otherTokens") }]
          : []),
      ]
    : cacheSplit
      ? [
          { field: "cachedTokens", labelKey: usageLabel("cached") },
          { field: "uncachedTokens", labelKey: usageLabel("uncached") },
        ]
      : [
          {
            field: tokens ? "totalTokens" : measure,
            labelKey: usageLabel(tokens ? "total" : measure),
          },
        ];
  return (
    <RuntimeChart
      props={{
        labelKey: titleKey,
        variant: "bar",
        series,
        stacked: stackedTokens || cacheSplit,
      }}
      data={data}
      horizontal={horizontal}
      unknownLabelKey={usageLabel("unknown")}
      numberFormatOptions={
        cacheRate ? { style: "percent", maximumFractionDigits: 1 } : undefined
      }
      valueDomain={cacheRate ? [0, 1] : undefined}
      tableTotal={
        stackedTokens
          ? { field: "totalTokens", labelKey: usageLabel("total") }
          : undefined
      }
      readOnly={false}
      emit={() => undefined}
      onSelectRow={onSelect && ((index) => onSelect(rows[index]))}
    />
  );
}
