import type { SessionProfile } from "@/api/generated/models";

export const storageKey = "baseline.console-menus.v2";

export function consoleMenuScope(session: SessionProfile) {
  if (!session.account || !session.authorizationVersion) return undefined;
  return JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
  ]);
}

// Revocation only needs the scope, never the menus or the Runtime schema.
export function clearConsoleMenus(scope: string | undefined) {
  if (!scope) return;
  try {
    const raw = localStorage.getItem(storageKey);
    if (raw && JSON.parse(raw)?.scope === scope)
      localStorage.removeItem(storageKey);
  } catch {
    // Unavailable or damaged browser storage is a cache miss.
  }
}
