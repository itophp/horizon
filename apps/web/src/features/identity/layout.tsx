import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Sidebar, SidebarProvider } from "@/components/ui/sidebar";
import { Button } from "@/components/ui/button";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { useApplicationCatalog } from "@/features/application-runtime/catalog";
import { platformMenus } from "@/api/generated/runtime";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { canShowMenu } from "@/app/plugins/registry";
import { WebMcpProvider } from "@/features/webmcp/provider";
import { AssistantProvider } from "@/features/assistant/provider";
import { AssistantLauncher } from "@/features/assistant/widget";
import { PublishedLogo, useBranding } from "@/features/governance/branding";
import { NotificationBell } from "@/features/governance/notifications";
import { useConfiguration } from "@/features/governance/runtime";
import { RuntimeProvider } from "@/features/governance/runtime";
import { useState } from "react";
import {
  Navigate,
  NavLink,
  Outlet,
  Link,
  useLocation,
  useNavigate,
} from "react-router";
import { useTranslation } from "react-i18next";
import {
  LayoutDashboard,
  Clock,
  Users,
  Building2,
  Network,
  ShieldCheck,
  KeyRound,
  PanelLeft,
  Sun,
  Moon,
  ChevronUp,
  LogOut,
  UserRound,
  Command,
  Settings2,
  SlidersHorizontal,
  Sparkles,
  BookOpen,
  Boxes,
  Workflow,
} from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu";
import { buttonVariants } from "@/components/ui/button";
import { changeLanguage } from "@/i18n";
import { useTheme } from "@/app/providers/theme";
import { AuthProvider, useAuth, useSession } from "./auth";
import { useMenuOrder, sortByMenuOrder } from "./menu-order";
import { ActivityCapture } from "./activity-capture";
import { ConsoleNavigation } from "./console-navigation";
import { ConsoleSearch } from "./console-search";
import {
  BrandMark,
  EditorDialog,
  initials,
  Loading,
  useAdminData,
  StatusBadge,
  ErrorBanner,
} from "./shared";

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

