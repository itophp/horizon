import type { AiUsageSummaryInput } from "@/api/generated/capability-ai-config";

export const grains = ["hour", "day", "week", "month"] as const;
export const periods = [
  "today",
  "yesterday",
  "last7",
  "last30",
  "thisWeek",
  "thisMonth",
  "custom",
] as const;
export const tabs = ["overview", "rankings", "runsTab", "requestsTab"] as const;
export const requestStates = [
  "running",
  "succeeded",
  "failed",
  "cancelled",
  "incomplete",
] as const;
export const usageStates = ["reported", "partial", "unknown"] as const;
export const pageSize = 30;
export type Grain = (typeof grains)[number];
export type Range = AiUsageSummaryInput;
export type Patch = Record<string, string | undefined>;

export function isoDay(date: Date, zone: string) {
  const parts = new Intl.DateTimeFormat("en", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: zone,
  }).formatToParts(date);
  const field = (key: string) => parts.find((part) => part.type === key)?.value;
  return `${field("year")}-${field("month")}-${field("day")}`;
}

export function shiftDay(day: string, days: number) {
  const date = new Date(day + "T00:00:00Z");
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

export function dateOnly(value: string) {
  return (
    /^\d{4}-\d{2}-\d{2}$/.test(value) &&
    Number.isFinite(Date.parse(value)) &&
    new Date(value).toISOString().slice(0, 10) === value
  );
}

export function dateRange(period: (typeof periods)[number], today: string) {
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

export function positiveId(value: string | null) {
  const id = Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : undefined;
}
export function safeZone(candidate: string) {
  try {
    return new Intl.DateTimeFormat("en", {
      timeZone: candidate,
    }).resolvedOptions().timeZone;
  } catch {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  }
}

export function readableParameter(value: string | null) {
  if (!value || !dateOnly(value.slice(0, 10))) return undefined;
  if (value.length === 10) return value;
  const timeAndZone =
    /^T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d{1,9})?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/;
  return timeAndZone.test(value.slice(10)) && Number.isFinite(Date.parse(value))
    ? value
    : undefined;
}

export function displayedDateRange(from: string, to: string, zone: string) {
  const start = dateOnly(from) ? from : isoDay(new Date(from), zone);
  if (dateOnly(to)) return { start, end: shiftDay(to, -1) };
  // Date.parse truncates sub-millisecond precision. If the exclusive boundary
  // falls inside a millisecond, the start of that millisecond is in the range.
  const remainder = /\.(\d+)/.exec(to)?.[1].slice(3) ?? "";
  const lastInstant = Date.parse(to) - (/[1-9]/.test(remainder) ? 0 : 1);
  return { start, end: isoDay(new Date(lastInstant), zone) };
}
