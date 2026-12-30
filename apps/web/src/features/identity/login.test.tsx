import { afterEach, it, expect, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { I18nextProvider } from "react-i18next";
import { i18n, changeLanguage } from "@/i18n";
import { ThemeProvider } from "@/app/providers/theme";
import type { SessionProfile } from "@/api/generated/models";
import { runtimeNavigationVersion } from "@/api/generated/runtime";
import { AuthBoundary, RequireSession } from "./session-boundary";
import { LoginPage } from "./login";

const runtimeRead = vi.hoisted(() =>
  vi.fn().mockResolvedValue({ items: [], routes: [] }),
);
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead,
}));

const profile: SessionProfile = {
  tenantId: "t",
  csrfToken: "server-csrf",
  permissions: ["identity.accounts.admin.read"],

  account: {
    id: 1,
    username: "admin",
    status: "active",
    isAdmin: true,
  },
};
afterEach(() => {
  vi.unstubAllGlobals();
  runtimeRead.mockClear();
});

function renderLogin(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <AuthBoundary />,
        children: [
          { path: "/login", element: <LoginPage /> },
          { path: "/sign-in/:application", element: <LoginPage /> },
          {
            element: <RequireSession />,
            children: [
              { path: "/home", element: <h1>Verified account</h1> },
              { path: "/projects/:id", element: <h1>Project detail</h1> },
            ],
          },
        ],
      },
    ],
    { initialEntries: [path] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <ThemeProvider>
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </ThemeProvider>
    </I18nextProvider>,
  );
  return client;
}

it.each([
  ["/login", "/api/auth/login"],
  ["/sign-in/portal", "/api/auth/applications/portal/login"],
  ["/projects/7", "/api/auth/login"],
])(
  "validates the login form and opens the verified session from %s",
  async (path, endpoint) => {
    await changeLanguage("en");
    const mock = vi.fn(
      async (...[url]: [string, RequestInit?]) =>
        new Response(
          JSON.stringify(
            url === endpoint ? { profile } : { code: "unauthenticated" },
          ),
          {
            status: url === endpoint ? 200 : 401,
            headers: { "Content-Type": "application/json" },
          },
        ),
    );
    vi.stubGlobal("fetch", mock);
    const client = renderLogin(path);
    const user = userEvent.setup();
    const signIn = await screen.findByRole("button", { name: "Sign in" });
    expect(screen.queryByText("Sign-in options")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Create account" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByLabelText("Authenticator code or recovery code"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByLabelText("Authentication realm"),
    ).not.toBeInTheDocument();
    await user.click(signIn);
    expect(screen.getAllByRole("alert").length).toBeGreaterThan(0);
    expect(screen.getByLabelText("Password", { exact: true })).toHaveAttribute(
      "type",
      "password",
    );
    await user.type(screen.getByRole("textbox", { name: "Account" }), "admin");
    await user.type(
      screen.getByLabelText("Password", { exact: true }),
      "TestOnly!2026Secure",
    );
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    expect(
      await screen.findByRole("heading", {
        name: path === "/projects/7" ? "Project detail" : "Verified account",
      }),
    ).toBeVisible();
    expect(
      runtimeRead.mock.calls.filter(
        ([name]) =>
          name === "application.runtime.list" ||
          name === "navigation.menu.read",
      ),
    ).toEqual([
      [
        "navigation.menu.read",
        {},
        expect.any(AbortSignal),
        runtimeNavigationVersion,
      ],
    ]);
    const login = mock.mock.calls.find(([url]) => url === endpoint);
    expect(mock.mock.calls.map(([url]) => url)).not.toContain(
      "/api/auth/identities",
    );
    expect(JSON.parse(String(login?.[1]?.body))).toEqual({
      username: "admin",
      password: "TestOnly!2026Secure",
    });
    client.clear();
  },
);

it.each([
  ["/login", "/api/auth/login", "mfaCode", "123456"],
  [
    "/sign-in/portal",
    "/api/auth/applications/portal/login",
    "recoveryCode",
    "a".repeat(32),
  ],
])(
  "opens verification only when requested by %s and verifies the submitted factor",
  async (path, endpoint, field, code) => {
    await changeLanguage("en");
    const password = "TestOnly!2026Secure";
    const credentials = { username: "admin", password };
    const attempts: unknown[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url === "/api/auth/federation/providers") return Response.json([]);
        if (url !== endpoint)
          return Response.json({ code: "unauthenticated" }, { status: 401 });
        const input = JSON.parse(String(init?.body));
        attempts.push(input);
        if (input.password !== password || input.mfaCode === "000000") {
          return Response.json({ code: "unauthenticated" }, { status: 401 });
        }
        if (input[field] === code) return Response.json({ profile });
        return Response.json(
          { code: "mfa_required" },
          {
            status: 401,
            headers: { "goa-error": "mfa_required" },
          },
        );
      }),
    );
    const client = renderLogin(path);
    const user = userEvent.setup();
    const input = screen.getByLabelText("Password", { exact: true });
    const signIn = screen.getByRole("button", { name: "Sign in" });
    await user.type(screen.getByRole("textbox", { name: "Account" }), "admin");
    await user.type(input, "wrong password");
    await user.click(signIn);
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await user.clear(input);
    await user.type(input, password);
    await user.click(signIn);
    const dialog = within(
      await screen.findByRole("dialog", { name: "Two-step verification" }),
    );
    expect(screen.queryByText("Verified account")).not.toBeInTheDocument();
    expect(input).toHaveValue("");
    const factor = dialog.getByRole("textbox", {
      name: "Authenticator code or recovery code",
    });
    await user.type(factor, "000000");
    await user.click(dialog.getByRole("button", { name: "Confirm" }));
    expect(
      await dialog.findByText(
        "Verification failed. Check your code or start signing in again.",
      ),
    ).toBeVisible();
    expect(factor).toHaveValue("");
    await user.type(factor, code);
    await user.click(dialog.getByRole("button", { name: "Confirm" }));
    expect(
      await screen.findByRole("heading", { name: "Verified account" }),
    ).toBeVisible();
    expect(attempts).toEqual([
      { ...credentials, password: "wrong password" },
      credentials,
      { ...credentials, mfaCode: "000000" },
      { ...credentials, [field]: code },
    ]);
    client.clear();
  },
);
it("persists an explicit appearance choice", async () => {
  const user = userEvent.setup();
  localStorage.setItem("baseline.theme", "dark");
  function Probe() {
    const theme = useThemeForTest();
    return <button onClick={theme.toggle}>{theme.theme}</button>;
  }
  render(
    <ThemeProvider>
      <Probe />
    </ThemeProvider>,
  );
  await user.click(screen.getByRole("button", { name: "dark" }));
  expect(document.documentElement).not.toHaveClass("dark");
  expect(localStorage.getItem("baseline.theme")).toBe("light");
  localStorage.removeItem("baseline.theme");
});
import { useTheme as useThemeForTest } from "@/app/providers/theme";
