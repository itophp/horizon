// Local, versioned configuration. Identifiers refer to the current organisation.
// Durations and clock offsets are seconds. Offsets may extend into the next day.
export type Range = { userid: number[]; party_id: number[]; tagid: number[] };
export type TimeSlot = {
  time_id: number;
  work_sec: number;
  off_work_sec: number;
  remind_work_sec: number;
  remind_off_work_sec: number;
  earliest_work_sec: number;
  latest_work_sec: number;
  earliest_off_work_sec: number;
  latest_off_work_sec: number;
  allow_rest: boolean;
  rest_begin_time: number;
  rest_end_time: number;
  rest_times: { rest_begin_time: number; rest_end_time: number }[];
  no_need_checkon: boolean;
  no_need_checkoff: boolean;
};
export type HalfDay = {
  morning_start: number;
  morning_end: number;
  afternoon_start: number;
  afternoon_end: number;
};
type LateThreshold = { offwork_after_time: number; onwork_flex_time: number };
export type LateRule = LateThreshold & {
  allow_offwork_after_time: boolean;
  timerules: LateThreshold[];
};
export type Flex = {
  allow_flex: boolean;
  flex_on_duty_time: number;
  flex_off_duty_time: number;
  max_allow_arrive_early: number;
  max_allow_arrive_late: number;
  late_rule: LateRule;
};
export type WorkGroup = Flex & {
  workdays: number[];
  checkintime: TimeSlot[];
  half_day: HalfDay;
  biweekly: {
    enable_weekday_recurrence: boolean;
    odd_workdays: number[];
    even_workdays: number[];
  };
};
export type Shift = Flex & {
  schedule_id: number;
  schedule_name: string;
  time_section: TimeSlot[];
  half_day: HalfDay;
};
export type RosterEntry = {
  employeeId: number;
  date: string;
  schedule_id: number;
};
export type SpecialDay = {
  type: number;
  timestamp: number;
  begtime: number;
  endtime: number;
  notes: string;
  checkintime: TimeSlot[];
};
export type WifiInfo = { wifiname: string; wifimac: string };
export type LocationInfo = {
  lat: number;
  lng: number;
  loc_title: string;
  loc_detail: string;
  distance: number;
};
export type RestInfo = {
  type: number;
  fix_time_rule_list: {
    fix_time_begin_sec: number;
    fix_time_end_sec: number;
  }[];
  cal_ottime_rule: { items: { ot_time: number; rest_time: number }[] };
};
export type OTDay = {
  allow_ot: boolean;
  type: number;
  ot_time_range: number;
  ot_trans_enable: boolean;
  ot_trans_type: number;
  apply: { restinfo: RestInfo };
  applycheckin: { restinfo: RestInfo };
  checkin: {
    ot_time_start: number;
    ot_time_min: number;
    ot_time_max: number;
    restinfo: RestInfo;
  };
  vacation: { trans_ratio: number; sync_vacation: boolean };
};
export type TimeUnitConfig = {
  ot_time_unit: number;
  perday_duration_secs: number;
  rounding_method: number;
  rounding_precision: number;
  step_size: number;
};
export type OTConfig = {
  workdayconf: OTDay;
  restdayconf: OTDay;
  holidayconf: OTDay;
  time_unit_config: TimeUnitConfig;
};
export type CheckinRule = {
  groupname: string;
  grouptype: number;
  range: Range;
  checkindate: WorkGroup[];
  schedulelist: Shift[];
  spe_workdays: SpecialDay[];
  spe_offdays: SpecialDay[];
  sync_holidays: boolean;
  allow_checkin_offworkday: boolean;
  span_day_time: number;
  standard_work_duration: number;
  checkin_method_type: number;
  offwork_interval_time: number;
  type: number;
  wifimac_infos: WifiInfo[];
  loc_infos: LocationInfo[];
  option_out_range: number;
  sync_out_checkin: boolean;
  need_photo: boolean;
  note_can_use_local_pic: boolean;
  use_face_detect: boolean;
  open_face_live_detect: boolean;
  white_users: number[];
  reporterinfo: { reporters: { userid: number; tagid: number }[] };
  allow_apply_offworkday: boolean;
  allow_apply_bk_cnt: number;
  allow_apply_bk_day_limit: number;
  buka_limit_next_month: number;
  buka_remind: {
    open_remind: boolean;
    buka_remind_day: number;
    buka_remind_month: number;
  };
  buka_restriction: number;
  open_sp_checkin: boolean;
  ot_info_v2: OTConfig;
  timezone: string;
  allow_normal_correction: boolean;
  leave_half: boolean;
  leave_hour: boolean;
  managers: number[];
  devices: string[];
  remind_before: number;
  remind_after: number;
  schedule_managers: number[];
  self_select: boolean;
  auto_match: boolean;
  allow_swap: boolean;
  cycles: { name: string; shifts: number[] }[];
  roster: RosterEntry[];
};
export type RuleSectionProps = {
  value: CheckinRule;
  onChange: (patch: Partial<CheckinRule>) => void;
  readOnly: boolean;
  timezoneLocked?: boolean;
};

