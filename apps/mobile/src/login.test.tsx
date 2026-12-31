import { afterEach, it, expect, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { I18nextProvider } from "react-i18next";
import { i18n, changeLanguage } from "@/i18n";
import { ThemeProvider } from "@/app/providers/theme";
import type { SessionProfile } from "@/api/generated/models";
import {
  AuthBoundary,
  RequireSession,
} from "@/features/identity/session-boundary";
import { LoginPage } from "./login";
import { WeComLogin } from "./wecom-login";
import "./i18n";

vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: vi.fn().mockResolvedValue({ items: [], routes: [] }),
}));

const profile: SessionProfile = {
  tenantId: "t",
  csrfToken: "server-csrf",
  permissions: [],
  account: {
    id: 1,
    username: "admin",
    status: "active",
    isAdmin: false,
  },
};
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function renderLogin(path: string, returnTo?: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <AuthBoundary />,
        children: [
          { path: "/login", element: <LoginPage /> },
          { path: "/login/wecom", element: <WeComLogin key="start" /> },
          {
            path: "/login/wecom/callback",
            element: <WeComLogin key="callback" callback />,
          },
          { path: "/sign-in/:application", element: <LoginPage /> },
          {
            element: <RequireSession />,
            children: ["/home", "/me", "/approval/*"].map((path) => ({
              path,
              element: <h1>Verified account</h1>,
            })),
          },
        ],
      },
    ],
    {
      initialEntries: [
        returnTo ? { pathname: path, state: { returnTo } } : path,
      ],
    },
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
  return { client, router };
}

it.each([400, 429])(
  "keeps the current session when WeCom start returns %i",
  async (status) => {
    await changeLanguage("en");
    vi.spyOn(window.navigator, "userAgent", "get").mockReturnValue(
      "wxwork/4.1",
    );
    const posts: unknown[] = [];
    vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
      if (url === "/api/auth/me") return Response.json(profile);
      if (init.method === "POST")
        posts.push([url, init.body && JSON.parse(String(init.body))]);
      return Response.json(
        { code: status === 429 ? "rate_limited" : "invalid" },
        { status },
      );
    });
    const { client } = renderLogin("/login/wecom");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      status === 429
        ? "Too many sign-in attempts"
        : "WeCom sign-in is unavailable",
    );
    expect(posts).toEqual([
      [
        "/api/auth/federation/start",
        { providerId: "managed:wecom", purpose: "login" },
      ],
    ]);
    client.clear();
  },
);

it.each([
  ["/approval/inbox/pending/42?q=Paris", "/approval/inbox/pending/42?q=Paris"],
  ["//outside.invalid/approval", null],
  ["/approval/%2e%2e/login", null],
  ["/login/wecom", null],
])(
  "keeps only a mobile approval target when signing in from %s",
  async (returnTo, expected) => {
    await changeLanguage("en");
    vi.spyOn(window.navigator, "userAgent", "get").mockReturnValue(
      "wxwork/4.1",
    );
    vi.stubGlobal("fetch", async (url: string) => {
      if (url === "/api/public/branding") return Response.json({ entries: [] });
      if (url.endsWith("/providers")) return Response.json([]);
      return Response.json({ code: "unauthenticated" }, { status: 401 });
    });
    const { client, router } = renderLogin("/login", returnTo);
    await userEvent
      .setup()
      .click(await screen.findByRole("button", { name: "Sign in with WeCom" }));
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(router.state.location.pathname).toBe("/login/wecom");
    expect(
      new URLSearchParams(router.state.location.search).get("returnTo"),
    ).toBe(expected);
    client.clear();
  },
);

it("keeps a normal browser outside the automatic WeCom exchange", async () => {
  await changeLanguage("en");
  const fetch = vi.fn(async () => Response.json({}, { status: 401 }));
  vi.stubGlobal("fetch", fetch);
  const { client } = renderLogin("/login/wecom");
  expect(
    await screen.findByText(/Open this app in the WeCom Workbench/),
  ).toBeVisible();
  expect(fetch).not.toHaveBeenCalledWith(
    "/api/auth/federation/start",
    expect.anything(),
  );
  client.clear();
});

it("cleans the WeCom callback and spends the code once even if the second factor fails", async () => {
  await changeLanguage("en");
  vi.spyOn(window.navigator, "userAgent", "get").mockReturnValue("wxwork/4.1");
  const state = "b".repeat(64);
  const mfaState = "d".repeat(64);
  const posts: unknown[] = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    if (url.startsWith("/api/auth/federation/"))
      posts.push([url, JSON.parse(String(init.body))]);
    if (url.endsWith("/complete")) return Response.json({ mfaState });
    return Response.json({ code: "unauthenticated" }, { status: 401 });
  });
  const { client, router } = renderLogin(
    "/login/wecom/callback?state=" + state + "&code=one-use",
  );
  const user = userEvent.setup();
  const dialog = within(await screen.findByRole("dialog"));
  expect(router.state.location.search).toBe("");
  await user.type(dialog.getByRole("textbox"), "123456{Enter}");
  expect(
    await screen.findByRole("button", { name: "Authorize again" }),
  ).toBeVisible();
  expect(posts).toEqual([
    ["/api/auth/federation/complete", { state, code: "one-use" }],
    [
      "/api/auth/federation/second-factor",
      { state: mfaState, mfaCode: "123456" },
    ],
  ]);
  client.clear();
});

