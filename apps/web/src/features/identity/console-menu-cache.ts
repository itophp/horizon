import { storageKey } from "./console-menu-scope";
import {
  runtimeLocaleMessageSchema,
  runtimeMenuPositionSchema,
} from "@/api/generated/runtime";
import { z } from "zod";

const menuSchema = z.object({
  to: z.string().regex(/^\/(?!\/)[^\s\\?#]*$/u),
  menuKey: z.string(),
  applicationLabelKey: z.string(),
  applicationLabel: runtimeLocaleMessageSchema.optional(),
  labelKey: z.string(),
  localizedLabel: runtimeLocaleMessageSchema.optional(),
  iconKey: z.string(),
  position: runtimeMenuPositionSchema.optional(),
});
const snapshotSchema = z.object({
  scope: z.string(),
  menus: z.array(menuSchema),
});

export type ConsoleMenu = z.infer<typeof menuSchema>;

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