export function blankSlot(start = 32400, end = 61200): TimeSlot {
  return {
    time_id: 1,
    work_sec: start,
    off_work_sec: end,
    remind_work_sec: start - 600,
    remind_off_work_sec: end,
    earliest_work_sec: Math.max(0, start - 18000),
    latest_work_sec: end - 60,
    earliest_off_work_sec: start + 60,
    latest_off_work_sec: Math.max(100740, end + 3600),
    allow_rest: false,
    rest_begin_time: 0,
    rest_end_time: 0,
    rest_times: [],
    no_need_checkon: false,
    no_need_checkoff: false,
  };
}
export function blankFlex(): Flex {
  return {
    allow_flex: false,
    flex_on_duty_time: 0,
    flex_off_duty_time: 0,
    max_allow_arrive_early: 0,
    max_allow_arrive_late: 0,
    late_rule: {
      allow_offwork_after_time: false,
      offwork_after_time: 0,
      onwork_flex_time: 0,
      timerules: [],
    },
  };
}
export function blankGroup(): WorkGroup {
  return {
    ...blankFlex(),
    workdays: [1, 2, 3, 4, 5],
    checkintime: [blankSlot()],
    half_day: {
      morning_start: 32400,
      morning_end: 46800,
      afternoon_start: 46800,
      afternoon_end: 61200,
    },
    biweekly: {
      enable_weekday_recurrence: false,
      odd_workdays: [],
      even_workdays: [],
    },
  };
}
export function blankShift(id: number, name: string): Shift {
  return {
    ...blankFlex(),
    schedule_id: id,
    schedule_name: name,
    time_section: id === 0 ? [] : [blankSlot()],
    half_day:
      id === 0
        ? {
            morning_start: 0,
            morning_end: 0,
            afternoon_start: 0,
            afternoon_end: 0,
          }
        : blankGroup().half_day,
  };
}
export function blankRestInfo(): RestInfo {
  return { type: 0, fix_time_rule_list: [], cal_ottime_rule: { items: [] } };
}
export function blankOTDay(): OTDay {
  return {
    allow_ot: true,
    type: 2,
    ot_time_range: 0,
    ot_trans_enable: false,
    ot_trans_type: 1,
    apply: { restinfo: blankRestInfo() },
    applycheckin: { restinfo: blankRestInfo() },
    checkin: {
      ot_time_start: 1800,
      ot_time_min: 1800,
      ot_time_max: 14400,
      restinfo: blankRestInfo(),
    },
    vacation: { trans_ratio: 100, sync_vacation: true },
  };
}
export function newRule(): CheckinRule {
  return {
    groupname: "",
    grouptype: 1,
    range: { userid: [], party_id: [], tagid: [] },
    checkindate: [],
    schedulelist: [],
    spe_workdays: [],
    spe_offdays: [],
    sync_holidays: false,
    allow_checkin_offworkday: true,
    span_day_time: 18000,
    standard_work_duration: -1,
    checkin_method_type: 0,
    offwork_interval_time: 300,
    type: 0,
    wifimac_infos: [],
    loc_infos: [],
    option_out_range: 0,
    sync_out_checkin: false,
    need_photo: false,
    note_can_use_local_pic: true,
    use_face_detect: false,
    open_face_live_detect: false,
    white_users: [],
    reporterinfo: { reporters: [] },
    allow_apply_offworkday: true,
    allow_apply_bk_cnt: -1,
    allow_apply_bk_day_limit: -1,
    buka_limit_next_month: -1,
    buka_remind: {
      open_remind: false,
      buka_remind_day: 0,
      buka_remind_month: 0,
    },
    buka_restriction: 0,
    open_sp_checkin: true,
    ot_info_v2: {
      workdayconf: blankOTDay(),
      restdayconf: blankOTDay(),
      holidayconf: blankOTDay(),
      time_unit_config: {
        ot_time_unit: 2,
        perday_duration_secs: 28800,
        rounding_method: 1,
        rounding_precision: 1,
        step_size: 3600,
      },
    },
    timezone: "Asia/Shanghai",
    allow_normal_correction: true,
    leave_half: false,
    leave_hour: false,
    managers: [],
    devices: [],
    remind_before: 600,
    remind_after: 0,
    schedule_managers: [],
    self_select: true,
    auto_match: false,
    allow_swap: true,
    cycles: [],
    roster: [],
  };
}
