import { useCallback, useLayoutEffect, useRef, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import { MenuPathContext } from "@/components/shared/page-heading";
import { recordMenuVisit } from "@/lib/capabilities";
import { navigationKey } from "@/features/application-runtime/catalog";
import { useSession } from "./auth";
import { activeConsoleMenu, useMenuCatalog } from "./console-menus";
import { MenuActivationContext } from "./menu-activation";

function isDocumentRefresh(pathname: string) {
  const navigation = performance.getEntriesByType?.("navigation")[0] as
    PerformanceNavigationTiming | undefined;
  return navigation?.type === "reload" && window.location.pathname === pathname;
}

export function MenuVisitTracker({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const session = useSession();
  const client = useQueryClient();
  const catalog = useMenuCatalog();
  const menu = activeConsoleMenu(catalog?.links ?? [], pathname);
  const exact = menu?.to === pathname;
  const key = exact && catalog?.routes ? menu.menuKey : undefined;
  const current = useRef<{ pathname: string; counted: boolean } | null>(null);
  const controller = useRef<AbortController | null>(null);
  const shortcutsVisible = useRef(false);
  const refreshShortcuts = useRef<(() => void) | null>(null);

  // Visits only change the ranking shared by Home and All menus. Coalesce
  // visits until one is visible, including a write that finishes after a move.
  useLayoutEffect(() => {
    shortcutsVisible.current = pathname === "/home" || !!catalog?.directoryOpen;
    if (shortcutsVisible.current) {
      refreshShortcuts.current?.();
      refreshShortcuts.current = null;
    }
  }, [pathname, catalog?.directoryOpen]);

  // Keep an in-flight write alive across ordinary page changes. Identity
  // changes cancel it and prevent a late result refreshing another catalog.
  useLayoutEffect(() => {
    const requests = new AbortController();
    controller.current = requests;
    return () => {
      requests.abort();
      refreshShortcuts.current = null;
    };
  }, [
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
  ]);
  useLayoutEffect(() => {
    if (current.current?.pathname !== pathname) {
      current.current = {
        pathname,
        counted: current.current === null && isDocumentRefresh(pathname),
      };
    }
  }, [pathname]);

  const activate = useCallback(() => {
    const entry = current.current;
    const signal = controller.current?.signal;
    if (
      !key ||
      !entry ||
      entry.pathname !== pathname ||
      entry.counted ||
      !signal ||
      signal.aborted
    )
      return;
    // StrictMode replays effects on the first mount. Wait until the real
    // subscription survives cleanup before spending the visit's one write.
    queueMicrotask(() => {
      if (signal.aborted || entry.counted) return;
      entry.counted = true;
      const queryKey = navigationKey(session);
      void recordMenuVisit(key, crypto.randomUUID(), signal)
        .then(() => {
          if (signal.aborted) return;
          const revision = client.getQueryState(queryKey)?.dataUpdateCount;
          const refresh = () => {
            if (
              !signal.aborted &&
              client.getQueryState(queryKey)?.dataUpdateCount === revision
            )
              void client.invalidateQueries({ queryKey, exact: true });
          };
          if (shortcutsVisible.current) refresh();
          else refreshShortcuts.current = refresh;
        })
        .catch(() => {
          // Never log a menu key, URL, record identifier or response payload.
          if (!signal.aborted) console.warn("Unable to record menu visit");
        });
    });
  }, [client, key, pathname, session]);

  const trail =
    menu?.domainLabel && menu.groupLabel
      ? [
          { label: menu.domainLabel },
          { label: menu.groupLabel },
          ...(!exact ? [{ label: menu.label, to: menu.to }] : []),
        ]
      : [];
  return (
    <MenuPathContext value={trail}>
      <MenuActivationContext value={activate}>{children}</MenuActivationContext>
    </MenuPathContext>
  );
}
