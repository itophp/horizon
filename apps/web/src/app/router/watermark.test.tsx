import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { getIdentityMeQueryKey } from "@/api/generated/baseline";
import { ThemeProvider } from "@/app/providers/theme";
import { changeLanguage, i18n } from "@/i18n";
import { router } from "./router";

const platform = "卡仕标内部管理平台";
const sessionKey = getIdentityMeQueryKey();

function session(id: number, username: string) {
  return {
    status: 200,
    headers: new Headers(),
    data: {
      account: { id, username, status: "active", isAdmin: false },
      tenantId: "test",
      csrfToken: "test-csrf",
      permissions: [],
    },
  };
}

function openRoute(path: string, profile?: ReturnType<typeof session>) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  if (profile) client.setQueryData(sessionKey, profile);
  const request = vi.fn(async (url: string) => {
    if (url === "/api/public/capabilities/hr.onboarding.supplementFields")
      return Response.json({ status: "succeeded", data: { groups: [] } });
    if (url === "/api/admin/snapshot")
      return Response.json({
        accounts: [{ id: 1, username: "alice", fullName: "陈小雨" }],
        organizations: [],
        departments: [],
        roles: [],
      });
    if (url === "/api/auth/me")
      return Response.json({ code: "unauthenticated" }, { status: 401 });
    return Response.json({ code: "forbidden" }, { status: 403 });
  });
  vi.stubGlobal("fetch", request);
  const routes = createMemoryRouter(router.routes, { initialEntries: [path] });
  render(
    <I18nextProvider i18n={i18n}>
      <ThemeProvider>
        <QueryClientProvider client={client}>
          <RouterProvider router={routes} />
        </QueryClientProvider>
      </ThemeProvider>
    </I18nextProvider>,
  );
  return { client, routes, request };
}

afterEach(async () => {
  vi.unstubAllGlobals();
  await changeLanguage("en", false);
});

it("tiles the current sidebar name across protected routes and clears it on logout", async () => {
  const { client, routes } = openRoute("/notifications", session(1, "alice"));
  await screen.findByText(platform, {}, { timeout: 10000 });
  const watermark = () => screen.getByText(platform).closest("svg");
  await waitFor(() => expect(watermark()).toHaveTextContent("陈小雨"));
  const pattern = watermark()?.querySelector("pattern");
  expect(pattern).toHaveAttribute("patternUnits", "userSpaceOnUse");
  expect(watermark()?.querySelector("rect")).toHaveAttribute(
    "fill",
    `url(#${pattern?.id})`,
  );
  expect(watermark()).toHaveAttribute("aria-hidden", "true");
  expect(watermark()).toHaveClass(
    "pointer-events-none",
    "select-none",
    "fixed",
  );
  const toggle = screen.getByRole("button", { name: "Toggle navigation" });
  await userEvent.setup().click(toggle);
  expect(toggle).toHaveAttribute("aria-pressed", "true");

  await act(() => routes.navigate("/account-security"));
  await act(() => changeLanguage("zh-CN", false));
  expect(screen.getAllByText(platform)).toHaveLength(1);
  const name = "long.user+example@company.com";
  client.setQueryData(sessionKey, session(2, name));
  await waitFor(() => expect(watermark()).toHaveTextContent(name));
  expect(watermark()).not.toHaveTextContent("陈小雨");

  client.setQueryData(sessionKey, {
    status: 401,
    data: { code: "unauthenticated" },
  });
  await waitFor(() => expect(routes.state.location.pathname).toBe("/login"));
  expect(screen.queryByText(platform)).not.toBeInTheDocument();
});

it.each(["/login", "/sign-in/portal", "/login/oidc", "/login/saml"])(
  "leaves the authentication screen at %s unmarked",
  async (path) => {
    openRoute(path);
    await screen.findByRole("main");
    expect(screen.queryByText(platform)).not.toBeInTheDocument();
  },
);

it("opens the employee QR link outside the signed-in console and removes its secret", async () => {
  const { routes, request } = openRoute(
    "/onboarding/supplement#" + "ac".repeat(32),
  );
  expect(await screen.findByText(/There are no details/)).toBeVisible();
  expect(routes.state.location.pathname).toBe("/onboarding/supplement");
  expect(routes.state.location.hash).toBe("");
  expect(screen.queryByText(platform)).not.toBeInTheDocument();
  expect(request.mock.calls.map(([url]) => url)).toEqual([
    "/api/public/capabilities/hr.onboarding.supplementFields",
  ]);
});

it("marks public examples without requiring authentication", async () => {
  const { client, request } = openRoute("/architecture");
  const mark = await screen.findByText(platform, {}, { timeout: 10000 });
  expect(mark.closest(".app-shell")).toBeInTheDocument();
  expect(request).not.toHaveBeenCalled();
  client.setQueryData(sessionKey, session(1, "alice"));
  await waitFor(() =>
    expect(screen.getByText(platform).closest("svg")).toHaveTextContent(
      "alice",
    ),
  );
});
