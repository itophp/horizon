import { useState } from "react";
import { queryOptions, useQuery } from "@tanstack/react-query";
import { runtimeRead } from "@/lib/capabilities";
import {
  type RuntimeBootstrap,
  type RuntimeRoute,
} from "@/api/generated/runtime";
import {
  isTransientQueryError,
  pollingInterval,
  readQueryData,
} from "@/lib/query-state";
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

// Both the catalog and the definition are shared by multiple pages. A
// transient failure can preserve an open page, never grant a new destination.
export function useVerifiedRuntimeTarget(
  target: string,
  query: { isSuccess: boolean; error: unknown },
) {
  const [opened, setOpened] = useState(query.isSuccess ? target : undefined);
  const verified =
    query.isSuccess ||
    (opened === target && isTransientQueryError(query.error));
  const next = verified ? target : undefined;
  if (opened !== next) setOpened(next);
  return verified;
}

export function navigationKey(session: AuthenticatedProfile) {
  return [
    ...runtimeNavigationQueryKey,
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
  ] as const;
}

// Existing deployments still publish the retired statistics application.
function visibleNavigation(catalog: RuntimeBootstrap | null) {
  if (!catalog) return undefined;
  return {
    ...catalog,
    items: catalog.items.filter((item) => item.applicationId !== "analytics"),
    routes: catalog.routes.filter(
      (route) => route.applicationId !== "analytics",
    ),
  };
}

export function runtimeNavigationOptions(session: AuthenticatedProfile) {
  return queryOptions({
    queryKey: navigationKey(session),
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, async () => {
        const { runtimeBootstrapSchema, runtimeNavigationVersion } =
          await import("@/api/generated/runtime");
        signal.throwIfAborted();
        return runtimeBootstrapSchema.parse(
          await runtimeRead(
            "navigation.menu.read",
            {},
            signal,
            runtimeNavigationVersion,
          ),
        );
      }),
    select: visibleNavigation,
    staleTime: 15_000,
    refetchOnWindowFocus: "always",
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
    // Only the shell checks for changes from other sessions. Local menu
    // edits and application lifecycle actions invalidate this key directly.
    refetchInterval: ({ state }) =>
      poll && pollingInterval(state.error, 60_000),
  });
}
