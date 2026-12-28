import { expect, it } from "vitest";
import { runtimeProtocolRoutes } from "@/api/generated/runtime";
import { router } from "@/app/router/router";
import { findWebMcpRoute, webMcpRoutes } from "./routes";

it("inventories every declared route and identifies parameterized pages", () => {
  function paths(routes: typeof router.routes): string[] {
    return routes.flatMap((route) => [
      ...(route.path ? [route.path] : []),
      ...(route.children ? paths(route.children) : []),
    ]);
  }
  expect(webMcpRoutes.map((route) => route.path).sort()).toEqual(
    [
      ...new Set([
        ...paths(router.routes),
        ...runtimeProtocolRoutes.map((route) => route.route),
      ]),
    ].sort(),
  );
  expect(findWebMcpRoute("/files/123")?.path).toBe("/files/:id");
  expect(findWebMcpRoute("/knowledge/123")).toMatchObject({
    path: "/knowledge/:id",
    permission: "knowledge.read",
    connected: false,
  });
  expect(findWebMcpRoute("/files/123")?.permission).toBe("file.content.read");
  expect(findWebMcpRoute("/documents/download/123")).toMatchObject({
    path: "/documents/download/:id",
    permission: "document.artifact.download",
    connected: false,
  });
  expect(findWebMcpRoute("/ai/automation/runs/9")).toMatchObject({
    path: "/ai/automation/runs/:runId",
    permission: "automation.run.get",
  });
  expect(findWebMcpRoute("/projects/7/tasks/9")?.path).toBe(
    "/projects/:projectId/tasks/:id",
  );
  expect(findWebMcpRoute("/login")?.connected).toBe(false);
  expect(findWebMcpRoute("/ai-settings")).toMatchObject({
    module: "ai-settings",
    permission: "ai.config.read",
  });
  expect(findWebMcpRoute("/files/123/other")).toBeUndefined();
});

it("disables WebMCP on the personal home and the retired statistics route", () => {
  expect(findWebMcpRoute("/home")?.connected).toBe(false);
  expect(findWebMcpRoute("/analytics")?.connected).toBe(false);
});

it("requires usage read permission and disables WebMCP on the AI usage route", () => {
  expect(findWebMcpRoute("/ai/usage")).toMatchObject({
    module: "ai",
    permission: "ai.usage.summary",
    connected: false,
  });
});
