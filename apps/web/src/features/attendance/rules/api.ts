import { runtimeRead } from "@/lib/capabilities";
import type { CheckinRule } from "./model";
export type RuleListItem = {
  id: number;
  name: string;
  grouptype: number;
  revision: number;
  scopeName: string;
  timeSummary: string;
  updatedAt: string;
};
export type RuleRecord = { id: number; revision: number; config: CheckinRule };
export type Page<T> = {
  items: T[];
  total: number;
  page: number;
  pageSize: number;
};
export type Reference = { id: number; name: string };
export type DirectoryKind = "people" | "departments";
export function listRules(
  keyword: string,
  page: number,
  pageSize: number,
  signal?: AbortSignal,
) {
  return runtimeRead(
    "attendance.checkinRule.list",
    { keyword, page, pageSize },
    signal,
  ) as Promise<Page<RuleListItem>>;
}
export function getRule(id: number, revision?: number, signal?: AbortSignal) {
  return runtimeRead(
    "attendance.checkinRule.get",
    { id, ...(revision !== undefined && { revision }) },
    signal,
  ) as Promise<RuleRecord>;
}
export function calendarEntries(
  from: string,
  until: string,
  page: number,
  pageSize: number,
  signal?: AbortSignal,
) {
  return runtimeRead(
    "attendance.calendar.entries",
    {
      page,
      pageSize,
      filters: [
        { key: "date", condition: "gte", value: from },
        { key: "date", condition: "lte", value: until },
      ],
    },
    signal,
  ) as Promise<Page<{ date: string; label: string; period: string }>>;
}
export function searchDirectory(
  kind: DirectoryKind,
  keyword: string,
  page: number,
  signal: AbortSignal,
) {
  const input = { keyword, page, pageSize: 20 };
  return (
    kind === "people"
      ? runtimeRead("attendance.policy.people", input, signal)
      : runtimeRead("attendance.policy.departments", input, signal)
  ) as Promise<Page<Reference>>;
}
export function references(
  kind: DirectoryKind,
  ids: number[],
  signal: AbortSignal,
) {
  return runtimeRead(
    "attendance.checkinRule.references",
    { kind, ids },
    signal,
  ) as Promise<{ items: Reference[] }>;
}
export async function rosterMembers(
  range: CheckinRule["range"],
  signal: AbortSignal,
) {
  const items: Reference[] = [];
  let page = 1;
  while (!signal.aborted) {
    const result = (await runtimeRead(
      "attendance.checkinRule.members",
      { range, page, pageSize: 200 },
      signal,
    )) as Page<Reference>;
    items.push(...result.items);
    if (items.length >= result.total || !result.items.length) break;
    page++;
  }
  signal.throwIfAborted();
  return items;
}
