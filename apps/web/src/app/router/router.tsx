import { ApplicationDesignPage } from "@/features/application-runtime/design-page";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { frontendExtensions } from "@/app/plugins/builtins";
import { InstallationsPage } from "@/features/application-runtime/installations";

import { AiPage } from "@/features/ai/page";
import {
  AutomationView,
  LegacyAutomationRedirect,
} from "@/features/ai/automation-view";
import "@/features/capabilities/capability.css";
import { FilesPage, FileDownloadPage } from "@/features/governance/files";
import { DocumentDownloadPage } from "@/features/governance/document-download";
import {
  NotificationsPage,
  NotificationDetailPage,
} from "@/features/governance/notifications";
import { NotificationComposePage } from "@/features/governance/notification-compose";
import { TemporaryAccessPage } from "@/features/identity/temporary-access";
import {
  AuthBoundary,
  RequireSession,
  AdminLayout,
} from "@/features/identity/layout";
import { LoginPage } from "@/features/identity/login";
import { FederationCallbackPage } from "@/features/identity/federation-callback";
import { useSession } from "@/features/identity/auth";
import { useBranding } from "@/features/governance/branding";
import { sessionLandingPath } from "@/features/identity/session-navigation";
import {
  createBrowserRouter,
  Navigate,
  Outlet,
  replace,
  useSearchParams,
} from "react-router";
import { lazy, Suspense } from "react";
import { useTranslation } from "react-i18next";
import { Loading } from "@/features/identity/shared";
import { Shell } from "../layouts/shell";
import { Overview } from "@/features/example/overview";
import { PageHeading } from "@/components/shared/page-heading";
import { RouteDocumentTitle } from "./document-title";
// The graph canvas pulls in React Flow and dagre, so the orchestration page is
// split out instead of inflating the first screen bundle.
const CapabilityPlansPage = lazy(() =>
  import("@/features/execution-plans/page").then((module) => ({
    default: module.CapabilityPlansPage,
  })),
);
const OrchestrationPage = lazy(() =>
  import("@/features/orchestration/page").then((module) => ({
    default: module.OrchestrationPage,
  })),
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
export function defaultLandingPath(permissions: readonly string[]) {
  return permissions.includes("assistant:use") ? "/ai" : "/account-security";
}
function DefaultLanding() {
  const session = useSession();
  return (
    <Navigate
      to={sessionLandingPath(
        session.portal,
        defaultLandingPath(session.permissions),
      )}
      replace
    />
  );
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

function WorkbenchRoute() {
  const [params] = useSearchParams();
  return params.get("tab") === "automation" ? (
    <LegacyAutomationRedirect />
  ) : (
    <AiPage />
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
            element: <AdminLayout />,
            children: [
              { path: "/", element: <DefaultLanding /> },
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
                element: (
                  <Suspense fallback={<Loading />}>
                    <CapabilityPlansPage />
                  </Suspense>
                ),
              },
              {
                path: "/orchestration",
                handle: { titleKey: "orchestration:title" },
                element: (
                  <Suspense fallback={<Loading />}>
                    <OrchestrationPage />
                  </Suspense>
                ),
              },
              {
                path: "/ai",
                element: <WorkbenchRoute />,
                handle: { titleKey: "ai:title" },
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
              { path: "/automation", element: <LegacyAutomationRedirect /> },
              {
                path: "/automation/:id",
                element: <LegacyAutomationRedirect />,
              },
              {
                path: "/automation/runs/:runId",
                element: <LegacyAutomationRedirect />,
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
                handle: { titleKey: "governance:attachment" },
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
                handle: { titleKey: "governance:composeNotification" },
              },
              {
                path: "/notifications/:id",
                element: <NotificationDetailPage />,
                handle: { titleKey: "governance:systemNotification" },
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
