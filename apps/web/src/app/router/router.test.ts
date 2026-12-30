import { expect, it } from "vitest";
import { router } from "./router";
import { sessionLandingPath } from "@/features/identity/session-navigation";
import { createMemoryRouter, matchRoutes } from "react-router";

it("discards read-only details and redirects but keeps editors and automatic downloads mounted", () => {
  for (const path of [
    "/notifications/123",
    "/files/42",
    "/automation",
    "/automation/42",
    "/automation/runs/42",
  ]) {
    expect(
      matchRoutes(router.routes, path)?.at(-1)?.route.handle,
    ).toMatchObject({
      keepMounted: false,
    });
  }
  for (const path of [
    "/notifications/compose",
    "/documents/download/42",
    "/projects/42",
    "/ai/automation/42",
    "/ai/automation/runs/42",
  ]) {
    expect(
      matchRoutes(router.routes, path)?.at(-1)?.route.handle?.keepMounted,
    ).not.toBe(false);
  }
});

it("registers the authenticated home outside runtime permission selection", () => {
  const home = matchRoutes(router.routes, "/home")?.at(-1)?.route;
  expect(home?.path).toBe("/home");
  expect(home?.handle).toEqual({
    titleKey: "navigation:home",
    keepMounted: true,
    workspaceKey: "workbench",
  });
  const workbench = matchRoutes(router.routes, "/ai")?.at(-1)?.route;
  expect(workbench?.path).toBe("/ai");
  expect(workbench?.element).toEqual(home?.element);
  expect(workbench?.handle).toEqual({
    titleKey: "ai:title",
    keepMounted: true,
    workspaceKey: "workbench",
  });
  expect(sessionLandingPath(undefined, "/home")).toBe("/home");
  expect(sessionLandingPath(undefined, "/projects/7")).toBe("/projects/7");
});

it("routes legacy automation links outside the retained workbench and preserves session links", async () => {
  const testRouter = createMemoryRouter(router.routes, {
    initialEntries: ["/home"],
  });
  try {
    await testRouter.navigate("/ai?session=existing");
    expect(testRouter.state.location.pathname).toBe("/ai");
    expect(testRouter.state.location.search).toBe("?session=existing");
    await testRouter.navigate("/ai?tab=automation&run=42&from=menu");
    expect(testRouter.state.location.pathname).toBe("/automation");
    expect(testRouter.state.location.search).toBe(
      "?tab=automation&run=42&from=menu",
    );
  } finally {
    testRouter.dispose();
  }
});

it("uses the default landing route for old analytics links", () => {
  const home = matchRoutes(router.routes, "/")?.at(-1)?.route;
  const legacy = matchRoutes(router.routes, "/analytics")?.at(-1)?.route;
  expect(home?.path).toBe("/");
  expect(legacy?.path).toBe("/analytics");
  expect(legacy?.element).toEqual(home?.element);
});

it("opens account management for the retired account permission tab", async () => {
  const testRouter = createMemoryRouter(router.routes, {
    initialEntries: ["/accounts"],
  });
  try {
    await testRouter.navigate("/permissions?type=account&id=4");
    expect(testRouter.state.location.pathname).toBe("/accounts");
    expect(testRouter.state.location.search).toBe("");
    await testRouter.navigate("/permissions?type=role&id=4");
    expect(testRouter.state.location.pathname).toBe("/permissions");
    expect(testRouter.state.location.search).toBe("?type=role&id=4");
  } finally {
    testRouter.dispose();
  }
});

it("opens account security for sessions with the retired supplier portal", () => {
  expect(sessionLandingPath("supplier-portal", "/ai")).toBe(
    "/account-security",
  );
  expect(sessionLandingPath("supplier", "/ai")).toBe("/supplier");
  expect(sessionLandingPath(undefined, "/ai")).toBe("/ai");
});
