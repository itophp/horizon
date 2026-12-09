import type { SessionProfile } from "@/api/generated/models";
import { z } from "zod";

const storageKey = "baseline.console-menus.v1";
const menuSchema = z.object({
  to: z.string().regex(/^\/(?!\/)[^\s\\?#]*$/u),
  menuKey: z.string(),
  labelKey: z.string(),
  localizedLabel: z.object({ en: z.string(), zhCN: z.string() }).optional(),
  iconKey: z.string(),
  workspace: z.enum(["applications", "system"]),
});
const snapshotSchema = z.object({
  scope: z.string(),
  menus: z.array(menuSchema),
});

export type ConsoleMenu = z.infer<typeof menuSchema>;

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

export function readConsoleMenus(scope: string | undefined) {
  if (!scope) return undefined;
  try {
    const raw = localStorage.getItem(storageKey);
    const snapshot = raw && snapshotSchema.safeParse(JSON.parse(raw));
    if (snapshot && snapshot.success && snapshot.data.scope === scope)
      return snapshot.data.menus;
  } catch {
    // Unavailable or damaged browser storage is a cache miss.
  }
}

export function saveConsoleMenus(
  scope: string | undefined,
  menus: ConsoleMenu[],
) {
  if (!scope) return;
  // Parse the display projection to strip live badge and provider definitions.
  const snapshot = snapshotSchema.safeParse({ scope, menus });
  if (!snapshot.success) return;
  try {
    localStorage.setItem(storageKey, JSON.stringify(snapshot.data));
  } catch {
    // Private browsing and quota errors must not block navigation.
  }
}

export function clearConsoleMenus(scope: string | undefined) {
  if (!readConsoleMenus(scope)) return;
  try {
    localStorage.removeItem(storageKey);
  } catch {
    // Storage may be unavailable.
  }
}
