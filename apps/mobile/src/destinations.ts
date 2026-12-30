import type { RuntimeRoute } from "@/api/generated/runtime";
import { matchApplicationPage } from "@/features/application-runtime/catalog";

export const feeds = {
  pending: "approval.inbox-pending",
  processed: "approval.inbox-processed",
  cc: "approval.inbox-cc",
  sent: "approval.request-list",
} as const;

export type Feed = keyof typeof feeds;
export const boxes = Object.keys(feeds) as Feed[];
const parents = new Map([
  ["approval.inbox-pending-detail", feeds.pending],
  ["approval.inbox-processed-detail", feeds.processed],
  ["approval.inbox-cc-detail", feeds.cc],
  ["approval.instances", feeds.sent],
  ["approval.apply", "approval.available"],
]);

// The tenant's navigation determines availability. Only the everyday approval
// pages may be mounted, even when the account also has designer permissions.
export function destinations(
  routes: readonly RuntimeRoute[],
  pathname: string,
) {
  const match = matchApplicationPage(routes, pathname);
  const approval = routes.filter((route) => route.applicationId === "approval");
  const page =
    match?.page.applicationId === "approval" ? match.page : undefined;
  const id = page?.pageId ?? "";
  const box = boxes.find((key) => feeds[key] === id);
  const link = (pageId: string) =>
    approval.find((route) => route.pageId === pageId)?.route;
  const list = (key: Feed) => link(feeds[key]);
  const available = boxes.filter((key) => !!list(key));
  const apply = link("approval.available");
  const landing = available.length ? list(available[0]) : apply;
  const parent = parents.get(id);
  return {
    id,
    box,
    apply,
    available,
    list,
    landing,
    allowed: !!box || id === "approval.available" || !!parent,
    backTo: parent && link(parent),
  };
}
export type Destinations = ReturnType<typeof destinations>;
