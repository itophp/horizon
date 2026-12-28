import type { QueryClient, Query } from "@tanstack/react-query";
import type { AuthenticatedProfile } from "@/features/identity/auth";
import type { ProtocolEventOptions } from "./component-registry";
import type { ProtocolRuntimeContextValue } from "./runtime-context";

export function runtimeIdentity(session: AuthenticatedProfile) {
  return JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
    [...session.permissions].sort(),
  ]);
}

export async function invalidateRuntimeData(
  client: QueryClient,
  runtime: Pick<ProtocolRuntimeContextValue, "identity" | "application"> | null,
  capability?: string,
  refreshProviders?: ProtocolEventOptions["refreshProviders"],
) {
  const matches = ({ queryKey, meta }: Query) => {
    if (queryKey[0] !== "protocol-v3")
      return (
        capability !== undefined &&
        Array.isArray(meta?.refreshAfter) &&
        meta.refreshAfter.includes(capability)
      );
    if (!runtime || queryKey[1] !== runtime.identity) return false;
    // A plugin can expose several applications backed by the same records
    // (e.g. accounts, organizations and permissions).
    const { id, source } = runtime.application;
    if (queryKey[2] !== id && (!source || meta?.runtimeSource !== source))
      return false;
    if (!refreshProviders) return true;
    return (
      typeof meta?.runtimeProvider === "string" &&
      refreshProviders(
        meta.runtimeProvider,
        meta.runtimeInput as Record<string, unknown>,
      )
    );
  };
  // TanStack Query deduplicates the first pending read, even on invalidation.
  // Cancel it before refetching so a pre-write response cannot win the race.
  await client.cancelQueries({
    predicate: (query) =>
      query.state.fetchStatus !== "idle" &&
      query.state.data === undefined &&
      matches(query),
  });
  await client.invalidateQueries({ predicate: matches });
}
