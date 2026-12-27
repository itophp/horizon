import { readFileSync } from "node:fs";
import type { PropsWithChildren } from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import {
  focusManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import type {
  RuntimeApplicationV2,
  RuntimeBootstrap,
  RuntimeMenuItem,
} from "@/api/generated/runtime";
import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { runtimeRead } from "@/lib/capabilities";
import { changeLanguage } from "@/i18n";
import type { AuthenticatedProfile } from "./auth";
import { consoleMenuScope } from "./console-menu-scope";
import { readConsoleMenus } from "./console-menu-cache";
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
const aiMenu: RuntimeMenuItem = {
  key: "platform/ai",
  applicationId: "platform",
  applicationLabelKey: "admin:nav.management",
  labelKey: "ai:nav",
  icon: "sparkles",
  route: "/ai",
  sort: 1,
};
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
  vi.mocked(runtimeRead).mockResolvedValue({
    ...runtimeNavigationFixture([projects]),
    items: [
      aiMenu,
      {
        key: projectKey,
        applicationId: projects.id,
        applicationLabelKey: projects.labelKey,
        labelKey: projectNavigation.labelKey,
        icon: projectNavigation.icon,
        route: "/projects",
        sort: 2,
      },
    ],
  });
  const first = mount();
  await waitFor(() =>
    expect(readConsoleMenus(consoleMenuScope(session))).toBeDefined(),
  );
  first.unmount();
}

it("checks for external menu changes once a minute and immediately on refocus", async () => {
  vi.useFakeTimers();
  vi.mocked(runtimeRead).mockResolvedValue({ items: [], routes: [] });
  const { result, unmount } = mount();
  try {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(result.current.loading).toBe(false);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(59_999);
    });
    expect(runtimeRead).toHaveBeenCalledOnce();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(runtimeRead).toHaveBeenCalledTimes(2);
    await act(async () => {
      focusManager.setFocused(false);
      await vi.advanceTimersByTimeAsync(60_000);
    });
    expect(runtimeRead).toHaveBeenCalledTimes(2);
    await act(async () => {
      focusManager.setFocused(true);
    });
    expect(runtimeRead).toHaveBeenCalledTimes(3);
  } finally {
    unmount();
    focusManager.setFocused(undefined);
    vi.useRealTimers();
  }
});

it("shows the saved order while the new catalog is pending and then removes a disabled app", async () => {
  await saveMenusFromServer();
  let resolveCatalog!: (result: RuntimeBootstrap) => void;
  const catalog = new Promise<RuntimeBootstrap>((resolve) => {
    resolveCatalog = resolve;
  });
  vi.mocked(runtimeRead).mockReturnValue(catalog);
  const { result } = mount();
  expect(result.current.links.map((link) => link.to).slice(0, 2)).toEqual([
    "/ai",
    "/projects",
  ]);
  expect(result.current.hasRuntimePage("/projects")).toBe(false);

  await act(async () => resolveCatalog({ items: [aiMenu], routes: [] }));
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
    { ...session, actingOrganizationId: 42 },
    { ...session, portal: "supplier" },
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
  vi.mocked(runtimeRead).mockRejectedValue(new ApiError("forbidden", 403));
  const { result } = mount();
  expect(result.current.links.some((link) => link.to === "/projects")).toBe(
    true,
  );
  await waitFor(() =>
    expect(result.current.links.map((link) => link.to)).toEqual(["/ai"]),
  );
  expect(readConsoleMenus(consoleMenuScope(session))).toBeUndefined();
});