export function AuthBoundary() {
  return (
    <AuthProvider>
      <Outlet />
    </AuthProvider>
  );
}
export function RequireSession() {
  const location = useLocation();
  const auth = useAuth();
  if (auth.loading)
    return (
      <div className="auth-loading-page">
        <Loading />
      </div>
    );
  if (!auth.profile)
    return (
      <Navigate
        to="/login"
        state={{ returnTo: location.pathname + location.search }}
        replace
      />
    );
  // The floating helper and the AI workbench drive the same backend agent, so
  // the helper stays out of the way while the workbench itself is open.
  const onAgentPage = /^\/ai(\/|$)/.test(location.pathname);
  return (
    <RuntimeProvider>
      <WebMcpProvider
        key={`${auth.profile.tenantId}:${auth.profile.account.id}:${auth.profile.identityBindingId}:${auth.profile.csrfToken}`}
      >
        <AssistantProvider>
          <ActivityCapture
            key={`${auth.profile.tenantId}:${auth.profile.account.id}:${auth.profile.identityBindingId}`}
            enabled={auth.profile.permissions.includes(
              "memory.activity.collect",
            )}
          />
          <Outlet />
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
  const [search, setSearch] = useState("");
  const [profileOpen, setProfileOpen] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [logoutError, setLogoutError] = useState<unknown>(null);
  const applicationCatalog = useApplicationCatalog();
  const hasRuntimePage = (route: string) =>
    applicationCatalog.data?.items.some((application) =>
      application.protocol?.pages.some((page) => page.route === route),
    ) ?? false;
  const runtimeIcons: Record<string, typeof Boxes> = {
    boxes: Boxes,
    dashboard: LayoutDashboard,
    clock: Clock,
    users: Users,
    network: Building2,
    shield: KeyRound,
    sparkles: Sparkles,
    "book-open": BookOpen,
    sliders: SlidersHorizontal,
    settings: Settings2,
  };
  const catalogLinks = (applicationCatalog.data?.items ?? [])
    .filter((application) => application.id !== "automation")
    .flatMap((application) =>
      (application.navigation ?? []).flatMap((nav) => {
        const page = (application.protocol?.pages ?? application.pages).find(
          (page: { id: string; route: string }) => page.id === nav.pageId,
        );
        const provider =
          nav.badge &&
          application.protocol?.providers.find(
            (item) => item.id === nav.badge?.provider,
          );
        const localized = (key: string) =>
          application.messages?.find((message) => message.key === key)?.[
            i18n.language.startsWith("zh") ? "zhCN" : "en"
          ];
        if (page?.route === "/runtime-protocol") return [];
        return page?.route &&
          !page.route.split("/").some((segment) => segment.startsWith(":"))
          ? [
              {
                to: page.route,
                label: localized(nav.labelKey) ?? t(nav.labelKey),
                icon: runtimeIcons[nav.icon ?? "boxes"] ?? Boxes,
                permissions:
                  application.permission === "authenticated"
                    ? []
                    : [application.permission],
                menuKey: `${application.id}/${nav.pageId}`,
                workspace: systemMenuApplications.has(application.id)
                  ? ("system" as const)
                  : ("applications" as const),
                badgeSource:
                  nav.badge && provider
                    ? {
                        applicationId: application.id,
                        metadataVersion: application.metadataVersion,
                        badge: nav.badge,
                        provider,
                        localizedLabel: localized(nav.badge.labelKey),
                      }
                    : undefined,
              },
            ]
          : [];
      }),
    );
  const links = [
    ...catalogLinks,
    ...platformMenus
      .filter(
        (menu) =>
          (!menu.requiresRuntimePage || hasRuntimePage(menu.route)) &&
          !catalogLinks.some((link) => link.to === menu.route),
      )
      .map((menu) => ({
        to: menu.route,
        label: t(menu.labelKey),
        icon: runtimeIcons[menu.icon],
        permissions: menu.permissions,
        menuKey: menu.key,
        workspace:
          menu.key === "platform/ai" || menu.key === "platform/knowledge"
            ? ("applications" as const)
            : ("system" as const),
      })),
  ];
  // Menu entries are gated by the capability their page reads (the same grant
  // the Runtime page declares); the Gateway stays authoritative.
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
  const menuOrder = useMenuOrder();
  const permitted = (link: { permissions: readonly string[] }) =>
    canShowMenu(link.permissions, session.permissions);
  const sidebarLinks = sortByMenuOrder(
    links.filter(permitted),
    menuOrder.data,
    (link) => link.menuKey,
  );
  const matched = search.trim().toLowerCase();
  const results = matched
    ? [
        ...data.accounts
          .filter((item) =>
            `${item.fullName} ${item.username}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `a-${item.id}`,
            label: item.fullName,
            kind: t("admin:nav.accounts"),
            href: `/accounts?q=${encodeURIComponent(item.username)}`,
            icon: Users,
          })),
        ...data.organizations
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `o-${item.id}`,
            label: item.name,
            kind: t("admin:nav.organizations"),
            href: `/organizations?q=${encodeURIComponent(item.code)}`,
            icon: Building2,
          })),
        ...data.departments
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `d-${item.id}`,
            label: item.name,
            kind: t("admin:nav.departments"),
            href: `/departments?q=${encodeURIComponent(item.code)}`,
            icon: Network,
          })),
        ...data.roles
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `r-${item.id}`,
            label: item.name,
            kind: t("admin:nav.roles"),
            href: `/roles?q=${encodeURIComponent(item.code)}`,
            icon: ShieldCheck,
          })),
      ].slice(0, 7)
    : [];
  return (
    <div className={`admin-app ${collapsed ? "navigation-collapsed" : ""}`}>
      <a href="#admin-content" className="skip-link">
        {t("navigation:skip")}
      </a>
      <SidebarProvider className="console-frame" open={!collapsed}>
        <Sidebar
          collapsible="none"
          role="complementary"
          className="console-sidebar w-full"
        >
          <Link to="/" className="console-brand">
            <PublishedLogo />
            <BrandMark />
            <div>
              <strong>
                {String(config.value("branding.name", t("admin:brand")))}
              </strong>
              <span>{brand.text("branding.tagline", t("admin:subtitle"))}</span>
            </div>
          </Link>
          <ConsoleNavigation
            key={pathname}
            links={sidebarLinks}
            pathname={pathname}
            accountCount={data.accounts.length}
            catalogReady={applicationCatalog.isSuccess}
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
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    variant="ghost"
                    className="sidebar-profile"
                    aria-label={displayName}
                    title={displayName}
                  >
                    <Avatar className="person-avatar" aria-hidden>
                      <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
                        {initials(displayName)}
                      </AvatarFallback>
                    </Avatar>
                    <span className="sidebar-profile-name">{displayName}</span>
                    <ChevronUp className="size-3.5" aria-hidden />
                  </Button>
                }
              />
              <DropdownMenuContent align="start" side="top" sideOffset={6}>
                <DropdownMenuItem onClick={() => setProfileOpen(true)}>
                  <UserRound size={15} />
                  {t("admin:profile.title")}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={() => navigate("/account-security")}>
                  <KeyRound size={15} />
                  {t("admin:security.title")}
                </DropdownMenuItem>
                {hasRuntimePage("/iam-governance") && (
                  <DropdownMenuItem onClick={() => navigate("/iam-governance")}>
                    <KeyRound size={15} />
                    {t("admin:policy.title")}
                  </DropdownMenuItem>
                )}
                {hasRuntimePage("/mcp") && (
                  <DropdownMenuItem onClick={() => navigate("/mcp")}>
                    <Command size={15} />
                    {t("mcp:hub.nav")}
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem
                  onClick={() => {
                    setLogoutError(null);
                    void auth
                      .signOut()
                      .then(() => navigate("/login", { replace: true }))
                      .catch(setLogoutError);
                  }}
                >
                  <LogOut size={15} />
                  {t("admin:actions.signOut")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </ConsoleNavigation>
        </Sidebar>
        <div className="console-main">
          <header className="console-topbar">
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
            <ConsoleSearch
              value={search}
              onChange={setSearch}
              results={results}
            />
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
            </div>
          </header>
          <main className="console-content" id="admin-content">
            {!!logoutError && <ErrorBanner error={logoutError} />}
            <WorkspaceHost />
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
        open={profileOpen}
        onOpenChange={setProfileOpen}
        title={t("admin:profile.title")}
        description={t("admin:profile.session")}
      >
        <div className="profile-summary">
          <Avatar className="person-avatar tone-1">
            <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
              {initials(displayName)}
            </AvatarFallback>
          </Avatar>
          <h3>{displayName}</h3>
          {accountProfile?.email && <p>{accountProfile.email}</p>}
          <StatusBadge status={session.account.status} />
          {session.actingOrganizationName && (
            <dl>
              <div>
                <dt>{t("admin:fields.organization")}</dt>
                <dd>{session.actingOrganizationName}</dd>
              </div>
            </dl>
          )}
        </div>
      </EditorDialog>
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
  );
}
