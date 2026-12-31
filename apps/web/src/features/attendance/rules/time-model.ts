import type { TFunction } from "i18next";
import {
  blankGroup,
  blankShift,
  blankSlot,
  type CheckinRule,
  type WorkGroup,
  type TimeSlot,
  type HalfDay,
  type Shift,
  type SpecialDay,
} from "./model";
import { dayRange, dayConflict } from "./time-dates";

export const weekdays = [1, 2, 3, 4, 5, 6, 0];
export const day = 86400;
export function clock(seconds: number) {
  if (!Number.isFinite(seconds)) return "";
  const n = seconds % day;
  return (
    String(Math.floor(n / 3600)).padStart(2, "0") +
    ":" +
    String(Math.floor((n % 3600) / 60)).padStart(2, "0")
  );
}
export function timeLabel(seconds: number, t: TFunction) {
  return seconds >= day
    ? t("attendanceTime:nextTime", { time: clock(seconds) })
    : clock(seconds);
}
export function slotLabel(slot: TimeSlot, t: TFunction) {
  return t("attendanceTime:interval", {
    start: timeLabel(slot.work_sec, t),
    end: timeLabel(slot.off_work_sec, t),
  });
}
export function weekLabel(group: WorkGroup, t: TFunction) {
  const names = (days: number[]) =>
    weekdays
      .filter((item) => days.includes(item))
      .map((item) => t("attendanceTime:week." + item))
      .join(t("attendanceTime:separator")) || t("attendanceTime:rest");
  const { biweekly: b } = group;
  return b.enable_weekday_recurrence
    ? t("attendanceTime:bothWeeks", {
        first: names(b.odd_workdays),
        second: names(b.even_workdays),
      })
    : names(group.workdays);
}
export function halfDay(slots: TimeSlot[]): HalfDay {
  const start = slots[0].work_sec,
    end = slots[slots.length - 1].off_work_sec;
  const mid = Math.floor((start + end) / 120) * 60;
  return {
    morning_start: start,
    morning_end: mid,
    afternoon_start: mid,
    afternoon_end: end,
  };
}

export function initialShifts(t: TFunction): Shift[] {
  return [
    blankShift(0, t("attendanceTime:rest")),
    ...[1, 2].map((id) => {
      const start = id * 8 * 3600;
      const slot = {
        ...blankSlot(start, start + 28800),
        time_id: id,
        earliest_work_sec: start - 14400,
      };
      return {
        ...blankShift(id, t("attendanceTime:shift.default" + id)),
        time_section: [slot],
        half_day: halfDay([slot]),
      };
    }),
  ];
}

// Keep identifiers on unchanged slots, allocating new ids only for additional
// and copied time points. Temporary ids exist only in dialog drafts.
export function numberSlots(rule: CheckinRule) {
  const used = new Set<number>();
  const all = [
    ...rule.checkindate.flatMap((group) => group.checkintime),
    ...rule.schedulelist.flatMap((shift) => shift.time_section),
    ...rule.spe_workdays.flatMap((item) => item.checkintime),
  ];
  const reserved = new Set(all.map((slot) => slot.time_id));
  let id = 1;
  function number(slot: TimeSlot) {
    if (slot.time_id > 0 && !used.has(slot.time_id)) {
      used.add(slot.time_id);
      return slot;
    }
    while (reserved.has(id)) id++;
    return { ...slot, time_id: id++ };
  }
  return {
    checkindate: rule.checkindate.map((group) => ({
      ...group,
      checkintime: group.checkintime.map(number),
    })),
    schedulelist: rule.schedulelist.map((shift) => ({
      ...shift,
      time_section: shift.time_section.map(number),
    })),
    spe_workdays: rule.spe_workdays.map((item) => ({
      ...item,
      checkintime: item.checkintime.map(number),
    })),
  };
}
export function stageMode(
  value: CheckinRule,
  mode: number,
  t: TFunction,
): Partial<CheckinRule> {
  return {
    grouptype: mode,
    checkindate:
      mode === 3
        ? [
            {
              ...blankGroup(),
              checkintime: [],
              half_day: blankShift(0, "").half_day,
            },
          ]
        : [],
    schedulelist: mode === 2 ? initialShifts(t) : [],
    roster: [],
    cycles: [],
    schedule_managers: [],
    self_select: true,
    auto_match: false,
    allow_swap: true,
    spe_workdays: [],
    sync_holidays: mode !== 2 && value.sync_holidays,
    span_day_time: 18000,
    standard_work_duration: -1,
    checkin_method_type:
      mode !== 3 && value.checkin_method_type === 2
        ? 0
        : value.checkin_method_type,
  };
}

