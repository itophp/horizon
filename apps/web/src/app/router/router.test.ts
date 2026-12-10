import { expect, it } from "vitest";
import { defaultLandingPath, router } from "./router";
import { sessionLandingPath } from "@/features/identity/session-navigation";
import { createMemoryRouter, matchRoutes } from "react-router";

it("lands on the AI workbench when the account holds the agent grant", () => {
  expect(
    defaultLandingPath(["assistant:use", "identity.accounts.admin.read"]),
  ).toBe("/ai");
});

it("opens account security for accounts without the workbench grant", () => {
  expect(defaultLandingPath([])).toBe("/account-security");
  expect(defaultLandingPath(["identity.accounts.admin.read"])).toBe(
    "/account-security",
  );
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
