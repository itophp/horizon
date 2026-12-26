import type { FrontendPlugin } from "@/app/plugins/registry";
import en from "@/i18n/locales/en/wecom.json";
import zhCN from "@/i18n/locales/zh-CN/wecom.json";

export const wecomFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.wecom",
  permissionModules: { wecom: "wecom:heading" },
  permissionActions: {
    "wecom.configuration.check": "wecom:check",
    "wecom.directory.check": "wecom:directory",
    "identity.wecomSync.preview": "wecom:preview",
    "identity.wecomSync.apply": "wecom:apply",
  },
  routes: [],
  menus: [],
  translations: { en: { wecom: en }, "zh-CN": { wecom: zhCN } },
};
