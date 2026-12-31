import { it, expect } from "vitest";
import { createInstance } from "i18next";
import zh from "@/i18n/locales/zh-CN/attendanceTime.json";
import { blankGroup, blankSlot, newRule, type SpecialDay } from "./model";
import {
  clock,
  stageMode,
  numberSlots,
  validateWeek,
  validateWork,
  validateTime,
  validateSpecial,
} from "./time-model";
import {
  dayRange,
  dayConflict,
  localDate,
  midnight,
  rezoneSpecialDays,
} from "./time-dates";
import {
  importRoster,
  mergeRoster,
  previousEntries,
  rosterCSV,
} from "./schedule-rows";

const i18n = createInstance();
await i18n.init({
  lng: "zh-CN",
  resources: { "zh-CN": { attendanceTime: zh } },
});
const t = i18n.t.bind(i18n);
const zone = "Asia/Shanghai";
const day = (start: string, end: string, type = 2): SpecialDay => ({
  timestamp: type === 1 ? 0 : midnight(start, zone),
  begtime: type === 1 ? midnight(start, zone) : 0,
  endtime: type === 0 ? 0 : midnight(end, zone),
  type,
  notes: "补班",
  checkintime: [],
});

it("uses ISO local dates and retains the calendar day when changing time zones across DST", () => {
  const a = midnight("2024-03-10", "America/New_York");
  const b = midnight("2024-03-11", "America/New_York");
  expect(b - a).toBe(23 * 3600);
  expect(localDate("America/New_York", a * 1000)).toBe("2024-03-10");
  const item = day("2024-03-09", "2024-03-11", 1);
  const updated = rezoneSpecialDays([item], zone, "America/New_York");
  expect(dayRange(updated[0], "America/New_York")).toEqual({
    start: "2024-03-09",
    end: "2024-03-11",
  });
  expect(rezoneSpecialDays(updated, "America/New_York", zone)).toEqual([item]);
});

it("tests actual biweekly occurrences across months and both interval endpoints", () => {
  const item = day("2024-02-01", "2024-03-14");
  expect(dayConflict(item, day("2024-02-08", "2024-03-14"), zone)).toBe("");
  expect(dayConflict(item, day("2024-02-09", "2024-02-15", 1), zone)).toBe(
    "2024-02-15",
  );
  expect(dayConflict(day("2024-03-14", "", 0), item, zone)).toBe("2024-03-14");
  expect(
    validateSpecial(
      { ...item, checkintime: [blankSlot()], notes: "假".repeat(14) },
      true,
      [],
      zone,
      t,
    ),
  ).toContain("40");
  expect(
    validateSpecial(item, false, [day("2024-02-29", "", 0)], zone, t),
  ).toContain("2024-02-29");
});

it("distinguishes Sunday in alternating weeks, rejects overlapping weekly groups and validates windows", () => {
  const first = blankGroup();
  first.workdays = [];
  first.biweekly = {
    enable_weekday_recurrence: true,
    odd_workdays: [0],
    even_workdays: [6],
  };
  const second = {
    ...first,
    biweekly: { ...first.biweekly, odd_workdays: [6], even_workdays: [0] },
  };
  expect(validateWeek([first, second], t)).toBe("");
  expect(
    validateWeek([first, { ...blankGroup(), workdays: [0] }], t),
  ).toContain("周日");
  expect(validateWork(first, t)).toBe("");
  const slot = first.checkintime[0];
  expect(validateWork(first, t, true)).toContain("4 小时");
  slot.allow_rest = true;
  slot.rest_begin_time = 43200;
  slot.rest_end_time = 46800;
  slot.rest_times = [{ rest_begin_time: 45000, rest_end_time: 48000 }];
  expect(validateWork(first, t)).toContain("第 2 组");
  slot.rest_times = [];
  first.checkintime.push(blankSlot(64800, 79020));
  expect(validateWork(first, t)).toContain("窗口");
  slot.latest_off_work_sec = 62040;
  first.checkintime[1].earliest_work_sec = 62100;
  expect(validateWork(first, t)).toBe("");
});

it("keeps the next-day offset, unique slot identifiers and unlimited duration without fixed periods", () => {
  const rule = newRule();
  expect(validateTime(rule, t)).toContain("添加");
  const scheduled = { ...rule, ...stageMode(rule, 2, t) };
  expect(validateTime(scheduled, t)).toBe("");
  const night = scheduled.schedulelist[2].time_section[0];
  expect(night.off_work_sec).toBe(86400);
  expect(clock(night.off_work_sec)).toBe("00:00");
  expect(clock(night.latest_off_work_sec)).toBe("03:59");
  const free = { ...rule, ...stageMode(rule, 3, t) };
  expect([free.span_day_time, free.standard_work_duration]).toEqual([
    18000, -1,
  ]);
  expect(free.checkindate[0].checkintime).toEqual([]);
  const numbered = numberSlots({
    ...rule,
    checkindate: [blankGroup(), blankGroup()],
    spe_workdays: [{ ...day("2028-02-02", "", 0), checkintime: [blankSlot()] }],
  });
  expect(
    [
      ...numbered.checkindate.flatMap((g) => g.checkintime),
      ...numbered.spe_workdays.flatMap((d) => d.checkintime),
    ].map((item) => item.time_id),
  ).toEqual([1, 2, 3]);
});

it("separates rest from unassigned, scopes short-month copies and preserves unrelated changes", () => {
  const items = [
    { employeeId: 1, date: "2024-01-29", schedule_id: 0 },
    { employeeId: 2, date: "2024-01-30", schedule_id: 1 },
    { employeeId: 3, date: "2024-01-12", schedule_id: 1 },
  ];
  const copied = previousEntries(items, "2024-02", [
    { id: 1, name: "A" },
    { id: 2, name: "B" },
  ]);
  expect(copied).toEqual([
    { employeeId: 1, date: "2024-02-29", schedule_id: 0 },
  ]);
  expect(mergeRoster(items, copied)).toHaveLength(4);
  expect(mergeRoster([...items, ...copied], [], "1/2024-02-29")).toEqual(items);
});
it("round-trips CSV quotes and spreadsheet formula text, rejects invalid cells before import", () => {
  const rule = newRule();
  const shifts = stageMode(rule, 2, t).schedulelist!;
  shifts[1].schedule_name = "+E";
  const people = [
    { id: 1, name: '=X, "B"' },
    { id: 2, name: "C" },
  ];
  const entries = [
    { employeeId: 1, date: "2024-01-12", schedule_id: 1 },
    { employeeId: 2, date: "2024-01-31", schedule_id: 0 },
  ];
  const csv = rosterCSV("2024-01", people, shifts, entries);
  expect(csv).toContain("'=X");
  expect(csv).toContain("'+E");
  expect(importRoster(csv, "2024-01", people, shifts)).toEqual({ entries });
  expect(
    importRoster(csv.replace("'+E", "unknown"), "2024-01", people, shifts),
  ).toMatchObject({ issue: { line: 2, column: 13, key: "shift" } });
  expect(importRoster(csv, "2024-01", [people[1]], shifts)).toMatchObject({
    issue: { line: 2, key: "employee" },
  });
  expect(importRoster(csv, "2024-02", people, shifts)).toMatchObject({
    issue: { key: "header" },
  });
});
