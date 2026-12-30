import { prepareConsole } from "@/i18n";
import { frontendExtensions } from "@/app/plugins/builtins";
import "@/features/capabilities/capability.css";
import { LoginPage } from "@/features/identity/login";
import { FederationCallbackPage } from "@/features/identity/federation-callback";
import { useSession } from "@/features/identity/auth";
import {
  AuthBoundary,
  RequireSession,
} from "@/features/identity/session-boundary";
import { useBranding } from "@/features/governance/branding";
import { sessionLandingPath } from "@/features/identity/session-navigation";
import {
  createBrowserRouter,
  Navigate,
  Outlet,
  replace,
  useSearchParams,
} from "react-router";
import { lazy, Suspense, type ComponentType } from "react";
import { useTranslation } from "react-i18next";
import { Loading } from "@/components/shared/feedback";
import { PageHeading } from "@/components/shared/page-heading";
import { RouteDocumentTitle } from "./document-title";

// Keep public authentication independent of the console. Each pending route
// owns its fallback so switching screens leaves the workspace mounted.
function lazyPage(load: () => Promise<ComponentType>) {
  const Page = lazy(async () => ({ default: await load() }));
  return function DeferredPage() {
    return (
      <Suspense fallback={<Loading />}>
        <Page />
      </Suspense>
    );
  };
}

const EmployeeSupplementPage = lazyPage(
  async () =>
    (await import("@/features/hr/supplement-page")).EmployeeSupplementPage,
);
const ConsoleLayout = lazyPage(async () => {
  const [layout] = await Promise.all([
    import("@/features/identity/layout"),
    prepareConsole(),
  ]);
  return layout.ConsoleLayout;
});
const HomePage = lazyPage(
  async () => (await import("@/features/identity/home")).HomePage,
);
const DynamicApplicationRoute = lazyPage(
  async () =>
    (await import("@/features/application-runtime/route"))
      .DynamicApplicationRoute,
);
const InstallationsPage = lazyPage(
  async () =>
    (await import("@/features/application-runtime/installations"))
      .InstallationsPage,
);
const ApplicationDesignPage = lazyPage(
  async () =>
    (await import("@/features/application-runtime/design-page"))
      .ApplicationDesignPage,
);
const AutomationView = lazyPage(
  async () => (await import("@/features/ai/automation-view")).AutomationView,
);
const LegacyAutomationRedirect = lazyPage(
  async () =>
    (await import("@/features/ai/automation-view")).LegacyAutomationRedirect,
);
const FilesPage = lazyPage(
  async () => (await import("@/features/governance/files")).FilesPage,
);
const FileDownloadPage = lazyPage(
  async () => (await import("@/features/governance/files")).FileDownloadPage,
);
const DocumentDownloadPage = lazyPage(
  async () =>
    (await import("@/features/governance/document-download"))
      .DocumentDownloadPage,
);
const NotificationsPage = lazyPage(
  async () =>
    (await import("@/features/governance/notifications")).NotificationsPage,
);
const NotificationDetailPage = lazyPage(
  async () =>
    (await import("@/features/governance/notifications"))
      .NotificationDetailPage,
);
const NotificationComposePage = lazyPage(
  async () =>
    (await import("@/features/governance/notification-compose"))
      .NotificationComposePage,
);
const TemporaryAccessPage = lazyPage(
  async () =>
    (await import("@/features/identity/temporary-access")).TemporaryAccessPage,
);
const CapabilityPlansPage = lazyPage(
  async () =>
    (await import("@/features/execution-plans/page")).CapabilityPlansPage,
);
const OrchestrationPage = lazyPage(
  async () => (await import("@/features/orchestration/page")).OrchestrationPage,
);
const Shell = lazyPage(async () => (await import("../layouts/shell")).Shell);
const Overview = lazyPage(
  async () => (await import("@/features/example/overview")).Overview,
);

function Architecture() {
  const { t } = useTranslation();
  return (
    <section className="page-intro">
      <PageHeading
        title={t("about.title")}
        includeHome={false}
        parents={[{ label: t("navigation:overview"), to: "/foundation" }]}
      />
      <div className="panel prose">
        <p>{t("about.contract")}</p>
        <p>{t("about.auth")}</p>
        <p>{t("about.generated")}</p>
      </div>
    </section>
  );
}
function NotFound() {
  const { t } = useTranslation();
  return <PageHeading title={t("notFound")} />;
}
function DefaultLanding() {
  const session = useSession();
  return <Navigate to={sessionLandingPath(session.portal, "/home")} replace />;
}
function McpCollaborationRoute() {
  const [params] = useSearchParams();
  return params.get("tab") === "outbound" ? (
    <Navigate to="/ai-settings?tab=outbound" replace />
  ) : (
    <DynamicApplicationRoute />
  );
}

function LegacyDesignRedirect() {
  const [params] = useSearchParams();
  const application = params.get("application");
  return (
    <Navigate
      to={
        application
          ? `/applications/design/${encodeURIComponent(application)}`
          : "/applications"
      }
      replace
    />
  );
}

function PublicAuthLayout() {
  const { t } = useTranslation();
  const brand = useBranding();
  return (
    <>
      <RouteDocumentTitle
        productName={brand.text("branding.name", t("admin:brand"))}
      />
      <Outlet />
    </>
  );
}