it("rejects duplicate callback arguments without exchanging them", async () => {
  await changeLanguage("en");
  vi.spyOn(window.navigator, "userAgent", "get").mockReturnValue("wxwork/4.1");
  const fetch = vi.fn(async () => Response.json({}, { status: 401 }));
  vi.stubGlobal("fetch", fetch);
  const { client, router } = renderLogin(
    "/login/wecom/callback?state=" + "a".repeat(64) + "&code=first&code=second",
  );
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(router.state.location.search).toBe("");
  expect(fetch).not.toHaveBeenCalledWith(
    "/api/auth/federation/complete",
    expect.anything(),
  );
  client.clear();
});

it("keeps mobile credentials and branding when switching languages and opening recovery", async () => {
  await changeLanguage("en");
  vi.stubGlobal("fetch", async (url: string) => {
    if (url === "/api/public/branding") {
      return Response.json({
        entries: [
          { key: "branding.name", value: JSON.stringify("North Studio") },
          {
            key: "branding.notice",
            value: JSON.stringify("Use your staff account"),
          },
        ],
      });
    }
    if (url === "/api/auth/federation/providers")
      return Response.json([{ id: "corp", name: "Corporate SSO" }]);
    return Response.json({ code: "unauthenticated" }, { status: 401 });
  });
  const { client } = renderLogin("/login");
  const user = userEvent.setup();
  expect(await screen.findByText("North Studio")).toBeVisible();
  expect(screen.queryByText(i18n.t("mobile:title"))).toBeNull();
  expect(screen.getByText("Use your staff account")).toBeVisible();
  expect(
    screen.getByRole("heading", { level: 1, name: "Welcome back" }),
  ).toBeVisible();
  expect(
    await screen.findByRole("button", { name: "Sign in with Corporate SSO" }),
  ).toBeVisible();
  const account = screen.getByRole("textbox", { name: "Account" });
  const password = screen.getByLabelText("Password", { exact: true });
  expect(account).toHaveAttribute("autocapitalize", "none");
  expect(password).toHaveAttribute("enterkeyhint", "go");
  await user.type(account, "staff");
  await user.type(password, "TestOnly!2026Secure");
  await user.click(screen.getByRole("combobox", { name: "Language" }));
  const languages = within(
    await screen.findByRole("dialog", { name: "Language" }),
  );
  await user.click(languages.getByRole("button", { name: "简体中文" }));
  expect(
    await screen.findByRole("heading", { level: 1, name: "欢迎回来" }),
  ).toBeVisible();
  await user.click(screen.getByRole("button", { name: "忘记密码？" }));
  const recovery = await screen.findByRole("dialog", { name: "重置密码" });
  expect(recovery).toBeVisible();
  expect(recovery).toHaveAttribute("data-side", "bottom");
  expect(
    within(recovery).getByRole("button", { name: "邮箱", pressed: true }),
  ).toBeVisible();
  const channel = within(recovery).getByRole("button", { name: "手机号码" });
  const delivery = () =>
    new FormData(recovery.querySelector("form")!).get("channel");
  expect(delivery()).toBe("email");
  await user.click(channel);
  expect(delivery()).toBe("sms");
  expect(screen.getAllByRole("dialog")).toHaveLength(1);
  await user.keyboard("{Escape}");
  expect(screen.getByText("Use your staff account")).toBeVisible();
  expect(await screen.findByRole("textbox", { name: "登录账号" })).toBe(
    account,
  );
  expect(screen.getByLabelText("登录密码", { exact: true })).toBe(password);
  expect(account).toHaveValue("staff");
  expect(password).toHaveValue("TestOnly!2026Secure");
  expect(password).toHaveAttribute("type", "password");
  client.clear();
});

it.each([
  ["/login", "/home"],
  ["/home?tab=apps", "/home?tab=apps"],
  ["/me", "/me"],
  ["/approval", "/approval"],
  ["/approval/inbox/processed?q=Paris", "/approval/inbox/processed?q=Paris"],
])("signs in from %s and returns to %s", async (path, expected) => {
  await changeLanguage("en");
  vi.stubGlobal("fetch", async (url: string) => {
    if (url === "/api/auth/login") return Response.json({ profile });
    if (url === "/api/auth/federation/providers") return Response.json([]);
    if (url === "/api/public/branding") return Response.json({ entries: [] });
    return Response.json({ code: "unauthenticated" }, { status: 401 });
  });
  const { client, router } = renderLogin(path);
  const user = userEvent.setup();
  await user.type(
    await screen.findByRole("textbox", { name: "Account" }),
    "staff",
  );
  await user.type(
    screen.getByLabelText("Password", { exact: true }),
    "TestOnly!2026Secure",
  );
  await user.click(screen.getByRole("button", { name: "Sign in" }));
  expect(
    await screen.findByRole("heading", { name: "Verified account" }),
  ).toBeVisible();
  const { pathname, search } = router.state.location;
  expect(pathname + search).toBe(expected);
  client.clear();
});

it.each([
  "//outside.invalid/me",
  "https://outside.invalid/home",
  "/ai",
  "/account-security",
  "/approval/../login",
  "/approval/%2e%2e/ai",
])("ignores a non-mobile return address %s", async (returnTo) => {
  vi.stubGlobal("fetch", async (url: string) => {
    if (url === "/api/auth/me") return Response.json(profile);
    if (url === "/api/auth/federation/providers") return Response.json([]);
    return Response.json({ entries: [] });
  });
  const { client, router } = renderLogin("/login", returnTo);
  expect(
    await screen.findByRole("heading", { name: "Verified account" }),
  ).toBeVisible();
  expect(router.state.location.pathname).toBe("/home");
  client.clear();
});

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
    const { client, router } = renderLogin(path);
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
    expect(router.state.location.pathname).toBe("/home");
    expect(attempts).toEqual([
      { ...credentials, password: "wrong password" },
      credentials,
      { ...credentials, mfaCode: "000000" },
      { ...credentials, [field]: code },
    ]);
    client.clear();
  },
);
