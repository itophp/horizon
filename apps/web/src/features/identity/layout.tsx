import "./console-navigation.css";
import { Sidebar, SidebarProvider } from "@/components/ui/sidebar";
import { Button, buttonVariants } from "@/components/ui/button";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { canShowMenu } from "@/app/plugins/registry";
import { RouteDocumentTitle } from "@/app/router/document-title";
import { WebMcpProvider } from "@/features/webmcp/provider";
import { AssistantProvider } from "@/features/assistant/provider";
import { AssistantLauncher } from "@/features/assistant/widget";
import { PublishedLogo, useBranding } from "@/features/governance/branding";
import { NotificationBell } from "@/features/governance/notification-bell";
import { useConfiguration } from "@/features/governance/runtime";
import { RuntimeProvider } from "@/features/governance/runtime";
import { useState } from "react";
import {
  NavLink,
  Link,
  matchPath,
  useLocation,
  useNavigate,
} from "react-router";
import { useTranslation } from "react-i18next";
import {
  KeyRound,
  PanelLeft,
  House,
  Sun,
  Moon,
  Settings2,
  Boxes,
  Workflow,
} from "lucide-react";
import { changeLanguage } from "@/i18n";
import { useTheme } from "@/app/providers/theme";
import { useAuth, useSession } from "./auth";
import { ConsoleMenusContext, useConsoleMenus } from "./console-menus";
import { ConsoleAccount } from "./console-account";
import { ConsoleDirectory } from "./console-directory";
import { MenuVisitTracker } from "./menu-visit-tracker";
import { ActivityCapture } from "./activity-capture";
import { ConsoleNavigation } from "./console-navigation";
import { ConsoleSearchBox } from "./console-search";
import { BrandMark, EditorDialog, useAdminData, ErrorBanner } from "./shared";

