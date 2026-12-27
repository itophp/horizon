import { beforeEach, expect, it, vi } from "vitest";
import {
  act,
  render,
  renderHook,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter } from "react-router";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider, useAuth } from "./auth";
import type { SessionProfile } from "@/api/generated/models";
import { getIdentityMeQueryKey } from "@/api/generated/baseline";
import { ApiError } from "@/api/client/request";
import { WebMcpProvider } from "@/features/webmcp/provider";
import { consoleMenuScope } from "./console-menu-scope";
import { readConsoleMenus, saveConsoleMenus } from "./console-menu-cache";
const api = vi.hoisted(() => ({
  me: vi.fn(),
  renew: vi.fn(),
  logout: vi.fn(),
  csrf: vi.fn(),
}));
vi.mock("@/api/generated/baseline", async (original) => ({
  ...(await original<typeof import("@/api/generated/baseline")>()),
  identityMe: api.me,
  identityRefreshSession: api.renew,
  identityLogout: api.logout,
}));
vi.mock("@/api/client/request", async (original) => ({
  ...(await original<typeof import("@/api/client/request")>()),
  setCSRFToken: api.csrf,
}));
function profile(version: string): SessionProfile {
  return {
    authorizationVersion: version.repeat(64),
    tenantId: "tenant-a",

    csrfToken: "test-nonce",
    permissions: ["identity.accounts.admin.read"],
    account: {
      id: 1,
      username: "demo",
      isAdmin: false,
      status: "active",
    },
  };
}
function Probe() {
  const auth = useAuth();
  return (
    <>
      <span>{auth.profile?.authorizationVersion}</span>
      <input aria-label="Draft" />
      <button
        onClick={() => {
          void auth.refresh();
        }}
      >
        Refresh policy
      </button>
    </>
  );
}
function Draft() {
  const { profile } = useAuth();
  return profile ? (
    <WebMcpProvider>
      <input aria-label="Session draft" />
    </WebMcpProvider>
  ) : null;
}
function mountSession() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const { result } = renderHook(useAuth, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <AuthProvider>
            {children}
            <Draft />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>
    ),
  });
  return { client, result };
}
function mount() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <Probe />
      </AuthProvider>
    </QueryClientProvider>,
  );
  return client;
}
beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  api.me.mockResolvedValue({
    status: 200,
    data: profile("a"),
    headers: new Headers(),
  });
});
it.each([401, 403])(
  "forgets a session rejected with %i even if the next Me read times out",
  async (status) => {
    const { client, result } = mountSession();
    await screen.findByLabelText("Session draft");
    const scope = consoleMenuScope(profile("a"));
    saveConsoleMenus(scope, []);
    client.setQueryData(["private-records"], "private");
    const revoked = vi.fn();
    window.addEventListener("baseline:webmcp-revoke", revoked, { once: true });
    const denied = new ApiError(
      status === 401 ? "unauthenticated" : "forbidden",
      status,
    );
    api.me
      .mockRejectedValueOnce(denied)
      .mockRejectedValueOnce(new ApiError("request_timeout", 0));
    await act(async () => result.current.refresh());
    await waitFor(() => expect(result.current.error).toBe(denied));
    expect(result.current.profile).toBeUndefined();
    expect(client.getQueryData(["private-records"])).toBeUndefined();
    expect(readConsoleMenus(scope)).toBeUndefined();
    expect(revoked).toHaveBeenCalledTimes(1);
    expect(api.csrf).toHaveBeenLastCalledWith("");
    await act(async () => result.current.refresh());
    await waitFor(() =>
      expect(result.current.error).toMatchObject({ code: "request_timeout" }),
    );
    expect(result.current.profile).toBeUndefined();
    expect(screen.queryByLabelText("Session draft")).toBeNull();
    expect(client.getQueryData(getIdentityMeQueryKey())).not.toMatchObject({
      status: 200,
    });
    expect(api.csrf).toHaveBeenLastCalledWith("");
  },
);

