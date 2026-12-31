import { runtimeProtocolRoutes } from "@/api/generated/runtime";

const runtimeRoutePolicy: Record<
  string,
  { module: string; permission?: string; connected?: boolean }
> = {
  "/capabilities": { module: "capability", permission: "example.record.list" },
  "/analytics": { module: "workspace", connected: false },
  "/ai-settings": { module: "ai-settings", permission: "ai.config.read" },
  "/ai/usage": { module: "ai", connected: false },
  "/mcp": { module: "development" },
  "/settings": {
    module: "governance",
    permission: "settings.workspace.read",
  },
  "/preferences": { module: "governance" },
  "/account-security": { module: "identity", connected: false },
  "/iam-governance": { module: "identity", connected: false },
  "/knowledge/:id": { module: "knowledge" },
};

const runtimeRoutes = runtimeProtocolRoutes
  // The standalone AI settings page owns this route in the WebMCP inventory.
  .filter((route) => route.pageId !== "system-settings.ai")
  .map((route) => {
    const policy = runtimeRoutePolicy[route.route];
    return {
      path: route.route,
      module: policy?.module ?? route.applicationId,
      permission:
        policy?.permission ??
        (route.permission === "authenticated" ? "" : route.permission),
      connected: policy?.connected ?? true,
    };
  });

// Route permissions are capability names: the grant the page's primary read or
// action needs. They mirror the permission the Runtime page declares.
// This inventory includes public routes even though the authenticated provider
// deliberately disconnects before entering them.
export const webMcpRoutes = [
  ...runtimeRoutes,
  {
    path: "/applications/design",
    module: "runtime",
    permission: "application.runtime.definition.propose",
    connected: true,
  },
  {
    path: "/applications/design/:applicationId",
    module: "runtime",
    permission: "application.runtime.definition.propose",
    connected: true,
  },
  {
    // The management page reads the installation catalog; it does not call
    // application.runtime.list, which is not a grantable permission point.
    path: "/applications",
    module: "runtime",
    permission: "application.runtime.installation.list",
    connected: true,
  },
  {
    path: "/mcp-settings",
    module: "development",
    permission: "",
    connected: true,
  },
  { path: "/", module: "workspace", permission: "", connected: true },
  { path: "/home", module: "workspace", permission: "", connected: true },
  {
    path: "/capabilities/:name",
    module: "capability",
    permission: "execution.plan.list",
    connected: true,
  },
  {
    path: "/orchestration",
    module: "orchestration",
    permission: "orchestration.workflow.list",
    connected: true,
  },
  {
    path: "/ai",
    module: "ai",
    permission: "assistant:use",
    connected: true,
  },
  // Automation mirrors the page permissions of the automation application:
  // the task list, one task and one run are separate reads.
  {
    path: "/ai/automation",
    module: "ai",
    permission: "automation.task.list",
    connected: true,
  },
  {
    path: "/ai/automation/:id",
    module: "ai",
    permission: "automation.task.get",
    connected: true,
  },
  {
    path: "/ai/automation/runs/:runId",
    module: "ai",
    permission: "automation.run.get",
    connected: true,
  },
  {
    path: "/departments",
    module: "administration",
    permission: "identity.departments.read",
    connected: true,
  },
  {
    path: "/roles",
    module: "administration",
    permission: "identity.roles.read",
    connected: true,
  },
  {
    path: "/temporary-access",
    module: "administration",
    permission: "",
    connected: true,
  },
  {
    path: "/dictionaries",
    module: "governance",
    permission: "dictionary.list.read",
    connected: true,
  },
  {
    path: "/attachments",
    module: "governance",
    permission: "file.list.read",
    connected: true,
  },
  {
    // The download page reads one file's content.
    path: "/files/:id",
    module: "governance",
    permission: "file.content.read",
    connected: true,
  },
  {
    path: "/documents/download/:id",
    module: "documents",
    permission: "document.artifact.download",
    connected: false,
  },
  {
    path: "/notifications",
    module: "governance",
    permission: "",
    connected: true,
  },
  {
    path: "/notifications/:id",
    module: "governance",
    permission: "",
    connected: true,
  },
  {
    path: "/notifications/compose",
    module: "governance",
    permission: "notification.send",
    connected: true,
  },
  { path: "/webmcp", module: "development", permission: "", connected: true },
  { path: "/login", module: "public", permission: "", connected: false },
  {
    path: "/sign-in/:application",
    module: "public",
    permission: "",
    connected: false,
  },
  { path: "/login/oidc", module: "public", permission: "", connected: false },
  { path: "/login/saml", module: "public", permission: "", connected: false },
  { path: "/foundation", module: "example", permission: "", connected: false },
  {
    path: "/architecture",
    module: "example",
    permission: "",
    connected: false,
  },
  { path: "*", module: "public", permission: "", connected: false },
] as const;

function matchesRoute(routePath: string, path: string) {
  const expression = routePath
    .replace(/[.+?^${}()|[\]\\]/g, "\\$&")
    .replace(/:[A-Za-z0-9_]+/g, "[^/]+");
  return new RegExp(`^${expression}$`).test(path);
}

export function findWebMcpRoute(path: string) {
  return (
    webMcpRoutes.find((route) => route.path === path) ??
    webMcpRoutes.find(
      (route) => route.path.includes(":") && matchesRoute(route.path, path),
    )
  );
}

// Match the actual path, never a template, URL or a non-canonical path that
// the browser could resolve to a different page after the permission check.
export function navigableWebMcpRoute(path: string) {
  if (
    !path.startsWith("/") ||
    path.startsWith("//") ||
    /[?#\\:]|%2f|%5c/i.test(path) ||
    new URL(path, window.location.origin).pathname !== path
  )
    return;
  const route = findWebMcpRoute(path);
  return route?.connected ? route : undefined;
}
