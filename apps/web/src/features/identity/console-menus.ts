import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ComponentProps,
} from "react";
import { matchPath } from "react-router";
import { useTranslation } from "react-i18next";
import {
  BookOpen,
  Boxes,
  Building2,
  Clock,
  KeyRound,
  LayoutDashboard,
  Mail,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  Users,
} from "lucide-react";
import { platformMenus, type RuntimeMenuItem } from "@/api/generated/runtime";
import { isTransientQueryError } from "@/lib/query-state";
import { canShowMenu } from "@/app/plugins/registry";
import { useRuntimeNavigation } from "@/features/application-runtime/catalog";
import type { AuthenticatedProfile } from "./auth";
import type { ConsoleMenuLink } from "./console-menu-link";
import { isConsoleMenuRoute } from "./console-menu-visibility";
import { clearConsoleMenus, consoleMenuScope } from "./console-menu-scope";
import {
  readConsoleMenus,
  saveConsoleMenus,
  type ConsoleMenu,
} from "./console-menu-cache";

const runtimeIcons = new Map<string, typeof Boxes>([
  ["boxes", Boxes],
  ["grid", LayoutDashboard],
  ["dashboard", LayoutDashboard],
  ["clock", Clock],
  ["mail", Mail],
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

export function useConsoleMenus(session: AuthenticatedProfile) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language.startsWith("zh") ? "zhCN" : "en";
  const catalog = useRuntimeNavigation(session, { poll: true });
  const [directoryOpen, setDirectoryOpen] = useState(false);
  const scope = consoleMenuScope(session);
  const discard = catalog.isError && !isTransientQueryError(catalog.error);
  const snapshot = useMemo(
    () => (discard ? undefined : readConsoleMenus(scope)),
    [scope, discard],
  );
  const data = discard ? undefined : catalog.data;
  const liveMenus = useMemo<LiveMenu[]>(
    () =>
      (data?.items ?? fallbackMenus(session.permissions))
        .filter((menu) => isConsoleMenuRoute(menu.route))
        .map((menu) => ({
          to: menu.route,
          menuKey: menu.key,
          applicationLabelKey: menu.applicationLabelKey,
          applicationLabel: menu.applicationLabel,
          labelKey: menu.labelKey,
          localizedLabel: menu.label,
          iconKey: menu.icon,
          position: menu.position,
          badgeSource: menu.badgeSource && {
            ...menu.badgeSource,
            applicationId: menu.applicationId,
            localizedLabel: menu.badgeSource.label?.[locale],
          },
        })),
    [data, session.permissions, locale],
  );

  useEffect(() => {
    if (discard) clearConsoleMenus(scope);
    else if (data) saveConsoleMenus(scope, liveMenus);
  }, [data, discard, liveMenus, scope]);

  const menus: LiveMenu[] = (!data && snapshot) || liveMenus;
  const links = useMemo(
    () =>
      menus.map((menu) => ({
        to: menu.to,
        menuKey: menu.menuKey,
        applicationLabel:
          menu.applicationLabel?.[locale] || t(menu.applicationLabelKey),
        workspace: menu.position?.workspace,
        domain: menu.position?.domain,
        domainLabel:
          menu.position &&
          (menu.position.domainLabel[locale] ||
            t(menu.position.domainLabel.key)),
        domainIcon: menu.position && runtimeIcons.get(menu.position.domainIcon),
        group: menu.position?.group,
        groupLabel:
          menu.position &&
          (menu.position.groupLabel[locale] || t(menu.position.groupLabel.key)),
        label: menu.localizedLabel?.[locale] || t(menu.labelKey),
        icon: runtimeIcons.get(menu.iconKey) ?? Boxes,
        badgeSource: menu.badgeSource,
      })),
    [menus, locale, t],
  );
  const shortcuts = useMemo(() => {
    const byKey = new Map(links.map((link) => [link.menuKey, link]));
    return (data?.shortcuts ?? []).flatMap((key) => byKey.get(key) ?? []);
  }, [links, data?.shortcuts]);
  return {
    directoryOpen,
    setDirectoryOpen,
    links,
    shortcuts,
    error: catalog.error,
    retry: catalog.refetch,
    loading: catalog.isPending,
    routes: catalog.isError ? undefined : data?.routes,
    catalogReady: !!data || !!snapshot,
    hasRuntimePage: (route: string) =>
      data?.routes.some((page) => page.route === route) ?? false,
  };
}

export type MenuCatalog = ReturnType<typeof useConsoleMenus>;
export type MenuLink = MenuCatalog["links"][number];
export const ConsoleMenusContext = createContext<MenuCatalog | null>(null);
export function useMenuCatalog() {
  return useContext(ConsoleMenusContext);
}

export function activeConsoleMenu<T extends { to: string }>(
  links: readonly T[],
  pathname: string,
) {
  return links.reduce<T | undefined>(
    (best, link) =>
      link.to.length > (best?.to.length ?? 0) &&
      matchPath({ path: link.to, end: false }, pathname)
        ? link
        : best,
    undefined,
  );
}

export function matchesMenu(link: MenuLink, search: string) {
  return [
    link.label,
    link.domainLabel,
    link.groupLabel,
    link.applicationLabel,
  ].some((label) => label?.toLowerCase().includes(search));
}

// The catalog is already ordered. Keep that order even when a filter removes
// the first visible item in a group or a complete domain.
export function groupMenus(
  links: readonly MenuLink[],
  field: "domain" | "group",
) {
  const groups = new Map<string | undefined, MenuLink[]>();
  for (const link of links) {
    const group = groups.get(link[field]);
    if (group) group.push(link);
    else groups.set(link[field], [link]);
  }
  return [...groups.values()];
}
