import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";
import en from "@/i18n/locales/en/hr.json";
import zhCN from "@/i18n/locales/zh-CN/hr.json";

export const hrFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.hr",
  routes: [],
  menus: [],
  translations: { en: { hr: en }, "zh-CN": { hr: zhCN } },
  permissionModules: {
    hr: "hr:heading",
    [scopedPermissionModule("hr", "onboarding")]: "hr:views.all",
    [scopedPermissionModule("hr", "provisioning")]: "hr:access",
    [scopedPermissionModule("hr", "directory")]: "hr:options",
    [scopedPermissionModule("hr", "template")]: "hr:template",
    [scopedPermissionModule("hr", "document")]: "hr:inspect",
    [scopedPermissionModule("hr", "resume")]: "hr:materials.resume",
  },
  permissionActions: {
    "hr.onboarding.list": "hr:views.all",
    "hr.onboarding.get": "hr:open",
    "hr.onboarding.create": "hr:new",
    "hr.onboarding.save": "hr:save",
    "hr.onboarding.reschedule": "hr:reschedule",
    "hr.onboarding.cancel": "hr:cancel",
    "hr.onboarding.preview": "hr:preview",
    "hr.onboarding.submit": "hr:submit",
    "hr.onboarding.confirm": "hr:confirm",
    "hr.onboarding.review": "hr:review",
    "hr.directory.options": "hr:options",
    "hr.template.create": "hr:template",
    "hr.provisioning.run": "hr:provisionAction",
    "hr.provisioning.get": "hr:accountSetup",
    "hr.document.upload": "hr:upload",
    "hr.document.download": "hr:download",
    "hr.document.verify": "hr:inspect",
    "hr.resume.prepare": "hr:prepare",
    "hr.resume.extract": "hr:extract",
  },
};
