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
import { sessionLandingPath } from "@/features/identity/session-navigation";
import { createBrowserRouter, Navigate, useSearchParams } from "react-router";
import { lazy, Suspense } from "react";
import { useTranslation } from "react-i18next";
import { Loading } from "@/features/identity/shared";
import { Shell } from "../layouts/shell";
import { Overview } from "@/features/example/overview";
import { PageHeading } from "@/components/shared/page-heading";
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

export const router = createBrowserRouter([
  {
    element: <AuthBoundary />,
    children: [
      { path: "/login", element: <LoginPage /> },
      { path: "/sign-in/:application", element: <LoginPage /> },
      { path: "/login/oidc", element: <FederationCallbackPage /> },
      {
        path: "/login/saml",
        element: <FederationCallbackPage protocol="saml" />,
      },
      {
        element: <RequireSession />,
        children: [
          {
            element: <AdminLayout />,
            children: [
              { path: "/", element: <DefaultLanding /> },
              { path: "/applications", element: <InstallationsPage /> },
              {
                path: "/applications/design",
                element: <LegacyDesignRedirect />,
              },
              {
                path: "/applications/design/:applicationId",
                element: <ApplicationDesignPage />,
              },
              { path: "*", element: <DynamicApplicationRoute /> },
              { path: "/analytics", element: <DefaultLanding /> },
              { path: "/capabilities", element: <DynamicApplicationRoute /> },
              {
                path: "/capabilities/:name",
                element: (
                  <Suspense fallback={<Loading />}>
                    <CapabilityPlansPage />
                  </Suspense>
                ),
              },
              {
                path: "/orchestration",
                element: (
                  <Suspense fallback={<Loading />}>
                    <OrchestrationPage />
                  </Suspense>
                ),
              },
              { path: "/ai", element: <WorkbenchRoute /> },
              { path: "/ai/automation", element: <AutomationView /> },
              { path: "/ai/automation/:id", element: <AutomationView /> },
              {
                path: "/ai/automation/runs/:runId",
                element: <AutomationView />,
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
                path: "/roles",
                element: <Navigate to="/permissions?type=roles" replace />,
              },
              { path: "/settings", element: <DynamicApplicationRoute /> },
              { path: "/mcp", element: <McpCollaborationRoute /> },
              {
                path: "/mcp-settings",
                element: <Navigate to="/mcp?tab=remote" replace />,
              },
              {
                path: "/webmcp",
                element: <Navigate to="/mcp?tab=page" replace />,
              },
              { path: "/preferences", element: <DynamicApplicationRoute /> },
              {
                path: "/dictionaries",
                element: <Navigate to="/settings?tab=fields" replace />,
              },
              { path: "/attachments", element: <FilesPage /> },
              { path: "/files/:id", element: <FileDownloadPage /> },
              {
                path: "/documents/download/:id",
                element: <DocumentDownloadPage />,
              },
              { path: "/notifications", element: <NotificationsPage /> },
              {
                path: "/notifications/compose",
                element: <NotificationComposePage />,
              },
              {
                path: "/notifications/:id",
                element: <NotificationDetailPage />,
              },
              { path: "/temporary-access", element: <TemporaryAccessPage /> },
            ],
          },
        ],
      },
    ],
  },
  {
    element: <Shell />,
    children: [
      { path: "/foundation", element: <Overview /> },
      { path: "/architecture", element: <Architecture /> },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