it.each(["Me", "renewal"])(
  "preserves the editor and private cache while revoking old tools on %s token rotation",
  async (source) => {
    const { client, result } = mountSession();
    const input = await screen.findByLabelText("Session draft");
    await userEvent.setup().type(input, "Keep this edit");
    client.setQueryData(["private-records"], "current");
    const revoked = vi.fn();
    window.addEventListener("baseline:webmcp-revoke", revoked, { once: true });
    const next = { ...profile("a"), csrfToken: "rotated" };
    if (source === "Me") {
      api.me.mockResolvedValueOnce({
        status: 200,
        data: next,
        headers: new Headers(),
      });
      await act(async () => result.current.refresh());
    } else {
      api.renew.mockResolvedValueOnce({
        status: 200,
        data: { profile: next },
        headers: new Headers(),
      });
      await act(async () =>
        result.current.renewSession!(
          { password: "test" },
          new AbortController().signal,
        ),
      );
    }
    await waitFor(() =>
      expect(result.current.profile?.csrfToken).toBe("rotated"),
    );
    expect(screen.getByLabelText("Session draft")).toBe(input);
    expect(input).toHaveValue("Keep this edit");
    expect(client.getQueryData(["private-records"])).toBe("current");
    expect(revoked).toHaveBeenCalledTimes(1);
    expect(api.csrf).toHaveBeenLastCalledWith("rotated");
  },
);

it("cancels Me and renewal at logout and ignores both late responses", async () => {
  const { client, result } = mountSession();
  await screen.findByLabelText("Session draft");
  let finishMe!: (response: unknown) => void;
  let finishRenew!: (response: unknown) => void;
  api.me.mockReturnValueOnce(
    new Promise((resolve) => {
      finishMe = resolve;
    }),
  );
  api.renew.mockReturnValueOnce(
    new Promise((resolve) => {
      finishRenew = resolve;
    }),
  );
  const pending = result.current.refresh();
  const renewing = result.current.renewSession!(
    { password: "test" },
    new AbortController().signal,
  );
  const meSignal = api.me.mock.calls.at(-1)![0].signal;
  const renewalSignal = api.renew.mock.calls[0][1].signal;
  await act(async () => result.current.signOut());
  await waitFor(() => expect(result.current.profile).toBeUndefined());
  expect(meSignal.aborted).toBe(true);
  expect(renewalSignal.aborted).toBe(true);
  client.setQueryData(["private-records"], "new scope");
  await act(async () => {
    finishMe({ status: 200, data: profile("b"), headers: new Headers() });
    finishRenew({
      status: 200,
      data: { profile: profile("a") },
      headers: new Headers(),
    });
    await expect(renewing).rejects.toMatchObject({ name: "AbortError" });
    await pending;
  });
  expect(result.current.profile).toBeUndefined();
  expect(client.getQueryData(["private-records"])).toBe("new scope");
  expect(api.csrf).toHaveBeenLastCalledWith("");
});
it("keeps the current editor on a temporary failure but discards it on an organization change with the same version", async () => {
  const { client, result } = mountSession();
  const input = await screen.findByLabelText("Session draft");
  client.setQueryData(["private-records"], "first organization");
  api.me
    .mockRejectedValueOnce(new ApiError("unavailable", 503))
    .mockResolvedValueOnce({
      status: 200,
      data: { ...profile("a"), actingOrganizationId: 2 },
      headers: new Headers(),
    });
  await act(async () => result.current.refresh());
  await waitFor(() =>
    expect(result.current.error).toMatchObject({ status: 503 }),
  );
  expect(screen.getByLabelText("Session draft")).toBe(input);
  expect(client.getQueryData(["private-records"])).toBe("first organization");
  await act(async () => result.current.refresh());
  await waitFor(() =>
    expect(result.current.profile?.actingOrganizationId).toBe(2),
  );
  expect(screen.getByLabelText("Session draft")).not.toBe(input);
  expect(client.getQueryData(["private-records"])).toBeUndefined();
});
it("clears private cached data before publishing a scope-only authorization change", async () => {
  const client = mount();
  await screen.findByText("a".repeat(64));
  client.setQueryData(["private-records"], "old scope rows");
  api.me.mockResolvedValue({
    status: 200,
    data: profile("b"),
    headers: new Headers(),
  });
  await userEvent
    .setup()
    .click(screen.getByRole("button", { name: "Refresh policy" }));
  await screen.findByText("b".repeat(64));
  expect(client.getQueryData(["private-records"])).toBeUndefined();
});
it("preserves draft and cache when authorization is unchanged", async () => {
  const client = mount();
  await screen.findByText("a".repeat(64));
  client.setQueryData(["private-records"], "same scope rows");
  const user = userEvent.setup();
  await user.type(screen.getByRole("textbox", { name: "Draft" }), "Keep me");
  await user.click(screen.getByRole("button", { name: "Refresh policy" }));
  await waitFor(() => expect(api.me).toHaveBeenCalledTimes(2));
  expect(screen.getByRole("textbox", { name: "Draft" })).toHaveValue("Keep me");
  expect(client.getQueryData(["private-records"])).toBe("same scope rows");
});
