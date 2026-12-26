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
    [scopedPermissionModule("approval", "draft")]: "approval:applicationDraft",
    [scopedPermissionModule("approval", "instance")]: "approval:instancesTitle",
    [scopedPermissionModule("approval", "inbox")]:
      "approval:workspace.received",
    [scopedPermissionModule("approval", "attachment")]: "approval:attachments",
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
    "approval.template.available": "approval:applyTitle",
    "approval.draft.save": "approval:save",
    "approval.draft.evaluate": "approval:evaluateApproval",
    "approval.draft.get": "approval:applicationDraft",
    "approval.draft.suggest": "approval:suggestApplication",
    "approval.instance.preview": "approval:preview",
    "approval.instance.explain": "approval:explain",
    "approval.instance.submit": "approval:submit",
    "approval.instance.list": "approval:instancesTitle",
    "approval.inbox.list": "approval:feed.listPermission",
    "approval.inbox.get": "approval:feed.detailPermission",
    "approval.instance.get": "approval:detail",
    "approval.instance.refresh": "approval:refreshInstance",
    "approval.instance.summarize": "approval:summarize",
    "approval.attachment.get": "approval:download",
    "approval.attachment.upload": "approval:upload",
  },
};
