import type { TFunction } from "i18next";
import { z } from "zod";
import { newRule, type CheckinRule, type TimeSlot } from "./model";
import { rezoneSpecialDays } from "./time-dates";
import { validateTime } from "./time-model";
import { optionsIssue } from "./options";

export function updateRule(value: CheckinRule, patch: Partial<CheckinRule>) {
  const next = { ...value, ...patch };
  if (value.timezone !== next.timezone) {
    next.spe_offdays = rezoneSpecialDays(
      next.spe_offdays,
      value.timezone,
      next.timezone,
    );
    next.spe_workdays = rezoneSpecialDays(
      next.spe_workdays,
      value.timezone,
      next.timezone,
    );
  }
  return next;
}

export function fieldSection(field: string) {
  const key = field
    .replace(/^config\./, "")
    .split(".")[0]
    .split("[")[0];
  if (key === "groupname") return "name";
  if (key === "range") return "range";
  if (["type", "wifimac_infos", "loc_infos", "devices"].includes(key))
    return "method";
  if (key === "ot_info_v2") return "overtime";
  if (/^(buka_|allow_apply_|allow_normal_|leave_|open_sp_)/.test(key))
    return "correction";
  if (
    [
      "timezone",
      "managers",
      "reporterinfo",
      "white_users",
      "use_face_detect",
      "open_face_live_detect",
      "remind_before",
      "remind_after",
    ].includes(key)
  )
    return "more";
  return "time";
}

// Normalize the submitted copy only. Switching back before saving restores
// the in-progress configuration of a hidden branch.
export function submission(value: CheckinRule): CheckinRule {
  const result = { ...value, groupname: value.groupname.trim() };
  const initial = newRule();
  if (result.type === 2) {
    result.wifimac_infos = [];
    result.loc_infos = [];
  } else if (result.type === 0) result.devices = [];
  if (result.grouptype === 3) {
    result.leave_half = result.leave_hour = false;
    result.remind_before = result.remind_after = -1;
  }
  if (result.grouptype !== 2) {
    result.schedulelist = [];
    result.roster = [];
    result.cycles = [];
    result.schedule_managers = [];
    result.self_select = result.auto_match = result.allow_swap = false;
  } else {
    result.checkindate = [];
    result.sync_holidays = false;
  }
  if (result.grouptype !== 1) result.spe_workdays = [];
  if (!result.allow_apply_offworkday) {
    result.allow_apply_bk_cnt =
      result.allow_apply_bk_day_limit =
      result.buka_limit_next_month =
        -1;
    result.buka_restriction = 0;
    result.allow_normal_correction = false;
    result.buka_remind = initial.buka_remind;
  } else if (!result.buka_remind.open_remind)
    result.buka_remind = initial.buka_remind;
  const reminder = (slot: TimeSlot) => ({
    ...slot,
    remind_work_sec:
      result.remind_before === -1 ? -1 : slot.work_sec - result.remind_before,
    remind_off_work_sec:
      result.remind_after === -1 ? -1 : slot.off_work_sec + result.remind_after,
  });
  result.checkindate = result.checkindate.map((g) => ({
    ...g,
    checkintime: g.checkintime.map(reminder),
  }));
  result.spe_workdays = result.spe_workdays.map((d) => ({
    ...d,
    checkintime: d.checkintime.map(reminder),
  }));
  result.schedulelist = result.schedulelist.map((s) => ({
    ...s,
    time_section: s.time_section.map(reminder),
  }));
  return result;
}

const name = z
  .string()
  .min(1)
  .refine((v) => Array.from(v).length <= 40);
export function firstIssue(value: CheckinRule, t: TFunction) {
  if (!name.safeParse(value.groupname).success)
    return { section: "name", message: t("attendanceEditor:nameError") };
  const { userid, party_id, tagid } = value.range;
  if (!userid.length && !party_id.length && !tagid.length)
    return { section: "range", message: t("attendanceEditor:rangeError") };
  const time = validateTime(value, t);
  if (time) return { section: "time", message: time };
  const slots = [
    ...value.checkindate.flatMap((g) => g.checkintime),
    ...value.schedulelist.flatMap((s) => s.time_section),
    ...value.spe_workdays.flatMap((d) => d.checkintime),
  ];
  if (slots.some((slot) => slot.remind_off_work_sec > 172740))
    return { section: "more", message: t("attendanceEditor:reminderError") };
  return optionsIssue(value, t);
}
