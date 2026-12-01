import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  ArrowDownToLine,
  ChevronRight,
  Filter,
  RotateCcw,
  X,
} from "lucide-react";
import { useSearchParams } from "react-router";
import type {
  AiUsageSummaryInput,
  AiUsageSummaryOutput,
  AiUsageSeriesOutput,
  AiUsageBreakdownOutput,
  AiUsageExportOutput,
} from "@/api/generated/capability-ai-config";
import { ApiError } from "@/api/client/request";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeSelectOption } from "@/components/ui/native-select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { downloadContent } from "@/features/governance/shared";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { useAiKey } from "../shared";
import { UsageChart, type UsageBucket } from "./charts";
import { UsageFilter } from "./filter";
import { Pager, QueryState, SelectField } from "./controls";
import { UsageRequests } from "./requests";

const grains = ["hour", "day", "week", "month"] as const;
const periods = [
  "today",
  "yesterday",
  "last7",
  "last30",
  "thisWeek",
  "thisMonth",
  "custom",
] as const;
const tabs = ["overview", "rankings", "runsTab", "requestsTab"] as const;
const requestStates = [
  "running",
  "succeeded",
  "failed",
  "cancelled",
  "incomplete",
] as const;
const usageStates = ["reported", "partial", "unknown"] as const;
const pageSize = 30;
type Grain = (typeof grains)[number];
type Range = AiUsageSummaryInput;
type Patch = Record<string, string | undefined>;

function isoDay(date: Date, zone: string) {
  const parts = new Intl.DateTimeFormat("en", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: zone,
  }).formatToParts(date);
  const field = (key: string) => parts.find((part) => part.type === key)?.value;
  return `${field("year")}-${field("month")}-${field("day")}`;
}

