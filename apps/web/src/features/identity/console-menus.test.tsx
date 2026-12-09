import { readFileSync } from "node:fs";
import type { PropsWithChildren } from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { runtimeRead } from "@/lib/capabilities";
import { changeLanguage } from "@/i18n";
import type { AuthenticatedProfile } from "./auth";
import { consoleMenuScope, readConsoleMenus } from "./console-menu-cache";
import { useConsoleMenus } from "./console-menus";

vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));

const applications = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const projects = applications.find(({ route }) => route === "/projects")!;
const projectNavigation = projects.navigation!.find((nav) =>
  projects.protocol!.pages.some(
    (page) => page.id === nav.pageId && page.route === "/projects",
  ),
)!;
const projectKey = `${projects.id}/${projectNavigation.pageId}`;
const session: AuthenticatedProfile = {
  tenantId: "workspace-a",
  account: { id: 1, username: "demo", status: "active", isAdmin: false },
  identityBindingId: "binding-a",
  authorizationVersion: "a".repeat(64),
  csrfToken: "server-csrf",
  permissions: [projects.permission, "assistant:use", "navigation.menu.read"],
};

function mount(profile = session) {
  const client = new QueryClient();
  return renderHook(() => useConsoleMenus(profile), {
    wrapper: ({ children }: PropsWithChildren) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

beforeEach(async () => {
  localStorage.clear();
  vi.resetAllMocks();
  await changeLanguage("en");
});

async function saveMenusFromServer() {
  vi.mocked(runtimeRead).mockImplementation(async (name) =>
    name === "application.runtime.list"
      ? { items: [projects] }
      : { items: [{ key: "platform/ai" }, { key: projectKey }] },
  );
  const first = mount();
  await waitFor(() =>
    expect(readConsoleMenus(consoleMenuScope(session))).toBeDefined(),
  );
  first.unmount();
}

it("shows the saved order while the new catalog is pending and then removes a disabled app", async () => {
  await saveMenusFromServer();
  let resolveCatalog!: (result: { items: RuntimeApplicationV2[] }) => void;
  const catalog = new Promise<{ items: RuntimeApplicationV2[] }>((resolve) => {
    resolveCatalog = resolve;
  });
  vi.mocked(runtimeRead).mockImplementation(async (name) =>
    name === "application.runtime.list" ? catalog : { items: [] },
  );
  const { result } = mount();
  expect(result.current.links.map((link) => link.to).slice(0, 2)).toEqual([
    "/ai",
    "/projects",
  ]);
  expect(result.current.hasRuntimePage("/projects")).toBe(false);

  await act(async () => resolveCatalog({ items: [] }));
  await waitFor(() =>
    expect(result.current.links.map((link) => link.to)).toEqual(["/ai"]),
  );
  expect(
    readConsoleMenus(consoleMenuScope(session))?.map((link) => link.to),
  ).toEqual(["/ai"]);
});

it("keeps the app menu isolated by account, tenant, identity binding, and authorization version", async () => {
  await saveMenusFromServer();
  vi.mocked(runtimeRead).mockReturnValue(new Promise(() => undefined));
  for (const profile of [
    { ...session, tenantId: "workspace-b" },
    { ...session, account: { ...session.account, id: 2 } },
    { ...session, identityBindingId: "binding-b" },
    { ...session, authorizationVersion: "b".repeat(64) },
    { ...session, authorizationVersion: undefined },
  ]) {
    const { result, unmount } = mount(profile);
    expect(result.current.links.map((link) => link.to)).toEqual(["/ai"]);
    unmount();
  }
});

it("drops the display snapshot when the server denies access to the catalog", async () => {
  await saveMenusFromServer();
  vi.mocked(runtimeRead).mockImplementation(async (name) => {
    if (name === "application.runtime.list")
      throw new ApiError("forbidden", 403);
    return { items: [] };
  });
  const { result } = mount();
  expect(result.current.links.some((link) => link.to === "/projects")).toBe(
    true,
  );
  await waitFor(() =>
    expect(result.current.links.map((link) => link.to)).toEqual(["/ai"]),
  );
  expect(readConsoleMenus(consoleMenuScope(session))).toBeUndefined();
});
