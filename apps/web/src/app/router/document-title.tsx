import { useEffect } from "react";
import { useLocation, useMatches } from "react-router";
import { useTranslation } from "react-i18next";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { matchApplicationPage } from "@/features/application-runtime/catalog";

export function RouteDocumentTitle({
  productName,
  applications,
}: {
  productName?: string;
  applications?: readonly RuntimeApplicationV2[];
}) {
  const { t, i18n } = useTranslation();
  const handle = useMatches().at(-1)?.handle;
  const { pathname } = useLocation();
  const product = productName?.trim() || t("admin:brand");
  let pageTitle = "";

  if (handle && typeof handle === "object") {
    if ("titleKey" in handle && typeof handle.titleKey === "string") {
      pageTitle = t(handle.titleKey);
    } else if ("runtimePage" in handle && handle.runtimePage && applications) {
      const route = matchApplicationPage(applications, pathname);
      if (route) {
        const { titleKey } = route.page;
        const message = route.application.messages?.find(
          (entry) => entry.key === titleKey,
        );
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
