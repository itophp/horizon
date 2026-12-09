import { queryOptions, useQuery } from "@tanstack/react-query";
import { runtimeRead } from "@/lib/capabilities";
import {
  runtimeApplicationV2Schema,
  type RuntimeApplicationV2,
} from "@/api/generated/runtime";
import type { AuthenticatedProfile } from "@/features/identity/auth";
import { z } from "zod";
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
  applications: readonly RuntimeApplicationV2[],
  pathname: string,
) {
  for (const application of applications) {
    const pages = application.protocol?.pages ?? [];
    for (const page of [...pages].sort(
      (a, b) => routeScore(b.route) - routeScore(a.route),
    )) {
      const match = matchPath({ path: page.route, end: true }, pathname);
      if (match) return { application, page, match };
    }
  }
}
export function applicationCatalogOptions(session: AuthenticatedProfile) {
  return queryOptions({
    queryKey: [
      "runtime-catalog",
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
    ],
    queryFn: async ({ signal }) =>
      z
        .object({ items: z.array(runtimeApplicationV2Schema) })
        .parse(await runtimeRead("application.runtime.list", {}, signal)),
    // Existing deployments still publish the retired statistics application.
    select: (catalog) => ({
      items: catalog.items.filter(
        (application) => application.id !== "analytics",
      ),
    }),
    retry: false,
  });
}

export function useApplicationCatalog(
  session: AuthenticatedProfile,
  { poll = false } = {},
) {
  return useQuery({
    ...applicationCatalogOptions(session),
    enabled: useWorkspaceActive(),
    refetchInterval: poll ? 15000 : false,
  });
}
