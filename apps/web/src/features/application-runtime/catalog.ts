import { queryOptions, useQuery } from "@tanstack/react-query";
import { runtimeRead } from "@/lib/capabilities";
import {
  runtimeBootstrapSchema,
  runtimeNavigationVersion,
  type RuntimeRoute,
} from "@/api/generated/runtime";
import type { AuthenticatedProfile } from "@/features/identity/auth";
import { useWorkspaceActive } from "./workspace";
import { matchPath } from "react-router";

function routeScore(path: string) {
  return path
    .split("/")
    .reduce(
      (score, segment) =>
        score + (segment.startsWith(":") ? 1 : segment ? 10 : 0),
      0,
    );
}

export function matchApplicationPage(
  routes: readonly RuntimeRoute[],
  pathname: string,
) {
  for (const page of [...routes].sort(
    (a, b) => routeScore(b.route) - routeScore(a.route),
  )) {
    const match = matchPath({ path: page.route, end: true }, pathname);
    if (match) return { page, match };
  }
}

export const runtimeNavigationQueryKey = ["runtime-navigation"] as const;

export function runtimeNavigationOptions(session: AuthenticatedProfile) {
  return queryOptions({
    queryKey: [
      ...runtimeNavigationQueryKey,
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
    ],
    queryFn: async ({ signal }) =>
      runtimeBootstrapSchema.parse(
        await runtimeRead(
          "navigation.menu.read",
          {},
          signal,
          runtimeNavigationVersion,
        ),
      ),
    // Existing deployments still publish the retired statistics application.
    select: (catalog) => ({
      items: catalog.items.filter((item) => item.applicationId !== "analytics"),
      routes: catalog.routes.filter(
        (route) => route.applicationId !== "analytics",
      ),
    }),
    retry: false,
  });
}

export function useRuntimeNavigation(
  session: AuthenticatedProfile,
  { poll = false } = {},
) {
  return useQuery({
    ...runtimeNavigationOptions(session),
    enabled: useWorkspaceActive(),
    refetchInterval: poll ? 15000 : false,
  });
}
