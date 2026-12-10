import { useEffect } from "react";
import { useLocation, useMatches } from "react-router";
import { useTranslation } from "react-i18next";
import type { RuntimeRoute } from "@/api/generated/runtime";
import { matchApplicationPage } from "@/features/application-runtime/catalog";

export function RouteDocumentTitle({
  productName,
  routes,
}: {
  productName?: string;
  routes?: readonly RuntimeRoute[];
}) {
  const { t, i18n } = useTranslation();
  const handle = useMatches().at(-1)?.handle;
  const { pathname } = useLocation();
  const product = productName?.trim() || t("admin:brand");
  let pageTitle = "";

  if (handle && typeof handle === "object") {
    if ("titleKey" in handle && typeof handle.titleKey === "string") {
      pageTitle = t(handle.titleKey);
    } else if ("runtimePage" in handle && handle.runtimePage && routes) {
      const route = matchApplicationPage(routes, pathname);
      if (route) {
        const { titleKey, title: message } = route.page;
        const locale = i18n.language === "zh-CN" ? "zhCN" : "en";
        pageTitle =
          message?.[locale] ??
          message?.en ??
          t(titleKey, { ns: "runtime", defaultValue: "" });
      }
    }
  }

  const title = pageTitle.trim() ? `${pageTitle.trim()} · ${product}` : product;
  useEffect(() => {
    document.title = title;
  }, [title]);

  return null;
}
