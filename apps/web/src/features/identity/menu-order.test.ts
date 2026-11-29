import { describe, expect, it } from "vitest";
import { sortByMenuOrder } from "./menu-order";

type link = { to: string; menuKey?: string };

describe("sortByMenuOrder", () => {
  it("keeps the catalog order without a saved order", () => {
    const items: link[] = [
      { to: "/a", menuKey: "a/home" },
      { to: "/b", menuKey: "b/home" },
      { to: "/settings" },
    ];
    expect(sortByMenuOrder(items, undefined, (item) => item.menuKey)).toEqual(
      items,
    );
  });
  it("orders platform and application menus together", () => {
    const items: link[] = [
      { to: "/a", menuKey: "a/home" },
      { to: "/b", menuKey: "b/home" },
      { to: "/c", menuKey: "c/home" },
      { to: "/settings", menuKey: "platform/settings" },
    ];
    const ordered = sortByMenuOrder(
      items,
      ["platform/settings", "c/home", "a/home"],
      (item) => item.menuKey,
    );
    expect(ordered.map((item) => item.to)).toEqual([
      "/settings",
      "/c",
      "/a",
      "/b",
    ]);
  });
  it("keeps fixed entries in place when nothing is ordered", () => {
    const items: link[] = [{ to: "/settings" }, { to: "/ai" }];
    expect(
      sortByMenuOrder(items, ["missing/key"], (item) => item.menuKey),
    ).toEqual(items);
  });
});
