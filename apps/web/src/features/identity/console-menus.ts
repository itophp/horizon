import { useEffect, useMemo, type ComponentProps } from "react";
import { useTranslation } from "react-i18next";
import {
  BookOpen,
  Boxes,
  Building2,
  Clock,
  KeyRound,
  LayoutDashboard,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Users,
} from "lucide-react";
import { platformMenus, type RuntimeMenuItem } from "@/api/generated/runtime";
import { ApiError } from "@/api/client/request";
import { canShowMenu } from "@/app/plugins/registry";
import { useRuntimeNavigation } from "@/features/application-runtime/catalog";
import type { AuthenticatedProfile } from "./auth";
import type { ConsoleMenuLink } from "./console-menu-link";
import { isConsoleMenuRoute } from "./console-menu-visibility";
import {
  clearConsoleMenus,
  consoleMenuScope,
  readConsoleMenus,
  saveConsoleMenus,
  type ConsoleMenu,
} from "./console-menu-cache";

const systemMenuApplications = new Set([
  "accounts",
  "organizations",
  "permissions",
  "ai-settings",
  "system-settings",
  "account-security",
  "iam-governance",
  "personal-preferences",
  "agent-collaboration",
  "capabilities",
]);

const runtimeIcons = new Map<string, typeof Boxes>([
  ["boxes", Boxes],
  ["dashboard", LayoutDashboard],
  ["clock", Clock],
  ["users", Users],
  ["network", Building2],
  ["shield", KeyRound],
  ["sparkles", Sparkles],
  ["book-open", BookOpen],
  ["sliders", SlidersHorizontal],
  ["settings", Settings2],
]);

type LiveMenu = ConsoleMenu & {
  badgeSource?: ComponentProps<typeof ConsoleMenuLink>["link"]["badgeSource"];
};
function fallbackMenus(permissions: readonly string[]): RuntimeMenuItem[] {
  return platformMenus
    .filter(
      (menu) =>
        !menu.requiresRuntimePage && canShowMenu(menu.permissions, permissions),
    )
    .map((menu) => ({
      ...menu,
      applicationId: "platform",
      applicationLabelKey: "admin:nav.management",
      sort: 0,
    }));
}

function accessDenied(error: unknown) {
  return (
    error instanceof ApiError &&
    (error.status === 401 || error.status === 403 || error.code === "forbidden")
  );
}

export function useConsoleMenus(session: AuthenticatedProfile) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language.startsWith("zh") ? "zhCN" : "en";
  const catalog = useRuntimeNavigation(session, { poll: true });
  const scope = consoleMenuScope(session);
  const snapshot = useMemo(() => readConsoleMenus(scope), [scope]);
  const catalogDenied = accessDenied(catalog.error);
  const data = catalogDenied ? undefined : catalog.data;
  const liveMenus = useMemo<LiveMenu[]>(
    () =>
      (data?.items ?? fallbackMenus(session.permissions))
        .filter((menu) => isConsoleMenuRoute(menu.route))
        .map((menu) => ({
          to: menu.route,
          menuKey: menu.key,
          labelKey: menu.labelKey,
          localizedLabel: menu.label,
          iconKey: menu.icon,
          workspace:
            menu.applicationId === "platform"
              ? menu.key === "platform/ai" || menu.key === "platform/knowledge"
                ? "applications"
                : "system"
              : systemMenuApplications.has(menu.applicationId)
                ? "system"
                : "applications",
          badgeSource: menu.badgeSource && {
            ...menu.badgeSource,
            applicationId: menu.applicationId,
            localizedLabel: menu.badgeSource.label?.[locale],
          },
        })),
    [data, session.permissions, locale],
  );

  useEffect(() => {
    if (catalogDenied) clearConsoleMenus(scope);
    else if (data) saveConsoleMenus(scope, liveMenus);
  }, [data, catalogDenied, liveMenus, scope]);

  const menus: LiveMenu[] =
    (data || catalogDenied ? undefined : snapshot) ?? liveMenus;
  const links = useMemo(
    () =>
      menus.map((menu) => ({
        to: menu.to,
        menuKey: menu.menuKey,
        workspace: menu.workspace,
        label: menu.localizedLabel?.[locale] ?? t(menu.labelKey),
        icon: runtimeIcons.get(menu.iconKey) ?? Boxes,
        badgeSource: menu.badgeSource,
      })),
    [menus, locale, t],
  );
  return {
    links,
    routes: catalog.isError ? undefined : data?.routes,
    catalogReady: !!data || (!!snapshot && !catalogDenied),
    hasRuntimePage: (route: string) =>
      data?.routes.some((page) => page.route === route) ?? false,
  };
}
