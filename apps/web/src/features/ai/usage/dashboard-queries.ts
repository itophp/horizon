import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type {
  AiUsageSummaryOutput,
  AiUsageSeriesOutput,
  AiUsageBreakdownOutput,
} from "@/api/generated/capability-ai-config";
import { runtimeRead } from "@/lib/capabilities";
import { pageSize, type Grain, type Range } from "./dashboard-state";

export function useUsageQueries(
  key: readonly unknown[],
  base: Range,
  grain: Grain,
  tab: string,
  can: (action: string) => boolean,
) {
  const summary = useQuery({
    queryKey: [...key, "summary", base],
    enabled: can("summary"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.summary",
        base,
        signal,
      )) as AiUsageSummaryOutput,
  });
  const trend = useQuery({
    queryKey: [...key, "series", base, grain],
    enabled: tab === "overview" && can("series"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.series",
        { ...base, grain },
        signal,
      )) as AiUsageSeriesOutput,
  });
  const ranking = useQuery({
    queryKey: [...key, "rank", base],
    enabled: (tab === "rankings" || tab === "overview") && can("breakdown"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.breakdown",
        { ...base, group: "agent", limit: 50 },
        signal,
      )) as AiUsageBreakdownOutput,
  });
  const [distribution, setDistribution] = useState("origin");
  const distributionQuery = useQuery({
    queryKey: [...key, "distribution", base, distribution],
    enabled: tab === "overview" && can("breakdown"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.breakdown",
        { ...base, group: distribution, limit: 50 },
        signal,
      )) as AiUsageBreakdownOutput,
  });
  const [runPage, setRunPage] = useState<{ key: string; page: number }>({
    key: "",
    page: 0,
  });
  const baseKey = JSON.stringify(base);
  const currentRunPage = runPage.key === baseKey ? runPage.page : 0;
  const runs = useQuery({
    queryKey: [...key, "runs", base, currentRunPage],
    enabled: tab === "runsTab" && can("breakdown"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.breakdown",
        {
          ...base,
          group: "run",
          limit: pageSize,
          offset: currentRunPage * pageSize,
        },
        signal,
      )) as AiUsageBreakdownOutput,
  });

  return {
    summary,
    trend,
    ranking,
    distribution,
    distributionQuery,
    setDistribution,
    runs,
    currentRunPage,
    baseKey,
    setRunPage: (page: number) => setRunPage({ key: baseKey, page }),
  };
}
