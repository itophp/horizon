import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { useSession } from "@/features/identity/auth";
import { usageMeasures } from "./charts";
import {
  grains,
  periods,
  tabs,
  requestStates,
  usageStates,
  isoDay,
  dateRange,
  positiveId,
  safeZone,
  readableParameter,
  type Grain,
  type Range,
  type Patch,
} from "./dashboard-state";

export function useUsageLocation() {
  const { t, i18n } = useTranslation("ai");
  const session = useSession();
  const [params, setParams] = useSearchParams();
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
    usageMeasures.find((item) => item === params.get("measure")) ?? "tokens";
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
  const bucketLabel = (row: { bucket: string }) =>
    bucketDate.format(new Date(row.bucket));
  return {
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
  };
}
