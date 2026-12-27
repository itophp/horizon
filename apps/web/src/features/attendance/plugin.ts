import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";
import en from "@/i18n/locales/en/attendance.json";
import zhCN from "@/i18n/locales/zh-CN/attendance.json";

export const attendanceFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.attendance",
  routes: [],
  menus: [],
  translations: { en: { attendance: en }, "zh-CN": { attendance: zhCN } },
  permissionModules: {
    attendance: "attendance:heading",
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
    [scopedPermissionModule("attendance", "batch")]:
      "attendance:actions.batches",
    [scopedPermissionModule("attendance", "device")]: "attendance:pages.device",
    [scopedPermissionModule("attendance", "wecom")]: "attendance:pages.wecom",
  },
  permissionActions: {
    "attendance.records.list": "attendance:pages.records",
    "attendance.calendar.list": "attendance:pages.calendar",
    "attendance.calendar.save": "attendance:actions.editHoliday",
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
    "attendance.batch.list": "attendance:actions.batches",
    "attendance.batch.get": "attendance:pages.batch",
    "attendance.device.preview": "attendance:actions.previewDevice",
    "attendance.device.commit": "attendance:actions.commit",
    "attendance.wecom.sync": "attendance:actions.syncWecom",
  },
};
