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
import {
  platformMenus,
  type RuntimeApplicationV2,
} from "@/api/generated/runtime";
import { ApiError } from "@/api/client/request";
import { canShowMenu } from "@/app/plugins/registry";
import { useApplicationCatalog } from "@/features/application-runtime/catalog";
import type { AuthenticatedProfile } from "./auth";
import type { ConsoleMenuLink } from "./console-menu-link";
import { isConsoleMenuRoute } from "./console-menu-visibility";
import { sortByMenuOrder, useMenuOrder } from "./menu-order";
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
const emptyCatalog: RuntimeApplicationV2[] = [];

function projectConsoleMenus(
  applications: RuntimeApplicationV2[],
  permissions: readonly string[],
  locale: "en" | "zhCN",
): LiveMenu[] {
  const catalogMenus = applications
    .filter((app) => app.id !== "automation")
    .flatMap((app) =>
      (app.navigation ?? []).flatMap((nav) => {
        const page = (app.protocol?.pages ?? app.pages).find(
          (item) => item.id === nav.pageId,
        );
        if (
          !page?.route ||
          page.route === "/runtime-protocol" ||
          page.route.split("/").some((segment) => segment.startsWith(":"))
        )
          return [];
        const provider =
          nav.badge &&
          app.protocol?.providers.find(
            (item) => item.id === nav.badge?.provider,
          );
        const badgeLabelKey = nav.badge?.labelKey;
        return [
          {
            to: page.route,
            labelKey: nav.labelKey,
            localizedLabel: app.messages?.find(
              (message) => message.key === nav.labelKey,
            ),
            iconKey: nav.icon ?? "boxes",
            permissions:
              app.permission === "authenticated" ? [] : [app.permission],
            menuKey: `${app.id}/${nav.pageId}`,
            workspace: systemMenuApplications.has(app.id)
              ? ("system" as const)
              : ("applications" as const),
            badgeSource:
              nav.badge && provider
                ? {
                    applicationId: app.id,
                    metadataVersion: app.metadataVersion,
                    badge: nav.badge,
                    provider,
                    localizedLabel: app.messages?.find(
                      (message) => message.key === badgeLabelKey,
                    )?.[locale],
                  }
                : undefined,
          },
        ];
      }),
    );
  const catalogRoutes = new Set(catalogMenus.map((menu) => menu.to));
  const runtimeRoutes = new Set(
    applications.flatMap(
      (app) => app.protocol?.pages.map((page) => page.route) ?? [],
    ),
  );
  const builtInMenus = platformMenus
    .filter(
      (menu) =>
        (!menu.requiresRuntimePage || runtimeRoutes.has(menu.route)) &&
        !catalogRoutes.has(menu.route),
    )
    .map((menu) => ({
      to: menu.route,
      labelKey: menu.labelKey,
      iconKey: menu.icon,
      permissions: menu.permissions,
      menuKey: menu.key,
      workspace:
        menu.key === "platform/ai" || menu.key === "platform/knowledge"
          ? ("applications" as const)
          : ("system" as const),
    }));
  return [...catalogMenus, ...builtInMenus].filter(
    (menu) =>
      isConsoleMenuRoute(menu.to) && canShowMenu(menu.permissions, permissions),
  );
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
  const catalog = useApplicationCatalog(session, { poll: true });
  const menuOrder = useMenuOrder(session);
  const scope = consoleMenuScope(session);
  const snapshot = useMemo(() => readConsoleMenus(scope), [scope]);
  const snapshotOrder = useMemo(
    () => snapshot?.map((menu) => menu.menuKey),
    [snapshot],
  );
  const catalogDenied = accessDenied(catalog.error);
  const applications = catalogDenied ? undefined : catalog.data?.items;
  const orderDenied = accessDenied(menuOrder.error);
  const order =
    !orderDenied && menuOrder.isEnabled
      ? (menuOrder.data ?? snapshotOrder)
      : undefined;
  const liveMenus = useMemo(
    () =>
      sortByMenuOrder(
        projectConsoleMenus(
          applications ?? emptyCatalog,
          session.permissions,
          locale,
        ),
        order,
        (menu) => menu.menuKey,
      ),
    [applications, session.permissions, locale, order],
  );
  const orderPending = menuOrder.isEnabled && menuOrder.isPending;

  useEffect(() => {
    if (catalogDenied) clearConsoleMenus(scope);
    else if (applications && !orderPending) saveConsoleMenus(scope, liveMenus);
  }, [applications, catalogDenied, liveMenus, orderPending, scope]);

  const menus: LiveMenu[] =
    (applications || catalogDenied ? undefined : snapshot) ?? liveMenus;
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
    applications: catalog.isError ? undefined : applications,
    catalogReady: !!applications || (!!snapshot && !catalogDenied),
    hasRuntimePage: (route: string) =>
      applications?.some((app) =>
        app.protocol?.pages.some((page) => page.route === route),
      ) ?? false,
  };
}
