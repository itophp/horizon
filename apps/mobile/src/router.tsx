import { lazy, Suspense } from "react";
import { Navigate, type RouteObject } from "react-router";
import { Loading } from "@/components/shared/feedback";
import {
  AuthBoundary,
  RequireSession,
} from "@/features/identity/session-boundary";
import { FederationCallbackPage } from "@/features/identity/federation-callback";
import { prepareConsole } from "@/i18n";
import { LoginPage } from "./login";
import { WeComLogin } from "./wecom-login";

const Shell = lazy(async () => {
  const [platform] = await Promise.all([
    import("./platform"),
    prepareConsole(),
  ]);
  return { default: platform.MobileShell };
});
const Platform = lazy(async () => ({
  default: (await import("./platform")).Platform,
}));
const Approvals = lazy(async () => ({
  default: (await import("./layout")).ApprovalLayout,
}));
const RuntimePage = lazy(async () => ({
  default: (await import("@/features/application-runtime/route"))
    .DynamicApplicationRoute,
}));

export const mobileRoutes: RouteObject[] = [
  { path: "/home", element: <Platform />, handle: { titleKey: "mobile:home" } },
  {
    path: "/me",
    element: <Platform profile />,
    handle: { titleKey: "mobile:profile" },
  },
  {
    element: <Approvals />,
    children: [
      {
        path: "/approval/*",
        handle: { runtimePage: true },
        element: (
          <Suspense fallback={<Loading />}>
            <RuntimePage />
          </Suspense>
        ),
      },
    ],
  },
  { path: "*", element: <Navigate to="/home" replace /> },
];

export const routes: RouteObject[] = [
  {
    element: <AuthBoundary />,
    children: [
      { path: "/login", element: <LoginPage /> },
      { path: "/login/wecom", element: <WeComLogin key="start" /> },
      {
        path: "/login/wecom/callback",
        element: <WeComLogin key="callback" callback />,
      },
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
            element: (
              <Suspense fallback={<Loading />}>
                <Shell />
              </Suspense>
            ),
            children: mobileRoutes,
          },
        ],
      },
    ],
  },
];
