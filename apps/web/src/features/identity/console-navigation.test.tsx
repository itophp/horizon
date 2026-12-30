import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { RuntimeMenuItem } from "@/api/generated/runtime";
import { runtimeNavigationOptions } from "@/features/application-runtime/catalog";
import { changeLanguage, i18n } from "@/i18n";
import { getIdentitySnapshotQueryKey } from "@/api/generated/baseline";
import { ThemeProvider } from "@/app/providers/theme";
import { AdminLayout, ConsoleLayout } from "./layout";
import { HomePage } from "./home";

const session = {
  tenantId: "tenant",
  account: { id: 1, username: "demo", isAdmin: false, status: "active" },
  permissions: ["orchestration.workflow.list"],
  csrfToken: "test",
};
vi.mock("./auth", () => ({
  useSession: () => session,
  useAuth: () => ({ profile: session }),
}));
vi.mock("@/features/governance/notification-bell", () => ({
  NotificationBell: () => null,
}));
vi.mock("@/features/home/api", () => ({
  useHomeLayout: () => ({
    data: { revision: "empty", items: [], defaults: [], widgets: [] },
  }),
  useSaveHome: () => ({ isPending: false }),
}));
vi.mock("@/features/home/layout-suggestion", () => ({
  LayoutSuggestion: () => null,
}));

function localized(en: string, zhCN = en) {
  return { key: en, en, zhCN };
}

function item(
  route: string,
  label: string,
  domain: string,
  group: string,
  app: string,
): RuntimeMenuItem {
  return {
    route,
    key: app + route,
    sort: 0,
    icon: "boxes",
    applicationId: app,
    applicationLabelKey: app,
    applicationLabel: localized(app),
    labelKey: label,
    label: localized(label),
    position: {
      domain,
      group,
      domainIcon: "network",
      domainOrder: 1,
      groupOrder: 1,
      domainLabel: localized(domain),
      groupLabel: localized(group),
      workspace: domain === "System" ? "system" : "applications",
      recommended: false,
    },
  };
}

const menus = [
  item("/accounts", "Accounts", "System", "Organization", "Accounts"),
  item(
    "/accounts/admin",
    "Account administration",
    "System",
    "Organization",
    "Accounts",
  ),
  item(
    "/projects/admin",
    "Project administration",
    "System",
    "Administration",
    "Projects",
  ),
  item("/projects", "Projects", "Office", "Collaboration", "Projects"),
  item("/mail", "Inbox", "Office", "Correspondence", "Mail"),
  item("/ai", "AI Workbench", "Assistant", "Chat", "Workbench"),
  item("/ai/usage", "AI Usage", "System", "Administration", "Usage"),
];

