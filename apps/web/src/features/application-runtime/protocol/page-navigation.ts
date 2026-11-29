import { matchRoutes } from "react-router";
import type { TFunction } from "i18next";
import type { PageBreadcrumb } from "@/components/shared/page-heading";
import type { ApplicationV3, PageV3, ProtocolNode } from "./types";

export function runtimePageParents(
  application: ApplicationV3,
  page: PageV3,
  pathname: string,
  permissions: readonly string[],
  t: TFunction<"runtime">,
): PageBreadcrumb[] {
  const routes = application.pages.map((item) => ({
    path: item.route,
    page: item,
  }));
  if (matchRoutes(routes, pathname)?.[0]?.route.page.id !== page.id) return [];

  const segments = pathname.replace(/\/+$/, "").split("/");
  const parents: PageBreadcrumb[] = [];
  for (let depth = 2; depth < segments.length; depth++) {
    const to = segments.slice(0, depth).join("/");
    const parent = matchRoutes(routes, to)?.[0]?.route.page;
    if (
      parent &&
      parent.id !== page.id &&
      (!parent.permission ||
        parent.permission === "authenticated" ||
        permissions.includes(parent.permission))
    ) {
      parents.push({ label: t(parent.titleKey), to });
    }
  }
  return parents;
}

export function hasPageHeading(node: ProtocolNode): boolean {
  return (
    node.component?.kind === "page-heading" ||
    (node.layout?.children?.some(hasPageHeading) ?? false)
  );
}
