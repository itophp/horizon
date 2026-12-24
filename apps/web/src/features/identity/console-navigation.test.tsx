import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Boxes } from "lucide-react";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, useLocation } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { ConsoleNavigation } from "./console-navigation";

vi.mock("./auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: [],
  }),
}));

const links = (
  [
    { to: "/accounts", label: "Accounts", workspace: "system" },
    { to: "/projects", label: "Projects", workspace: "applications" },
    { to: "/ai", label: "AI Workbench", workspace: "applications" },
    { to: "/ai/usage", label: "AI Usage", workspace: "system" },
    {
      to: "/accounts/admin",
      label: "Account administration",
      workspace: "system",
    },
    {
      to: "/projects/admin",
      label: "Project administration",
      workspace: "system",
    },
  ] as const
).map((link) => ({ ...link, icon: Boxes, menuKey: link.to }));

function renderNavigation(path: string, permittedLinks = links) {
  function Sidebar() {
    const { pathname } = useLocation();
    return (
      <>
        <ConsoleNavigation
          key={pathname}
          pathname={pathname}
          links={permittedLinks}
          accountCount={2}
          catalogReady
          systemFooter={<button>Advanced settings</button>}
        />
        <output aria-label="Current path">{pathname}</output>
      </>
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={[path]}>
          <Sidebar />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

beforeEach(async () => {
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

it("switches menu groups without leaving the current page", async () => {
  renderNavigation("/accounts");
  expect(screen.getByRole("link", { name: "Accounts" })).toBeVisible();
  expect(screen.queryByRole("link", { name: "Projects" })).toBeNull();
  expect(screen.queryByRole("link", { name: "AI Workbench" })).toBeNull();

  await userEvent.click(
    screen.getByRole("button", { name: "Application Center" }),
  );
  expect(
    screen.getByRole("button", { name: "Application Center" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByRole("link", { name: "Projects" })).toBeVisible();
  expect(screen.getByRole("link", { name: "AI Workbench" })).toBeVisible();
  expect(screen.queryByRole("link", { name: "Accounts" })).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Advanced settings" }),
  ).toBeNull();
  expect(screen.getByLabelText("Current path")).toHaveTextContent("/accounts");
});

it("selects the group for the most specific menu on a deep link", () => {
  renderNavigation("/projects/admin/history");
  expect(
    screen.getByRole("button", { name: "System Workbench" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(
    screen.getByRole("link", { name: "Project administration" }),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: "Projects" })).toBeNull();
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
  expect(
    screen.getByRole("button", { name: "Application Center" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(screen.queryByRole("link", { name: "AI Usage" })).toBeNull();
  expect(screen.getByRole("link", { name: "AI Workbench" })).toHaveAttribute(
    "aria-current",
    "page",
  );
});

it("shows a localized empty state when the chosen group has no available menus", async () => {
  await changeLanguage("zh-CN");
  renderNavigation(
    "/projects/123",
    links.filter((link) => link.to === "/projects"),
  );
  expect(screen.getByRole("button", { name: "应用中台" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await userEvent.click(screen.getByRole("button", { name: "系统工作台" }));
  expect(screen.getByText("暂无可用菜单")).toBeVisible();
  expect(screen.queryByRole("link")).toBeNull();
});