function renderNavigation(
  path: string,
  items = menus,
  layout = <AdminLayout />,
) {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  });
  client.setQueryData(runtimeNavigationOptions(session).queryKey, {
    items,
    routes: [],
    shortcuts: ["Mail/mail", "Projects/projects", "revoked/menu"],
  });
  client.setQueryData(
    [
      ...getIdentitySnapshotQueryKey(),
      session.tenantId,
      session.account.id,
      undefined,
    ],
    {
      status: 200,
      data: {
        accounts: [{ id: 2, username: "anna", fullName: "Anna Miller" }],
        departments: [],
        organizations: [],
        roles: [],
        catalog: [],
        permissions: [],
      },
    },
  );
  const router = createMemoryRouter(
    [
      {
        element: layout,
        children: [
          { path: "/home", element: <HomePage /> },
          { path: "*", element: <div /> },
        ],
      },
    ],
    { initialEntries: [path] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <ThemeProvider>
          <RouterProvider router={router} />
        </ThemeProvider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return router;
}

beforeEach(async () => {
  session.csrfToken = "test";
  await changeLanguage("en");
});

it("navigates without publishing activity observations", async () => {
  const onActivity = vi.fn();
  window.addEventListener("memory:activity", onActivity);
  try {
    renderNavigation("/accounts");
    await userEvent.click(screen.getByRole("link", { name: "Accounts" }));
    expect(onActivity).not.toHaveBeenCalled();
  } finally {
    window.removeEventListener("memory:activity", onActivity);
  }
});

it("keeps the mounted workspace when the same account rotates its nonce", async () => {
  const router = renderNavigation("/home", menus, <ConsoleLayout />);
  const shortcuts = screen.getByRole("navigation", { name: "Frequent menus" });
  session.csrfToken = "rotated";
  await act(async () => {
    await router.navigate("/home?refresh=1");
  });
  expect(screen.getByRole("navigation", { name: "Frequent menus" })).toBe(
    shortcuts,
  );
});

it("filters the all-menu panel without moving the current page, then switches sidebar domains on selection", async () => {
  const user = userEvent.setup();
  const router = renderNavigation("/accounts");
  expect(screen.getByRole("link", { name: "Accounts" })).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Advanced settings" }),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: "Projects" })).toBeNull();
  expect(screen.queryByRole("link", { name: "AI Workbench" })).toBeNull();

  await user.click(screen.getByRole("button", { name: "All menus" }));
  const dialog = within(screen.getByRole("dialog", { name: "All menus" }));
  await user.click(dialog.getByRole("button", { name: "Application Center" }));
  expect(
    dialog.getByRole("button", { name: "Application Center" }),
  ).toHaveAttribute("aria-pressed", "true");
  const panel = within(dialog.getByRole("navigation", { name: "All menus" }));
  expect(panel.getByRole("link", { name: "Projects" })).toBeVisible();
  expect(panel.getByRole("link", { name: "AI Workbench" })).toBeVisible();
  expect(panel.queryByRole("link", { name: "Accounts" })).toBeNull();
  expect(panel.queryByRole("heading", { name: "System" })).toBeNull();
  expect(router.state.location.pathname).toBe("/accounts");
  await user.click(panel.getByRole("link", { name: "Inbox" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(router.state.location.pathname).toBe("/mail");
  expect(screen.getByRole("link", { name: "Inbox" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(screen.getByRole("link", { name: "Projects" })).toBeVisible();
  expect(screen.getByRole("heading", { name: "Correspondence" })).toBeVisible();
  expect(screen.queryByRole("link", { name: "AI Workbench" })).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Advanced settings" }),
  ).toBeNull();
});

it("selects the domain for the most specific menu on a deep link", () => {
  renderNavigation("/projects/admin/history");
  expect(screen.getByText("System")).toBeVisible();
  expect(
    screen.getByRole("link", { name: "Project administration" }),
  ).toHaveAttribute("aria-current", "page");
  expect(screen.queryByRole("link", { name: "Projects" })).toBeNull();
});

it("keeps the sidebar mounted when opening another page in the same domain", async () => {
  renderNavigation("/projects");
  const nav = screen.getByRole("navigation", { name: "Main navigation" });
  await userEvent.click(within(nav).getByRole("link", { name: "Inbox" }));
  expect(nav).toBeInTheDocument();
  expect(within(nav).getByRole("link", { name: "Inbox" })).toHaveAttribute(
    "aria-current",
    "page",
  );
});

it("highlights only the most specific entry within the current group", () => {
  renderNavigation("/accounts/admin/history");
  expect(
    screen.getByRole("link", { name: "Account administration" }),
  ).toHaveAttribute("aria-current", "page");
  expect(screen.getByRole("link", { name: "Accounts" })).not.toHaveAttribute(
    "aria-current",
  );
});

it("keeps the AI workbench active on the Agent usage page", () => {
  renderNavigation("/ai/usage");
  expect(screen.getByText("Assistant")).toBeVisible();
  expect(screen.queryByRole("link", { name: "AI Usage" })).toBeNull();
  expect(screen.getByRole("link", { name: "AI Workbench" })).toHaveAttribute(
    "aria-current",
    "page",
  );
});

it("shows a localized empty state when the chosen workspace has no available menus", async () => {
  await changeLanguage("zh-CN");
  renderNavigation(
    "/projects/123",
    menus.filter((link) => link.route === "/projects"),
  );
  await userEvent.click(screen.getByRole("button", { name: "全部菜单" }));
  await userEvent.click(screen.getByRole("button", { name: "应用中台" }));
  expect(screen.getByRole("button", { name: "应用中台" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await userEvent.click(screen.getByRole("button", { name: "系统工作台" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.getByText("暂无可用菜单")).toBeVisible();
  expect(dialog.queryByRole("link")).toBeNull();
});

it("searches by source application, moves keyboard focus, restores it on Escape and navigates on Enter", async () => {
  const user = userEvent.setup();
  const router = renderNavigation("/accounts");
  const trigger = screen.getByRole("button", { name: "All menus" });
  await user.click(trigger);
  const search = screen.getByRole("textbox", { name: /Search menus/ });
  await waitFor(() => expect(search).toHaveFocus());
  await user.type(search, "mail");
  const inbox = screen.getByRole("link", { name: "Inbox" });
  await user.keyboard("{ArrowDown}");
  expect(inbox).toHaveFocus();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(trigger).toHaveFocus());
  await user.click(trigger);
  const next = screen.getByRole("textbox", { name: /Search menus/ });
  expect(next).toHaveValue("");
  await user.type(next, "correspondence{Enter}");
  await waitFor(() => expect(router.state.location.pathname).toBe("/mail"));
});

it("uses the same filtered shortcut order in the home page and menu, and keeps search results scoped", async () => {
  const user = userEvent.setup();
  renderNavigation("/home");
  const quick = () =>
    within(screen.getByRole("navigation", { name: "Frequent menus" }))
      .getAllByRole("link")
      .map((link) => link.getAttribute("href"));
  expect(quick()).toEqual(["/mail", "/projects"]);
  expect(screen.queryByRole("link", { name: "AI Workbench" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "All menus" }));
  expect(screen.getByRole("link", { name: "AI Workbench" })).toHaveAttribute(
    "href",
    "/ai",
  );
  expect(quick()).toEqual(["/mail", "/projects"]);
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await user.type(
    screen.getByRole("textbox", { name: /Search people/ }),
    "mail",
  );
  expect(
    screen.getByRole("link", { name: /Inbox.*Office.*Correspondence/ }),
  ).toHaveAttribute("href", "/mail");
});

it("allows an empty home page without exposing unauthorized shortcuts or AI", () => {
  renderNavigation("/home", []);
  expect(screen.getByText("No available menus")).toBeVisible();
  expect(screen.queryByRole("link", { name: "AI Workbench" })).toBeNull();
  expect(
    screen.queryByRole("navigation", { name: "Frequent menus" }),
  ).toBeNull();
});

it("finds the last of more than 200 menus and keeps the account hits in a separate result set", async () => {
  const user = userEvent.setup();
  const many = Array.from({ length: 202 }, (_, index) =>
    item(
      `/reports/${index}`,
      `Anna ${index}`,
      "Reports",
      "Overview",
      "Reports",
    ),
  );
  const router = renderNavigation("/home", many);
  await user.type(
    screen.getByRole("textbox", { name: /Search people/ }),
    "anna",
  );
  const hits = within(
    screen.getByRole("navigation", { name: "Matching menus" }),
  );
  expect(hits.getByRole("link", { name: /Anna 0/ })).toHaveAttribute(
    "href",
    "/reports/0",
  );
  expect(screen.getByRole("link", { name: /Anna Miller/ })).toHaveAttribute(
    "href",
    "/accounts?q=anna",
  );
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("button", { name: "All menus" }));
  const search = screen.getByRole("textbox", { name: /Search menus/ });
  await waitFor(() => expect(search).toHaveFocus());
  await user.paste("Anna 201");
  await user.keyboard("{Enter}");
  await waitFor(() =>
    expect(router.state.location.pathname).toBe("/reports/201"),
  );
});

it("keeps the account menu on the full-width home page and restores the sidebar on a business route", async () => {
  const user = userEvent.setup();
  renderNavigation("/home");
  expect(screen.queryByRole("complementary")).toBeNull();
  await user.click(screen.getByRole("button", { name: "demo" }));
  expect(
    await screen.findByRole("menuitem", { name: "Sign out" }),
  ).toBeVisible();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  await user.click(screen.getByRole("link", { name: "Projects" }));
  const sidebar = within(screen.getByRole("complementary"));
  expect(sidebar.getByRole("link", { name: "Projects" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(sidebar.getByRole("button", { name: "demo" })).toBeVisible();
  expect(
    screen.getAllByRole("link", { name: "Projects", hidden: true }),
  ).toHaveLength(1);
  await user.click(screen.getByRole("link", { name: "Home" }));
  expect(screen.queryByRole("complementary")).toBeNull();
  expect(
    screen.getByRole("navigation", { name: "Frequent menus" }),
  ).toBeVisible();
});
