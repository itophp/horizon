import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";
import en from "@/i18n/locales/en/approval.json";
import zhCN from "@/i18n/locales/zh-CN/approval.json";

export const approvalFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.approval",
  routes: [],
  menus: [],
  translations: { en: { approval: en }, "zh-CN": { approval: zhCN } },
  permissionModules: {
    approval: "approval:heading",
    [scopedPermissionModule("approval", "template")]: "approval:editor",
  },
  permissionActions: {
    "approval.template.list": "approval:editor",
    "approval.template.get": "approval:openTemplate",
    "approval.template.create": "approval:create",
    "approval.template.update": "approval:update",
    "approval.template.suggest": "approval:generate",
    "approval.template.references": "approval:references",
    "approval.template.publish": "approval:publish",
    "approval.template.describe": "approval:describe",
  },
};
