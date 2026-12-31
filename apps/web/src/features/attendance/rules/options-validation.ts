import type { TFunction } from "i18next";
import type { CheckinRule, OTDay, RestInfo, TimeUnitConfig } from "./model";
import { punchError } from "./options-punch";

export const dayKeys = ["workdayconf", "restdayconf", "holidayconf"] as const;
export type DayKey = (typeof dayKeys)[number];
export const basisKeys = ["applycheckin", "checkin", "apply"] as const;
export function steps(unit: TimeUnitConfig) {
  if (unit.ot_time_unit === 3) return [43200, 86400];
  return unit.rounding_method === 2
    ? [1800, 3600]
    : [1800, 3600, 7200, 10800, 14400];
}
export function unitsError(unit: TimeUnitConfig, t: TFunction) {
  const seconds = unit.perday_duration_secs;
  if (
    !Number.isInteger(seconds) ||
    seconds < 3600 ||
    seconds > 86400 ||
    seconds % 360 !== 0
  )
    return t("attendanceOptions:error.conversion");
  if (unit.rounding_method === 1 && ![0, 1].includes(unit.rounding_precision))
    return t("attendanceOptions:error.precision");
  if (unit.rounding_method !== 1 && !steps(unit).includes(unit.step_size))
    return t("attendanceOptions:error.step");
  return "";
}

function restError(rest: RestInfo, t: TFunction) {
  if (rest.type === 1) {
    const rows = rest.fix_time_rule_list;
    if (!rows.length || rows.length > 10)
      return t("attendanceOptions:error.intervals");
    for (const [i, item] of rows.entries()) {
      const { fix_time_begin_sec: start, fix_time_end_sec: end } = item;
      if (
        ![start, end].every(
          (n) => Number.isInteger(n) && n % 60 === 0 && n >= 0 && n <= 172740,
        ) ||
        start >= end ||
        end - start > 86400
      )
        return t("attendanceOptions:error.interval", { row: i + 1 });
      if (
        rows
          .slice(0, i)
          .some(
            (prev) =>
              start < prev.fix_time_end_sec && end > prev.fix_time_begin_sec,
          )
      )
        return t("attendanceOptions:error.overlap", { row: i + 1 });
    }
  }
  if (rest.type === 2) {
    const rows = rest.cal_ottime_rule.items;
    if (!rows.length || rows.length > 5)
      return t("attendanceOptions:error.tiers");
    for (const [i, item] of rows.entries()) {
      const { ot_time: limit, rest_time: deduction } = item;
      if (
        !Number.isInteger(limit) ||
        limit % 900 !== 0 ||
        limit <= (rows[i - 1]?.ot_time ?? 0)
      )
        return t("attendanceOptions:error.threshold", { row: i + 1 });
      if (
        !Number.isInteger(deduction) ||
        deduction % 900 !== 0 ||
        deduction < 0 ||
        deduction > Math.min(limit, 21600)
      )
        return t("attendanceOptions:error.deduction", { row: i + 1 });
    }
  }
  return "";
}
export function dayError(day: OTDay, t: TFunction) {
  if (!day.allow_ot) return "";
  if (day.type === 1) {
    const { ot_time_start, ot_time_min, ot_time_max } = day.checkin;
    if (
      ![ot_time_start, ot_time_min, ot_time_max].every(
        (value) =>
          Number.isInteger(value) &&
          value >= 0 &&
          value <= 43200 &&
          value % 60 === 0,
      )
    )
      return t("attendanceOptions:error.duration");
    if (ot_time_max <= ot_time_min) return t("attendanceOptions:error.minMax");
  }
  const error = restError(day[basisKeys[day.type]].restinfo, t);
  if (error) return error;
  const ratio = day.vacation.trans_ratio;
  if (
    day.ot_trans_enable &&
    day.ot_trans_type === 1 &&
    (!Number.isInteger(ratio) || ratio < 0 || ratio > 3000)
  )
    return t("attendanceOptions:error.ratio");
  return "";
}

type OptionsIssue = {
  section: "method" | "overtime" | "correction" | "more";
  message: string;
};
export function optionsIssue(
  value: CheckinRule,
  t: TFunction,
): OptionsIssue | undefined {
  const methods = punchError(value, t);
  if (methods) return { section: "method", message: methods };
  for (const key of dayKeys) {
    const error = dayError(value.ot_info_v2[key], t);
    if (error)
      return {
        section: "overtime",
        message: t("attendanceOptions:error.inDay", {
          day: t("attendanceOptions:ot." + key),
          error,
        }),
      };
  }
  const units = unitsError(value.ot_info_v2.time_unit_config, t);
  if (units) return { section: "overtime", message: units };
  if (value.allow_apply_offworkday) {
    if (value.buka_restriction === 15 && !value.allow_normal_correction)
      return {
        section: "correction",
        message: t("attendanceOptions:error.kinds"),
      };
    const limits = [
      [value.allow_apply_bk_day_limit, 180, "error.days"],
      [value.allow_apply_bk_cnt, 99, "error.count"],
      [value.buka_limit_next_month, 28, "error.cutoff"],
    ] as const;
    for (const [n, max, key] of limits) {
      if (n !== -1 && (!Number.isInteger(n) || n < 1 || n > max))
        return {
          section: "correction",
          message: t("attendanceOptions:" + key),
        };
    }
    const {
      open_remind,
      buka_remind_day: day,
      buka_remind_month: month,
    } = value.buka_remind;
    if (
      open_remind &&
      !(month === 0
        ? day >= 15 && day <= 30
        : month === 1 && day >= 1 && day <= 26)
    )
      return {
        section: "correction",
        message: t("attendanceOptions:error.reminder"),
      };
  }
  if (!value.timezone)
    return { section: "more", message: t("attendanceOptions:error.zone") };
  if (value.open_face_live_detect && !value.use_face_detect)
    return { section: "more", message: t("attendanceOptions:error.liveCheck") };
}

export function validateOptions(value: CheckinRule, t: TFunction): string {
  return optionsIssue(value, t)?.message ?? "";
}
