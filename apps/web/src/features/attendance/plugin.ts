import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";
import en from "@/i18n/locales/en/attendance.json";
import zhCN from "@/i18n/locales/zh-CN/attendance.json";
import editor from "@/i18n/locales/en/attendanceEditor.json";
import editorCN from "@/i18n/locales/zh-CN/attendanceEditor.json";
import time from "@/i18n/locales/en/attendanceTime.json";
import timeCN from "@/i18n/locales/zh-CN/attendanceTime.json";
import options from "@/i18n/locales/en/attendanceOptions.json";
import optionsCN from "@/i18n/locales/zh-CN/attendanceOptions.json";

export const attendanceFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.attendance",
  routes: [],
  menus: [],
  translations: {
    en: {
      attendance: en,
      attendanceEditor: editor,
      attendanceTime: time,
      attendanceOptions: options,
    },
    "zh-CN": {
      attendance: zhCN,
      attendanceEditor: editorCN,
      attendanceTime: timeCN,
      attendanceOptions: optionsCN,
    },
  },
  permissionModules: {
    attendance: "attendance:heading",
    [scopedPermissionModule("attendance", "checkinRule")]:
      "attendanceEditor:list",
    [scopedPermissionModule("attendance", "workbench")]:
      "attendance:pages.workbench",
    [scopedPermissionModule("attendance", "settings")]:
      "attendance:pages.settings",
    [scopedPermissionModule("attendance", "day")]: "attendance:tabs.staff",
    [scopedPermissionModule("attendance", "report")]: "attendance:tabs.review",
    [scopedPermissionModule("attendance", "feedback")]:
      "attendance:sections.feedback",
    [scopedPermissionModule("attendance", "leave")]: "attendance:fields.leave",
    [scopedPermissionModule("attendance", "policy")]: "attendance:rules",
    [scopedPermissionModule("attendance", "hrm")]: "attendance:sections.device",
    [scopedPermissionModule("attendance", "records")]:
      "attendance:pages.records",
    [scopedPermissionModule("attendance", "calendar")]:
      "attendance:pages.calendar",
    [scopedPermissionModule("attendance", "coverage")]:
      "attendance:actions.coverage",
    [scopedPermissionModule("attendance", "rule")]: "attendance:rules",
    [scopedPermissionModule("attendance", "monthly")]:
      "attendance:pages.monthly",
    [scopedPermissionModule("attendance", "hourly")]: "attendance:pages.hourly",
    [scopedPermissionModule("attendance", "period")]: "attendance:pages.period",
    [scopedPermissionModule("attendance", "batch")]: "attendance:tabs.sync",
    [scopedPermissionModule("attendance", "device")]: "attendance:pages.device",
    [scopedPermissionModule("attendance", "wecom")]: "attendance:pages.wecom",
  },
  permissionActions: {
    "attendance.checkinRule.list": "attendanceEditor:list",
    "attendance.checkinRule.get": "attendanceEditor:view",
    "attendance.checkinRule.revisions": "attendanceEditor:revisions",
    "attendance.checkinRule.save": "attendanceEditor:saveRule",
    "attendance.checkinRule.members": "attendanceEditor:members",
    "attendance.checkinRule.references": "attendanceEditor:references",
    "attendance.workbench.open": "attendance:pages.workbench",
    "attendance.settings.open": "attendance:pages.settings",
    "attendance.day.list": "attendance:tabs.staff",
    "attendance.report.list": "attendance:tabs.review",
    "attendance.feedback.list": "attendance:actions.readFeedback",
    "attendance.feedback.reply": "attendance:actions.reply",
    "attendance.leave.shorten": "attendance:actions.shortenLeave",
    "attendance.policy.list": "attendance:rules",
    "attendance.policy.save": "attendance:actions.editRule",
    "attendance.policy.disable": "attendance:actions.disableRule",
    "attendance.policy.people": "attendance:actions.listPeople",
    "attendance.policy.departments": "attendance:actions.listDepartments",
    "attendance.policy.jobs": "attendance:actions.listJobs",
    "attendance.hrm.sync": "attendance:actions.syncHRM",
    "attendance.wecom.ruleCheck": "attendance:sections.ruleCheck",
    "attendance.wecom.ruleGroups": "attendance:sections.groups",
    "attendance.wecom.ruleSync": "attendance:actions.syncRule",
    "attendance.records.list": "attendance:pages.records",
    "attendance.calendar.list": "attendance:pages.calendar",
    "attendance.calendar.save": "attendance:actions.editHoliday",
    "attendance.calendar.entries": "attendance:sections.holidays",
    "attendance.calendar.revise": "attendance:actions.editHolidayV2",
    "attendance.rule.monthlyList": "attendance:pages.monthlyRule",
    "attendance.rule.hourlyList": "attendance:pages.hourlyRule",
    "attendance.rule.monthlySave": "attendance:actions.monthlyRule",
    "attendance.rule.hourlySave": "attendance:actions.hourlyRule",
    "attendance.coverage.confirm": "attendance:actions.coverage",
    "attendance.monthly.list": "attendance:pages.monthly",
    "attendance.hourly.list": "attendance:pages.hourly",
    "attendance.monthly.confirm": "attendance:actions.monthly",
    "attendance.hourly.confirm": "attendance:actions.hourly",
    "attendance.period.list": "attendance:pages.period",
    "attendance.period.calculate": "attendance:actions.calculate",
    "attendance.period.close": "attendance:actions.close",
    "attendance.batch.list": "attendance:actions.readBatches",
    "attendance.batch.get": "attendance:actions.inspectBatch",
    "attendance.device.preview": "attendance:actions.previewDevice",
    "attendance.device.commit": "attendance:actions.commit",
    "attendance.wecom.sync": "attendance:actions.syncWecom",
  },
};
