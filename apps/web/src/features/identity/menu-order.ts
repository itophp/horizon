import { queryOptions, useQuery } from "@tanstack/react-query";
import { runtimeRead } from "@/lib/capabilities";
import type { AuthenticatedProfile } from "./auth";

export const menuOrderQueryKey = ["menu-order"] as const;

export function menuOrderOptions(session: AuthenticatedProfile) {
  return queryOptions({
    queryKey: [
      ...menuOrderQueryKey,
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
    ],
    enabled: session.permissions.includes("navigation.menu.read"),
    queryFn: async ({ signal }) => {
      const result = (await runtimeRead(
        "navigation.menu.read",
        {},
        signal,
      )) as { items?: { key: string }[] };
      return (result.items ?? [])
        .map((item) => item.key)
        .filter((key): key is string => typeof key === "string");
    },
    retry: false,
    staleTime: 60_000,
  });
}

export function useMenuOrder(session: AuthenticatedProfile) {
  return useQuery(menuOrderOptions(session));
}

// Saved positions come first. New menus retain their default relative order.
export function sortByMenuOrder<T>(
  items: T[],
  order: readonly string[] | undefined,
  keyOf: (item: T) => string | undefined,
): T[] {
  if (!order?.length) return items;
  const position = new Map(order.map((key, index) => [key, index]));
  const ranked = items.map((item, index) => ({
    item,
    position: position.get(keyOf(item) ?? ""),
    index,
  }));
  return ranked
    .sort((left, right) => {
      if (
        left.position !== undefined &&
        right.position !== undefined &&
        left.position !== right.position
      ) {
        return left.position - right.position;
      }
      if (
        left.position !== undefined &&
        right.position !== undefined &&
        left.position === right.position
      ) {
        return left.index - right.index;
      }
      if (left.position !== undefined) return -1;
      if (right.position !== undefined) return 1;
      return left.index - right.index;
    })
    .map((entry) => entry.item);
}