function shiftDay(day: string, days: number) {
  const date = new Date(day + "T00:00:00Z");
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

function dateOnly(value: string) {
  return (
    /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    Number.isFinite(Date.parse(value)) &&
    new Date(value).toISOString().slice(0, 10) === value
  );
}

function dateRange(period: (typeof periods)[number], today: string) {
  const tomorrow = shiftDay(today, 1);
  switch (period) {
    case "today":
      return { from: today, to: tomorrow };
    case "yesterday":
      return { from: shiftDay(today, -1), to: today };
    case "last30":
      return { from: shiftDay(today, -29), to: tomorrow };
    case "thisWeek": {
      const weekday = new Date(today).getUTCDay();
      return { from: shiftDay(today, -((weekday + 6) % 7)), to: tomorrow };
    }
    case "thisMonth":
      return { from: today.slice(0, 8) + "01", to: tomorrow };
    default:
      return { from: shiftDay(today, -6), to: tomorrow };
  }
}

function positiveId(value: string | null) {
  const id = Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : undefined;
}
function safeZone(candidate: string) {
  try {
    return new Intl.DateTimeFormat("en", {
      timeZone: candidate,
    }).resolvedOptions().timeZone;
  } catch {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  }
}

function readableParameter(value: string | null) {
  return value && Number.isFinite(Date.parse(value)) ? value : undefined;
}

export function AIUsageDashboard({ readOnly }: ComponentRendererProps) {
  return readOnly ? null : <UsageDashboard />;
}

function UsageDashboard() {
  const { t, i18n } = useTranslation("ai");
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const [advanced, setAdvanced] = useState(false);
  const [dateError, setDateError] = useState(false);
  const [notice, setNotice] = useState<string>();
  const zone = safeZone(
    params.get("zone") || Intl.DateTimeFormat().resolvedOptions().timeZone,
  );
  const today = isoDay(new Date(), zone);
  const period =
    periods.find((item) => item === params.get("range")) ?? "last7";
  const dates = dateRange(period, today);
  const from = readableParameter(params.get("from")) ?? dates.from;
  const to = readableParameter(params.get("to")) ?? dates.to;
  const tab = tabs.find((item) => item === params.get("view")) ?? "overview";
  const grainSelection =
    grains.find((item) => item === params.get("grain")) ?? "auto";
  const span = (Date.parse(to) - Date.parse(from)) / 86_400_000;
  const grain: Grain =
    grainSelection === "auto"
      ? span <= 2
        ? "hour"
        : span <= 100
          ? "day"
          : span <= 350
            ? "week"
            : "month"
      : grainSelection;
  const measure =
    params.get("measure") === "runs"
      ? "runs"
      : params.get("measure") === "requests"
        ? "requests"
        : "tokens";
  const rankBy = params.get("rankBy") === "version" ? "version" : "agent";
  const state = requestStates.find((item) => item === params.get("status"));
  const usageState = usageStates.find(
    (item) => item === params.get("usageStatus"),
  );
  const runRef = params.get("runRef") || undefined;
  const bucketFrom = readableParameter(params.get("bucketFrom"));
  const bucketTo = readableParameter(params.get("bucketTo"));
  const base: Range = {
    from: bucketFrom ?? from,
    to: bucketTo ?? to,
    zone,
    scope: params.get("scope") === "workspace" ? "workspace" : "own",
    agent: params.get("agent") || undefined,
    agentVersion: params.get("agentVersion") || undefined,
    origin: params.get("origin") || undefined,
    model: params.get("model") || undefined,
    provider: params.get("provider") || undefined,
    scene: params.get("scene") || undefined,
    status: state,
    usageStatus: usageState,
    runRef,
    accountId: positiveId(params.get("accountId")),
    departmentId: positiveId(params.get("departmentId")),
    organizationId: positiveId(params.get("organizationId")),
    agentOnly: params.get("calls") !== "all",
  };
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
  const number = new Intl.NumberFormat(i18n.resolvedLanguage);
  const percent = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: "percent",
    maximumFractionDigits: 1,
    signDisplay: "exceptZero",
  });
  const date = new Intl.DateTimeFormat(i18n.resolvedLanguage, {
    timeZone: zone,
    dateStyle: "short",
    timeStyle: "medium",
  });
  const bucketDate = new Intl.DateTimeFormat(
    i18n.resolvedLanguage,
    grain === "hour"
      ? {
          timeZone: zone,
          month: "numeric",
          day: "numeric",
          hour: "2-digit",
          minute: "2-digit",
          timeZoneName: "short",
        }
      : grain === "month"
        ? { timeZone: zone, year: "numeric", month: "short" }
        : { timeZone: zone, month: "short", day: "numeric" },
  );
  const format = (value: number) => number.format(value);
  const text = (label: string) => t(`usage.${label}`);
  const origin = (value: string) =>
    value
      ? t(`usage.origins.${value}`, { defaultValue: value })
      : text("unknown");
  const status = (value: string) =>
    t(`usage.statuses.${value}`, { defaultValue: value });
  const formatTime = (value: string) => date.format(new Date(value));
  const can = (action: string) =>
    session.permissions.includes(`ai.usage.${action}`);
  function update(patch: Patch) {
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      for (const [name, value] of Object.entries(patch)) {
        if (value) next.set(name, value);
        else next.delete(name);
      }
      return next;
    });
  }
  function selectBucket(item: UsageBucket) {
    update({
      view: "requestsTab",
      bucketFrom: item.bucketStart,
      bucketTo: item.bucketEnd,
      runRef: undefined,
    });
  }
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
    queryKey: [...key, "rank", base, rankBy],
    enabled: (tab === "rankings" || tab === "overview") && can("breakdown"),
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.breakdown",
        { ...base, group: tab === "overview" ? "agent" : rankBy, limit: 50 },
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
  const countMetric = measure === "tokens" ? "total" : measure;
  const rankingRows = ranking.data?.items ?? [];
  const bucketLabel = (row: UsageBucket) =>
    bucketDate.format(new Date(row.bucket));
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
      <Card render={<section />}>
        <CardContent className="grid gap-4">
          <div className="flex flex-wrap items-end gap-3">
            <SelectField
              label={text("range")}
              value={period}
              onChange={(value) => {
                const next = periods.find((item) => item === value) ?? "last7";
                update({
                  range: next,
                  from: undefined,
                  to: undefined,
                  bucketFrom: undefined,
                  bucketTo: undefined,
                  runRef: undefined,
                });
              }}
            >
              {periods.map((item) => (
                <NativeSelectOption key={item} value={item}>
                  {text(item)}
                </NativeSelectOption>
              ))}
            </SelectField>
            <SelectField
              label={text("grain")}
              value={grainSelection}
              onChange={(value) =>
                update({ grain: value === "auto" ? undefined : value })
              }
            >
              {["auto", ...grains].map((item) => (
                <NativeSelectOption key={item} value={item}>
                  {text(item)}
                </NativeSelectOption>
              ))}
            </SelectField>
            <UsageFilter
              field="agent"
              label={text("agent")}
              base={base}
              value={base.agent ?? ""}
              onChange={(value) =>
                update({
                  agent: value,
                  agentVersion: undefined,
                  runRef: undefined,
                })
              }
            />
            {(summary.data?.workspaceAvailable ||
              base.scope === "workspace") && (
              <SelectField
                label={text("scope")}
                value={base.scope ?? "own"}
                onChange={(value) =>
                  update({
                    scope: value,
                    agent: undefined,
                    agentVersion: undefined,
                    runRef: undefined,
                  })
                }
              >
                <NativeSelectOption value="own">
                  {text("own")}
                </NativeSelectOption>
                <NativeSelectOption value="workspace">
                  {text("workspace")}
                </NativeSelectOption>
              </SelectField>
            )}
            <Button
              variant="outline"
              aria-expanded={advanced}
              onClick={() => setAdvanced(!advanced)}
            >
              <Filter aria-hidden />
              {text("advanced")}
            </Button>
            {Array.from(params.keys()).length > 0 && (
              <Button
                variant="ghost"
                onClick={() => {
                  setParams({});
                  setDateError(false);
                }}
              >
                <RotateCcw aria-hidden />
                {text("reset")}
              </Button>
            )}
            {can("export") && (
              <Button
                className="md:ml-auto"
                variant="outline"
                disabled={download.isPending || !totals?.requests}
                onClick={downloadClick}
              >
                <ArrowDownToLine aria-hidden />
                {text("export")}
              </Button>
            )}
          </div>
          {period === "custom" && (
            <form
              key={from + to}
              className="flex flex-wrap items-end gap-3"
              onSubmit={(event) => {
                event.preventDefault();
                const data = new FormData(event.currentTarget);
                const start = String(data.get("from") ?? "");
                const end = String(data.get("to") ?? "");
                if (!dateOnly(start) || !dateOnly(end) || end < start) {
                  setDateError(true);
                  return;
                }
                setDateError(false);
                update({
                  from: start,
                  to: shiftDay(end, 1),
                  bucketFrom: undefined,
                  bucketTo: undefined,
                  runRef: undefined,
                });
              }}
            >
              <Label className="grid gap-2">
                {text("from")}
                <Input
                  name="from"
                  type="date"
                  defaultValue={from.slice(0, 10)}
                  required
                />
              </Label>
              <Label className="grid gap-2">
                {text("to")}
                <Input
                  name="to"
                  type="date"
                  defaultValue={shiftDay(to.slice(0, 10), -1)}
                  required
                />
              </Label>
              <Button type="submit">
                <Filter aria-hidden />
                {text("apply")}
              </Button>
              {dateError && (
                <p role="alert" className="text-destructive">
                  {text("dateError")}
                </p>
              )}
            </form>
          )}
          {advanced && (
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              {(
                ["version", "origin", "provider", "model", "scene"] as const
              ).map((field) => {
                const filter = field === "version" ? "agentVersion" : field;
                return (
                  <UsageFilter
                    key={field}
                    field={field}
                    label={text(field)}
                    base={base}
                    value={base[filter] ?? ""}
                    onChange={(value) =>
                      update({ [filter]: value, runRef: undefined })
                    }
                  />
                );
              })}
              <SelectField
                label={text("status")}
                value={state ?? ""}
                onChange={(value) => update({ status: value })}
              >
                <NativeSelectOption value="">{text("all")}</NativeSelectOption>
                {requestStates.map((item) => (
                  <NativeSelectOption key={item} value={item}>
                    {status(item)}
                  </NativeSelectOption>
                ))}
              </SelectField>
              <SelectField
                label={text("usageStatus")}
                value={usageState ?? ""}
                onChange={(value) => update({ usageStatus: value })}
              >
                <NativeSelectOption value="">{text("all")}</NativeSelectOption>
                {usageStates.map((item) => (
                  <NativeSelectOption key={item} value={item}>
                    {status(item)}
                  </NativeSelectOption>
                ))}
              </SelectField>
              {base.scope === "workspace" &&
                (["organization", "department", "account"] as const).map(
                  (field) => {
                    const idField = `${field}Id` as const;
                    return (
                      <UsageFilter
                        key={field}
                        field={field}
                        label={text(field)}
                        base={base}
                        value={base[idField]?.toString() ?? ""}
                        onChange={(value) =>
                          update({ [idField]: value, runRef: undefined })
                        }
                      />
                    );
                  },
                )}
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={!base.agentOnly}
                  onCheckedChange={(checked) =>
                    update({ calls: checked ? "all" : undefined })
                  }
                />
                {text("allAI")}
              </label>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
            <span>
              {text("zone")} {zone}
            </span>
            {totals?.lastAt && (
              <span>
                {t("usage.updated", { date: formatTime(totals.lastAt) })}
              </span>
            )}
            {((bucketFrom && bucketTo) || runRef) && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() =>
                  update({
                    bucketFrom: undefined,
                    bucketTo: undefined,
                    runRef: undefined,
                  })
                }
              >
                <X aria-hidden />
                {runRef
                  ? text("runFilter")
                  : t("usage.bucketFilter", {
                      from: formatTime(bucketFrom!),
                      to: formatTime(bucketTo!),
                    })}
              </Button>
            )}
          </div>
          {notice && (
            <p role="status" className="text-sm">
              {notice}
            </p>
          )}
        </CardContent>
      </Card>

      <QueryState
        loading={summary.isLoading}
        error={summary.isError}
        retry={() => void summary.refetch()}
      />
      <Tabs
        value={tab}
        onValueChange={(value) => {
          if (typeof value === "string")
            update({
              view: value,
              bucketFrom: undefined,
              bucketTo: undefined,
              runRef: undefined,
            });
        }}
      >
        <TabsList className="max-w-full justify-start overflow-x-auto">
          {tabs.map((item) => (
            <TabsTrigger key={item} value={item}>
              {text(item)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview" className="grid gap-4">
          {totals && (
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
              {(
                [
                  [
                    "total",
                    totals.measured
                      ? format(totals.totalTokens)
                      : text("unknown"),
                    change === undefined
                      ? undefined
                      : t("usage.compare", { change: percent.format(change) }),
                  ],
                  [
                    "input",
                    totals.inputMeasured
                      ? format(totals.inputTokens)
                      : text("unknown"),
                  ],
                  [
                    "output",
                    totals.outputMeasured
                      ? format(totals.outputTokens)
                      : text("unknown"),
                  ],
                  ["runs", format(totals.runs)],
                  ["requests", format(totals.requests)],
                  [
                    "coverage",
                    "periodChange",
                    coverage === undefined
                      ? text("unknown")
                      : percent.format(coverage),
                    t("usage.coverageDetail", {
                      reported: format(totals.reported),
                      requests: format(totals.requests),
                    }),
                  ],
                ] as const
              ).map(([label, value, note]) => (
                <Card key={label}>
                  <CardHeader>
                    <h2 className="text-sm font-medium text-muted-foreground">
                      {text(label)}
                    </h2>
                  </CardHeader>
                  <CardContent>
                    <p className="text-xl font-semibold tabular-nums">
                      {value}
                    </p>
                    {note && (
                      <p className="text-xs text-muted-foreground">{note}</p>
                    )}
                  </CardContent>
                </Card>
              ))}
            </div>
          )}
          {!!summary.data?.legacy?.runs && (
            <Alert>
              <AlertDescription>
                <strong>{text("historical")}</strong>
                <p>
                  {t("usage.historicalDescription", {
                    runs: format(summary.data.legacy.runs),
                    input: format(summary.data.legacy.inputTokens),
                    output: format(summary.data.legacy.outputTokens),
                  })}
                </p>
              </AlertDescription>
            </Alert>
          )}
          <div className="grid min-w-0 gap-4 xl:grid-cols-[2fr_1fr]">
            <Card render={<section />} className="min-w-0">
              <CardHeader className="flex flex-wrap items-end justify-between gap-3">
                <h2 className="text-base font-semibold">{text("trend")}</h2>
                <SelectField
                  label={text("measure")}
                  value={measure}
                  onChange={(value) => update({ measure: value })}
                >
                  {["tokens", "requests", "runs"].map((item) => (
                    <NativeSelectOption key={item} value={item}>
                      {text(item === "tokens" ? "total" : item)}
                    </NativeSelectOption>
                  ))}
                </SelectField>
              </CardHeader>
              <CardContent>
                <QueryState
                  loading={trend.isLoading}
                  error={trend.isError}
                  empty={!totals?.requests && !!totals}
                  retry={() => void trend.refetch()}
                />
                {trend.data && !!totals?.requests && (
                  <UsageChart
                    rows={trend.data.items}
                    label={bucketLabel}
                    title={text("trend")}
                    inputLabel={text("input")}
                    outputLabel={text("output")}
                    countLabel={text(countMetric)}
                    otherLabel={text("otherTokens")}
                    unknownLabel={text("unknown")}
                    timeLabel={text("time")}
                    dataLabel={text("dataTable")}
                    chartDescription={text("drillHint")}
                    measure={measure}
                    onSelect={selectBucket}
                    format={format}
                  />
                )}
              </CardContent>
            </Card>
            <Card render={<section />} className="min-w-0">
              <CardHeader>
                <h2 className="text-base font-semibold">{text("rankings")}</h2>
              </CardHeader>
              <CardContent>
                <QueryState
                  loading={ranking.isLoading}
                  error={ranking.isError}
                  empty={ranking.isSuccess && !rankingRows.length}
                  retry={() => void ranking.refetch()}
                />
                <RankBars
                  rows={rankingRows.slice(0, 8)}
                  label={(row) => row.dimension}
                  format={format}
                  onSelect={selectAgent}
                />
                {!!rankingRows.length && (
                  <Button
                    variant="ghost"
                    onClick={() => update({ view: "rankings" })}
                  >
                    <ChevronRight aria-hidden />
                    {text("rankings")}
                  </Button>
                )}
              </CardContent>
            </Card>
          </div>
          <Card render={<section />}>
            <CardHeader className="flex flex-wrap items-end justify-between gap-3">
              <h2 className="text-base font-semibold">
                {text(distribution === "origin" ? "byOrigin" : "byModel")}
              </h2>
              <SelectField
                label={text("rankBy")}
                value={distribution}
                onChange={setDistribution}
              >
                <NativeSelectOption value="origin">
                  {text("origin")}
                </NativeSelectOption>
                <NativeSelectOption value="model">
                  {text("model")}
                </NativeSelectOption>
              </SelectField>
            </CardHeader>
            <CardContent>
              <QueryState
                loading={distributionQuery.isLoading}
                error={distributionQuery.isError}
                empty={
                  distributionQuery.isSuccess &&
                  !distributionQuery.data?.items.length
                }
                retry={() => void distributionQuery.refetch()}
              />
              <RankBars
                rows={distributionQuery.data?.items ?? []}
                label={(row) =>
                  distribution === "origin"
                    ? origin(row.dimension)
                    : row.dimension
                }
                format={format}
                onSelect={(row) =>
                  update({ view: "requestsTab", [distribution]: row.dimension })
                }
              />
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value="rankings">
          <Card render={<section />}>
            <CardHeader>
              <SelectField
                label={text("rankBy")}
                value={rankBy}
                onChange={(value) => update({ rankBy: value })}
              >
                <NativeSelectOption value="agent">
                  {text("agent")}
                </NativeSelectOption>
                <NativeSelectOption value="version">
                  {text("version")}
                </NativeSelectOption>
              </SelectField>
            </CardHeader>
            <CardContent>
              <QueryState
                loading={ranking.isLoading}
                error={ranking.isError}
                empty={ranking.isSuccess && !rankingRows.length}
                retry={() => void ranking.refetch()}
              />
              {!!rankingRows.length && (
                <Table>
                  <TableHeader>
                    <TableRow>
                      {[
                        "agent",
                        "runs",
                        "requests",
                        "input",
                        "output",
                        "total",
                        "mean",
                        "p95",
                        "failedTokens",
                        "coverage",
                      ].map((item) => (
                        <TableHead
                          key={item}
                          className={item === "agent" ? "" : "text-right"}
                        >
                          {text(item)}
                        </TableHead>
                      ))}
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rankingRows.map((row) => (
                      <TableRow key={row.dimension + "@" + row.version}>
                        <TableCell>
                          <Button
                            variant="link"
                            onClick={() => selectAgent(row)}
                          >
                            {row.dimension}
                            {row.version && " @" + row.version}
                          </Button>
                        </TableCell>
                        {[
                          row.runs,
                          row.requests,
                          row.inputTokens,
                          row.outputTokens,
                          row.totalTokens,
                          row.measuredRuns ? row.averageRunTokens : undefined,
                          row.measuredRuns ? row.p95RunTokens : undefined,
                          row.failedTokens,
                        ].map((value, index) => (
                          <TableCell
                            key={index}
                            className="text-right tabular-nums"
                          >
                            {value === undefined
                              ? text("unknown")
                              : format(value)}
                          </TableCell>
                        ))}
                        <TableCell className="text-right">
                          {row.requests
                            ? percent.format(row.reported / row.requests)
                            : text("unknown")}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {row.previousTotal
                            ? percent.format(
                                (row.totalTokens - row.previousTotal) /
                                  row.previousTotal,
                              )
                            : text("unknown")}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value="runsTab">
          <Card render={<section />}>
            <CardContent>
              <QueryState
                loading={runs.isLoading}
                error={runs.isError}
                empty={runs.isSuccess && !runs.data?.items.length}
                retry={() => void runs.refetch()}
              />
              {!!runs.data?.items.length && (
                <>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        {[
                          "firstAt",
                          "agent",
                          "origin",
                          "scene",
                          "runOutcome",
                          "requests",
                          "input",
                          "output",
                          "total",
                          "duration",
                          "usageStatus",
                        ].map((item) => (
                          <TableHead key={item}>{text(item)}</TableHead>
                        ))}
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {runs.data.items.map((row) => (
                        <TableRow key={row.dimension}>
                          <TableCell>
                            <Button
                              variant="link"
                              onClick={() =>
                                update({
                                  view: "requestsTab",
                                  runRef: row.dimension,
                                })
                              }
                            >
                              {row.firstAt
                                ? formatTime(row.firstAt)
                                : text("unknown")}
                            </Button>
                          </TableCell>
                          <TableCell>
                            {row.runAgent
                              ? row.runAgent +
                                (row.runVersion ? " @" + row.runVersion : "")
                              : text("unattributed")}
                          </TableCell>
                          <TableCell>{origin(row.runOrigin ?? "")}</TableCell>
                          <TableCell>
                            {row.runScene || text("unknown")}
                          </TableCell>
                          <TableCell>
                            {row.outcomes
                              ?.split(",")
                              .filter(Boolean)
                              .map(status)
                              .join(" · ") || text("unknown")}
                          </TableCell>
                          <TableCell className="tabular-nums">
                            {format(row.requests)}
                          </TableCell>
                          <TableCell>
                            {row.measured
                              ? format(row.inputTokens)
                              : text("unknown")}
                          </TableCell>
                          <TableCell>
                            {row.measured
                              ? format(row.outputTokens)
                              : text("unknown")}
                          </TableCell>
                          <TableCell>
                            {row.measured
                              ? format(row.totalTokens)
                              : text("unknown")}
                          </TableCell>
                          <TableCell>
                            {row.finishedAt && row.firstAt
                              ? t("usage.durationValue", {
                                  value: format(
                                    Date.parse(row.finishedAt) -
                                      Date.parse(row.firstAt),
                                  ),
                                })
                              : text("unknown")}
                          </TableCell>
                          <TableCell>
                            {status(
                              row.reported === row.requests
                                ? "reported"
                                : row.measured
                                  ? "partial"
                                  : "unknown",
                            )}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                  <Pager
                    page={currentRunPage}
                    next={runs.data.hasMore === true}
                    onPage={(page) => setRunPage({ key: baseKey, page })}
                  />
                </>
              )}
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value="requestsTab">
          {can("list") && (
            <UsageRequests
              key={baseKey}
              base={base}
              formatTime={formatTime}
              format={format}
            />
          )}
        </TabsContent>
      </Tabs>
    </div>
  );
}

function RankBars({
  rows,
  label,
  format,
  onSelect,
}: {
  rows: UsageBucket[];
  label: (row: UsageBucket) => string;
  format: (value: number) => string;
  onSelect: (row: UsageBucket) => void;
}) {
  const peak = Math.max(1, ...rows.map((row) => row.totalTokens));
  return (
    <ul className="grid gap-3">
      {rows.map((row) => (
        <li key={row.dimension + "@" + row.version}>
          <Button
            variant="ghost"
            className="grid h-auto w-full justify-stretch gap-1 rounded-sm p-1 text-left outline-offset-4"
            onClick={() => onSelect(row)}
          >
            <span className="flex min-w-0 justify-between gap-2 text-sm">
              <span className="truncate" title={label(row)}>
                {label(row)}
              </span>
              <span className="tabular-nums">{format(row.totalTokens)}</span>
            </span>
            <span
              className="h-1.5 overflow-hidden rounded-full bg-muted"
              aria-hidden
            >
              <span
                className="block h-full rounded-full bg-primary"
                style={{ width: `${(row.totalTokens / peak) * 100}%` }}
              />
            </span>
          </Button>
        </li>
      ))}
    </ul>
  );
}
