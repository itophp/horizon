import { useEffect, useRef, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { SidebarFooter } from "@/components/ui/sidebar";
import { ConsoleMenuLink } from "./console-menu-link";
import { activeConsoleMenu, groupMenus, type MenuLink } from "./console-menus";

export function ConsoleNavigation({
  links,
  pathname,
  accountCount,
  catalogReady,
  systemFooter,
  children,
}: {
  links: readonly MenuLink[];
  pathname: string;
  accountCount: number;
  catalogReady: boolean;
  systemFooter?: ReactNode;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const active = activeConsoleMenu(links, pathname);
  const sidebar = useRef<HTMLElement>(null);
  // Keep the current scroll position for nearby pages. A deep link or a
  // search hit may select a row far beyond the visible part of a long list.
  useEffect(() => {
    sidebar.current
      ?.querySelector<HTMLAnchorElement>('a[aria-current="page"]')
      ?.scrollIntoView?.({ block: "nearest" });
  }, [active?.to, active?.domain, active?.group]);
  // Dedicated routes outside the menu keep the console's system-first selection.
  const domain =
    active ?? links.find((link) => link.workspace === "system") ?? links[0];
  const groups = groupMenus(
    links.filter((link) => link.domain === domain?.domain),
    "group",
  );

  return (
    <>
      {domain?.domainLabel && (
        <div className="console-domain" title={domain.domainLabel}>
          {domain.domainIcon && <domain.domainIcon size={17} aria-hidden />}
          <span>{domain.domainLabel}</span>
        </div>
      )}
      <nav
        ref={sidebar}
        id="console-navigation"
        className="console-nav"
        aria-label={t("navigation:main")}
      >
        {groups.map((items) => (
          <section key={items[0].menuKey} aria-label={items[0].groupLabel}>
            {items[0].groupLabel && <h2>{items[0].groupLabel}</h2>}
            {items.map((link) => (
              <ConsoleMenuLink
                key={link.menuKey}
                link={link}
                primary={link !== active}
                accountCount={
                  link.to === "/accounts" ? accountCount : undefined
                }
              />
            ))}
          </section>
        ))}
        {catalogReady && groups.length === 0 && (
          <p className="console-nav-empty">
            {t("navigation:noWorkspaceMenus")}
          </p>
        )}
      </nav>
      <SidebarFooter className="sidebar-bottom px-0">
        {domain?.workspace === "system" && systemFooter}
        {children}
      </SidebarFooter>
    </>
  );
}