export function ConsoleLayout() {
  const location = useLocation();
  const profile = useSession();
  // The personal home and workbench already host the shared assistant.
  const onAgentPage =
    !!matchPath("/home", location.pathname) ||
    /^\/ai(\/|$)/.test(location.pathname);
  return (
    <RuntimeProvider>
      <WebMcpProvider>
        <AssistantProvider>
          <ActivityCapture
            key={`${profile.tenantId}:${profile.account.id}:${profile.identityBindingId}`}
            enabled={profile.permissions.includes("memory.activity.collect")}
          />
          <AdminLayout />
          {!onAgentPage && <AssistantLauncher />}
        </AssistantProvider>
      </WebMcpProvider>
    </RuntimeProvider>
  );
}
export function AdminLayout() {
  const { t, i18n } = useTranslation();
  const config = useConfiguration();
  const brand = useBranding();
  const session = useSession();
  const auth = useAuth();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const { theme, toggle } = useTheme();
  const { data } = useAdminData();
  const accountProfile = data.accounts.find(
    (account) => account.id === session.account.id,
  );
  const displayName = accountProfile?.fullName || session.account.username;
  const [collapsed, setCollapsed] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [logoutError, setLogoutError] = useState<unknown>(null);
  const home = !!matchPath("/home", pathname);
  const catalog = useConsoleMenus(session);
  const { links: sidebarLinks, routes, catalogReady, hasRuntimePage } = catalog;
  const productName = String(config.value("branding.name", t("admin:brand")));
  const advancedLinks = [
    {
      to: "/capabilities",
      label: t("capability:nav"),
      icon: Boxes,
      permissions: ["example.record.list", "execution.plan.list"],
    },
    {
      to: "/orchestration",
      label: t("orchestration:nav"),
      icon: Workflow,
      permissions: ["orchestration.workflow.list"],
    },
  ];
  const permitted = (link: { permissions: readonly string[] }) =>
    canShowMenu(link.permissions, session.permissions);
  const profileMenu = (
    <ConsoleAccount
      home={home}
      displayName={displayName}
      email={accountProfile?.email}
      onSignOut={() => {
        setLogoutError(null);
        void auth
          .signOut()
          .then(() => navigate("/login", { replace: true }))
          .catch(setLogoutError);
      }}
    />
  );
  const brandLink = (
    <Link to="/home" className="console-brand" aria-label={productName}>
      <PublishedLogo />
      <BrandMark />
      <div>
        <strong>{productName}</strong>
        <span>{brand.text("branding.tagline", t("admin:subtitle"))}</span>
      </div>
    </Link>
  );
  return (
    <ConsoleMenusContext value={catalog}>
      <div
        className={`admin-app ${home ? "home-layout" : collapsed ? "navigation-collapsed" : ""}`}
      >
        <RouteDocumentTitle productName={productName} routes={routes} />
        <a href="#admin-content" className="skip-link">
          {t("navigation:skip")}
        </a>
        <SidebarProvider className="console-frame" open={!collapsed}>
          {!home && (
            <Sidebar
              collapsible="none"
              role="complementary"
              className="console-sidebar w-full"
            >
              {brandLink}
              <ConsoleNavigation
                links={sidebarLinks}
                pathname={pathname}
                accountCount={data.accounts.length}
                catalogReady={catalogReady}
                systemFooter={
                  advancedLinks.some(permitted) && (
                    <Button
                      variant="ghost"
                      className="sidebar-guide"
                      aria-label={t("admin:nav.advanced")}
                      title={t("admin:nav.advanced")}
                      onClick={() => setAdvancedOpen(true)}
                    >
                      <Settings2 size={16} aria-hidden />
                      <span>{t("admin:nav.advanced")}</span>
                    </Button>
                  )
                }
              >
                {profileMenu}
              </ConsoleNavigation>
            </Sidebar>
          )}
          <div className="console-main">
            <header className="console-topbar">
              {home ? (
                brandLink
              ) : (
                <Button
                  variant="ghost"
                  className="icon-button sidebar-toggle"
                  onClick={() => setCollapsed((value) => !value)}
                  aria-label={t("admin:actions.collapse")}
                  aria-controls="console-navigation"
                  aria-pressed={collapsed}
                >
                  <PanelLeft size={17} />
                </Button>
              )}
              <ConsoleDirectory
                key={pathname}
                pathname={pathname}
                catalog={catalog}
              />
              {!home && (
                <Link
                  to="/home"
                  className={buttonVariants({ variant: "ghost", size: "icon" })}
                  aria-label={t("navigation:home")}
                  title={t("navigation:home")}
                >
                  <House aria-hidden />
                </Link>
              )}
              <ConsoleSearchBox data={data} links={sidebarLinks} />
              <div className="topbar-actions">
                <NavLink
                  to="/temporary-access"
                  className={`${buttonVariants({ variant: "outline", size: "icon-sm" })} topbar-temporary-access`}
                  aria-label={t("admin:temporary.create")}
                  title={t("admin:temporary.create")}
                >
                  <KeyRound aria-hidden="true" />
                </NavLink>
                <NotificationBell />
                <ChoiceSelect
                  aria-label={t("common:language")}
                  value={i18n.resolvedLanguage ?? "en"}
                  onChange={(nextValue) => {
                    void changeLanguage(nextValue);
                  }}
                  options={[
                    { value: "en", label: t("admin:locale.en") },
                    { value: "zh-CN", label: t("admin:locale.zh") },
                  ]}
                />
                <Button
                  variant="ghost"
                  className="icon-button"
                  onClick={toggle}
                  aria-label={t("admin:theme.toggle")}
                  title={
                    theme === "dark"
                      ? t("admin:theme.light")
                      : t("admin:theme.dark")
                  }
                >
                  {theme === "dark" ? <Sun size={17} /> : <Moon size={17} />}
                </Button>
                {hasRuntimePage("/preferences") && (
                  <Button
                    variant="ghost"
                    className="icon-button"
                    onClick={() => navigate("/preferences")}
                    aria-label={t("governance:preferences")}
                  >
                    <Settings2 size={17} />
                  </Button>
                )}
                {home && profileMenu}
              </div>
            </header>
            <main className="console-content" id="admin-content">
              {!!logoutError && <ErrorBanner error={logoutError} />}
              <MenuVisitTracker>
                <WorkspaceHost />
              </MenuVisitTracker>
            </main>
            <footer className="console-footer">
              <span>{brand.text("branding.footer", t("admin:footer"))}</span>
              <span>
                <i />
                {t("admin:overview.scopeNote")}
              </span>
            </footer>
          </div>
        </SidebarProvider>
        <EditorDialog
          open={advancedOpen}
          onOpenChange={setAdvancedOpen}
          title={t("admin:nav.advanced")}
          description={t("admin:nav.advancedDescription")}
        >
          <div className="access-guide">
            {advancedLinks.filter(permitted).map((link) => (
              <div key={link.to}>
                <link.icon size={17} />
                <Link to={link.to} onClick={() => setAdvancedOpen(false)}>
                  {link.label}
                </Link>
              </div>
            ))}
          </div>
        </EditorDialog>
      </div>
    </ConsoleMenusContext>
  );
}