export function validateSlots(
  slots: TimeSlot[],
  t: TFunction,
  shift = false,
  special = false,
) {
  if (!slots.length || slots.length > 4)
    return t("attendanceTime:error.slotCount");
  for (const [i, slot] of slots.entries()) {
    const error = (key: string, rest?: number) =>
      t("attendanceTime:error." + key, { index: i + 1, rest });
    const { work_sec: start, off_work_sec: end } = slot;
    if (
      !Number.isFinite(end - start) ||
      start % 60 ||
      end % 60 ||
      start < 0 ||
      start > day ||
      end >= 2 * day - 60 ||
      end - start <= 60 ||
      end - start >= day
    )
      return error("slot");
    if (i > 0 && slots[i - 1].off_work_sec > start) return error("overlap");
    if (special) continue;
    const {
      earliest_work_sec: a,
      latest_work_sec: b,
      earliest_off_work_sec: c,
      latest_off_work_sec: d,
    } = slot;
    if (
      [a, b, c, d].some(
        (s) => !Number.isFinite(s) || s % 60 || s < 0 || s >= 2 * day,
      ) ||
      a > start ||
      b < start ||
      b >= end ||
      c <= start ||
      c > end ||
      d < end
    )
      return error("window");
    if (shift && i === 0 && a < start - 14400) return error("shiftWindow");
    if (i > 0 && slots[i - 1].latest_off_work_sec >= a)
      return error("windowOverlap");
    if (slot.allow_rest) {
      let previous = start,
        remaining = end - start;
      for (const [j, r] of [slot, ...slot.rest_times].entries()) {
        if (
          !Number.isFinite(r.rest_end_time - r.rest_begin_time) ||
          r.rest_begin_time <= start ||
          r.rest_end_time >= end ||
          r.rest_begin_time >= r.rest_end_time ||
          r.rest_begin_time < previous
        )
          return error("rest", j + 1);
        previous = r.rest_end_time;
        remaining -= r.rest_end_time - r.rest_begin_time;
      }
      if (remaining <= 180) return error("net");
    }
  }
  return "";
}
export function validateWork(group: WorkGroup, t: TFunction, shift = false) {
  const error = (key: string) => t("attendanceTime:error." + key);
  const issue = validateSlots(group.checkintime, t, shift);
  if (issue) return issue;
  const {
    morning_start: a,
    morning_end: b,
    afternoon_start: c,
    afternoon_end: d,
  } = group.half_day;
  if (!(
    a < b &&
    b <= c &&
    c < d &&
    a >= group.checkintime[0].work_sec &&
    d <= group.checkintime.at(-1)!.off_work_sec
  ))
    return error("halfDay");
  if (group.allow_flex) {
    const widths = [
      group.flex_on_duty_time,
      group.flex_off_duty_time,
      group.max_allow_arrive_early,
      group.max_allow_arrive_late,
    ];
    if (
      widths.some(
        (n) => !Number.isFinite(n) || n < 0 || n > 21600 || n % 300,
      ) ||
      !widths.some(Boolean)
    )
      return error("flex");
  }
  if (group.late_rule.allow_offwork_after_time) {
    const thresholds = group.late_rule.timerules.length
      ? group.late_rule.timerules
      : [group.late_rule];
    for (const [i, p] of thresholds.entries()) {
      if (
        [p.offwork_after_time, p.onwork_flex_time].some(
          (n) => !Number.isFinite(n) || n < 900 || n > 36000 || n % 900,
        )
      )
        return t("attendanceTime:error.late", { index: i + 1 });
    }
  }
  return "";
}
export function validateWeek(groups: WorkGroup[], t: TFunction) {
  const used = [new Set<number>(), new Set<number>()];
  for (const group of groups) {
    const { biweekly: b } = group;
    const days = b.enable_weekday_recurrence
      ? [b.odd_workdays, b.even_workdays]
      : [group.workdays, group.workdays];
    if (!days.flat().length) return t("attendanceTime:error.weekdays");
    for (const [index, week] of days.entries()) {
      for (const d of week) {
        if (used[index].has(d))
          return t("attendanceTime:error.weekdayUsed", {
            day: t("attendanceTime:week." + d),
          });
        used[index].add(d);
      }
    }
  }
  return "";
}
export function validateSpecial(
  item: SpecialDay,
  work: boolean,
  other: SpecialDay[],
  zone: string,
  t: TFunction,
) {
  const range = dayRange(item, zone);
  if (
    !range.start ||
    !range.end ||
    range.start > range.end ||
    Date.parse(range.end) - Date.parse(range.start) > 365 * 86400000
  )
    return t("attendanceTime:error.date");
  if (work) {
    if (!item.notes.trim() || new TextEncoder().encode(item.notes).length > 40)
      return t("attendanceTime:error.notes");
    const issue = validateSlots(item.checkintime, t, false, true);
    if (issue) return issue;
  }
  for (const existing of other) {
    const hit = dayConflict(item, existing, zone);
    if (hit) return t("attendanceTime:error.conflict", { date: hit });
  }
  return "";
}
export function toGroup(shift: Shift): WorkGroup {
  const { schedule_id, schedule_name, time_section, ...data } = shift;
  void schedule_id;
  void schedule_name;
  return { ...blankGroup(), ...data, checkintime: time_section };
}
export function validateSchedule(rule: CheckinRule, t: TFunction) {
  const shifts = rule.schedulelist;
  if (!shifts.some((row) => row.schedule_id > 0))
    return t("attendanceTime:error.requiredShift");
  for (const shift of shifts) {
    if (shift.schedule_id === 0) continue;
    const issue = validateWork(toGroup(shift), t, true);
    if (issue)
      return t("attendanceTime:error.namedShift", {
        name: shift.schedule_name,
        issue,
      });
  }
  return "";
}
export function validateTime(value: CheckinRule, t: TFunction): string {
  if (value.grouptype === 2) return validateSchedule(value, t);
  if (!value.checkindate.length) return t("attendanceTime:error.noGroup");
  const error = validateWeek(value.checkindate, t);
  if (error) return error;
  if (value.grouptype === 3)
    return Number.isFinite(value.span_day_time) &&
      value.span_day_time >= 0 &&
      value.span_day_time < day
      ? ""
      : t("attendanceTime:error.startDay");
  for (const group of value.checkindate) {
    const issue = validateWork(group, t);
    if (issue) return issue;
  }
  return "";
}
