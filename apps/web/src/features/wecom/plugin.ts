import type { FrontendPlugin } from "@/app/plugins/registry";
import en from "@/i18n/locales/en/wecom.json";
import zhCN from "@/i18n/locales/zh-CN/wecom.json";

export const wecomFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.wecom",
  routes: [],
  menus: [],
  translations: { en: { wecom: en }, "zh-CN": { wecom: zhCN } },
};
