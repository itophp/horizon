import { Button } from "@/components/ui/button";
import { SidebarFooter } from "@/components/ui/sidebar";
import { Boxes, LayoutDashboard } from "lucide-react";
import { useState, type ComponentProps, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { matchPath } from "react-router";
import { ConsoleMenuLink } from "./console-menu-link";
import { isConsoleMenuRoute } from "./console-menu-visibility";

const workspaces = [
  { id: "applications", label: "navigation:applicationCenter", icon: Boxes },
  { id: "system", label: "navigation:systemWorkbench", icon: LayoutDashboard },
] as const;

type Workspace = (typeof workspaces)[number]["id"];
type WorkspaceLink = ComponentProps<typeof ConsoleMenuLink>["link"] & {
  workspace: Workspace;
};

export function ConsoleNavigation({
  links,
  pathname,
  accountCount,
  catalogReady,
  systemFooter,
  children,
}: {
  links: WorkspaceLink[];
  pathname: string;
  accountCount: number;
  catalogReady: boolean;
  systemFooter?: ReactNode;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const [selection, setSelection] = useState<Workspace>();
  const menuLinks = links.filter((link) => isConsoleMenuRoute(link.to));
  const activeLink = menuLinks.reduce<WorkspaceLink | undefined>(
    (best, link) => {
      return link.to.length > (best?.to.length ?? 0) &&
        matchPath({ path: link.to, end: false }, pathname)
        ? link
        : best;
    },
    undefined,
  );
  const defaultWorkspace = menuLinks.some((link) => link.workspace === "system")
    ? "system"
    : (menuLinks[0]?.workspace ?? "system");
  const workspace = selection ?? activeLink?.workspace ?? defaultWorkspace;
  const visibleLinks = menuLinks.filter((link) => link.workspace === workspace);

  return (
    <>
      <div
        className="console-workspaces"
        role="group"
        aria-label={t("navigation:workspace")}
      >
        {workspaces.map(({ id, label, icon: Icon }) => (
          <Button
            key={id}
            type="button"
            size="sm"
            variant={id === workspace ? "secondary" : "ghost"}
            aria-pressed={id === workspace}
            aria-label={t(label)}
            title={t(label)}
            aria-controls="console-navigation"
            onClick={() => setSelection(id)}
          >
            <Icon aria-hidden />
            <span>{t(label)}</span>
          </Button>
        ))}
      </div>
      <nav
        id="console-navigation"
        className="console-nav"
        aria-label={t("navigation:main")}
      >
        {visibleLinks.map((link) => (
          <ConsoleMenuLink
            key={link.menuKey}
            link={link}
            primary={link !== activeLink}
            accountCount={link.to === "/accounts" ? accountCount : undefined}
          />
        ))}
        {catalogReady && visibleLinks.length === 0 && (
          <p className="console-nav-empty">
            {t("navigation:noWorkspaceMenus")}
          </p>
        )}
      </nav>
      <SidebarFooter className="sidebar-bottom px-0">
        {workspace === "system" && systemFooter}
        {children}
      </SidebarFooter>
    </>
  );
}