export const router = createBrowserRouter([
  { path: "/onboarding/supplement", element: <EmployeeSupplementPage /> },
  {
    element: <AuthBoundary />,
    children: [
      {
        element: <PublicAuthLayout />,
        children: [
          {
            path: "/login",
            element: <LoginPage />,
            handle: { titleKey: "admin:login.signIn" },
          },
          {
            path: "/sign-in/:application",
            element: <LoginPage />,
            handle: { titleKey: "admin:login.signIn" },
          },
          {
            path: "/login/oidc",
            element: <FederationCallbackPage />,
            handle: { titleKey: "admin:federation.title" },
          },
          {
            path: "/login/saml",
            element: <FederationCallbackPage protocol="saml" />,
            handle: { titleKey: "admin:federation.title" },
          },
        ],
      },
      {
        element: <RequireSession />,
        children: [
          {
            element: <ConsoleLayout />,
            children: [
              { path: "/", element: <DefaultLanding /> },
              {
                path: "/home",
                element: <HomePage />,
                handle: {
                  titleKey: "navigation:home",
                  keepMounted: true,
                  workspaceKey: "workbench",
                },
              },
              {
                path: "/applications",
                element: <InstallationsPage />,
                handle: { titleKey: "runtime:applications" },
              },
              {
                path: "/applications/design",
                element: <LegacyDesignRedirect />,
              },
              {
                path: "/applications/design/:applicationId",
                element: <ApplicationDesignPage />,
                handle: { titleKey: "runtime:design.heading" },
              },
              {
                path: "*",
                element: <DynamicApplicationRoute />,
                handle: { runtimePage: true },
              },
              { path: "/analytics", element: <DefaultLanding /> },
              {
                path: "/capabilities",
                element: <DynamicApplicationRoute />,
                handle: { runtimePage: true },
              },
              {
                path: "/capabilities/:name",
                handle: { titleKey: "capability:title" },
                element: <CapabilityPlansPage />,
              },
              {
                path: "/orchestration",
                handle: { titleKey: "orchestration:title", keepMounted: true },
                element: <OrchestrationPage />,
              },
              {
                path: "/ai",
                // Redirect before switching the shared workbench, so an old
                // automation link cannot unmount a live conversation.
                loader: ({ request }) => {
                  const url = new URL(request.url);
                  return url.searchParams.get("tab") === "automation"
                    ? replace(`/automation${url.search}`)
                    : null;
                },
                element: <HomePage />,
                handle: {
                  titleKey: "ai:title",
                  keepMounted: true,
                  workspaceKey: "workbench",
                },
              },
              {
                path: "/ai/automation",
                element: <AutomationView />,
                handle: { titleKey: "automation:heading" },
              },
              {
                path: "/ai/automation/:id",
                element: <AutomationView />,
                handle: { titleKey: "automation:details" },
              },
              {
                path: "/ai/automation/runs/:runId",
                element: <AutomationView />,
                handle: { titleKey: "automation:runDetails" },
              },
              {
                path: "/automation",
                element: <LegacyAutomationRedirect />,
                handle: { keepMounted: false },
              },
              {
                path: "/automation/:id",
                element: <LegacyAutomationRedirect />,
                handle: { keepMounted: false },
              },
              {
                path: "/automation/runs/:runId",
                element: <LegacyAutomationRedirect />,
                handle: { keepMounted: false },
              },
              ...frontendExtensions.routes,
              {
                path: "/departments",
                element: (
                  <Navigate to="/organizations?tab=departments" replace />
                ),
              },
              {
                path: "/permissions",
                loader: ({ request }) =>
                  new URL(request.url).searchParams.get("type") === "account"
                    ? replace("/accounts")
                    : null,
                element: <DynamicApplicationRoute />,
                handle: { runtimePage: true },
              },
              {
                path: "/roles",
                element: <Navigate to="/permissions?type=roles" replace />,
              },
              {
                path: "/settings",
                element: <DynamicApplicationRoute />,
                handle: { runtimePage: true },
              },
              {
                path: "/mcp",
                element: <McpCollaborationRoute />,
                handle: { runtimePage: true },
              },
              {
                path: "/mcp-settings",
                element: <Navigate to="/mcp?tab=remote" replace />,
              },
              {
                path: "/webmcp",
                element: <Navigate to="/mcp?tab=page" replace />,
              },
              {
                path: "/preferences",
                element: <DynamicApplicationRoute />,
                handle: { runtimePage: true },
              },
              {
                path: "/dictionaries",
                element: <Navigate to="/settings?tab=fields" replace />,
              },
              {
                path: "/attachments",
                element: <FilesPage />,
                handle: { titleKey: "governance:files" },
              },
              {
                path: "/files/:id",
                element: <FileDownloadPage />,
                handle: {
                  titleKey: "governance:attachment",
                  keepMounted: false,
                },
              },
              {
                path: "/documents/download/:id",
                element: <DocumentDownloadPage />,
                handle: { titleKey: "governance:download" },
              },
              {
                path: "/notifications",
                element: <NotificationsPage />,
                handle: { titleKey: "governance:notificationCenter" },
              },
              {
                path: "/notifications/compose",
                element: <NotificationComposePage />,
                handle: {
                  titleKey: "governance:composeNotification",
                  keepMounted: true,
                },
              },
              {
                path: "/notifications/:id",
                element: <NotificationDetailPage />,
                handle: {
                  titleKey: "governance:systemNotification",
                  keepMounted: false,
                },
              },
              {
                path: "/temporary-access",
                element: <TemporaryAccessPage />,
                handle: { titleKey: "admin:temporary.title" },
              },
            ],
          },
        ],
      },
    ],
  },
  {
    element: (
      <>
        <RouteDocumentTitle />
        <Shell />
      </>
    ),
    children: [
      {
        path: "/foundation",
        element: <Overview />,
        handle: { titleKey: "navigation:overview" },
      },
      {
        path: "/architecture",
        element: <Architecture />,
        handle: { titleKey: "common:about.title" },
      },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
