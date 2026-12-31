import type { SpecialDay } from "./model";

// A work date is a calendar label in the rule's zone. UTC is used only for
// walking Gregorian dates, never to interpret a local midnight.
export function localDate(zone: string, instant = Date.now()) {
  return new Intl.DateTimeFormat("sv-SE", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(instant);
}
export function midnight(date: string, zone: string) {
  if (!date) return 0;
  const target = Date.parse(date + "T00:00:00Z");
  const format = new Intl.DateTimeFormat("sv-SE", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  let instant = target;
  for (let i = 0; i < 3; i++) {
    const wall = Date.parse(format.format(instant).replace(" ", "T") + "Z");
    if (wall === target) return instant / 1000;
    instant += target - wall;
  }
  return 0;
}
export function rezoneSpecialDays(
  list: SpecialDay[],
  from: string,
  to: string,
): SpecialDay[] {
  const convert = (s: number) =>
    s ? midnight(localDate(from, s * 1000), to) : 0;
  return list.map((item) => ({
    ...item,
    timestamp: convert(item.timestamp),
    begtime: convert(item.begtime),
    endtime: convert(item.endtime),
  }));
}
export function dayRange(value: SpecialDay, zone: string) {
  const begin = value.type === 1 ? value.begtime : value.timestamp;
  const start = begin ? localDate(zone, begin * 1000) : "";
  const end =
    value.type === 0
      ? start
      : value.endtime
        ? localDate(zone, value.endtime * 1000)
        : "";
  return { start, end };
}
export function dayConflict(a: SpecialDay, b: SpecialDay, zone: string) {
  const left = dayRange(a, zone),
    right = dayRange(b, zone);
  const lo = Math.max(Date.parse(left.start), Date.parse(right.start));
  const hi = Math.min(Date.parse(left.end), Date.parse(right.end));
  if (!(lo <= hi)) return "";
  const period = 14 * 86400000;
  const next = (first: string) =>
    lo + ((period - ((lo - Date.parse(first)) % period)) % period);
  const hit =
    a.type === 2 ? next(left.start) : b.type === 2 ? next(right.start) : lo;
  if (hit > hi || (b.type === 2 && hit !== next(right.start))) return "";
  return new Date(hit).toISOString().slice(0, 10);
}

export function calendarDays(month: string) {
  const base = new Date(month + "-01T00:00:00Z");
  const n = new Date(
    Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + 1, 0),
  ).getUTCDate();
  return Array.from(
    { length: n },
    (_, i) => month + "-" + String(i + 1).padStart(2, "0"),
  );
}
export function shiftMonth(month: string, offset: number) {
  const date = new Date(month + "-01T00:00:00Z");
  date.setUTCMonth(date.getUTCMonth() + offset);
  return date.toISOString().slice(0, 7);
}
