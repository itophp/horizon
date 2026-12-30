import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeApplication, runtimeRead } from "@/lib/capabilities";
import { runtimeNavigationQueryKey } from "./catalog";
import { runtimeNavigationFixture } from "./navigation-fixture.test-utils";
import { DynamicApplicationRoute } from "./route";

const session = {
  tenantId: "tenant",
  account: { id: 1 },
  authorizationVersion: "v1",
  permissions: ["project.list", "project.get"],
};
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/lib/capabilities", () => ({
  runtimeRead: vi.fn(),
  runtimeApplication: vi.fn(),
}));
vi.mock("./display-adapters", () => ({}));
vi.mock("./protocol", () => ({
  ProtocolPage: ({ readOnly }: { readOnly: boolean }) => (
    <input aria-label="Draft" readOnly={readOnly} />
  ),
}));

const projects = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).find((app) => app.id === "projects")!;
const catalog = runtimeNavigationFixture([projects]);

beforeEach(async () => {
  await changeLanguage("en", false);
  vi.resetAllMocks();
  session.authorizationVersion = "v1";
  vi.mocked(runtimeRead).mockResolvedValue(catalog);
  vi.mocked(runtimeApplication).mockResolvedValue(projects);
});

function mount() {
  const client = new QueryClient();
  const router = createMemoryRouter(
    [{ path: "*", element: <DynamicApplicationRoute /> }],
    { initialEntries: ["/projects"] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return {
    navigate: (path: string) => act(async () => router.navigate(path)),
    refresh: (queryKey: readonly string[]) =>
      act(async () => client.invalidateQueries({ queryKey })),
  };
}

const targets = [
  { name: "catalog", key: runtimeNavigationQueryKey, read: runtimeRead },
  { name: "definition", key: ["runtime-definition"], read: runtimeApplication },
];

it.each(targets)(
  "keeps a draft through a transient $name failure and retry",
  async ({ key, read, name }) => {
    const user = userEvent.setup();
    const { refresh } = mount();
    const input = await screen.findByRole("textbox");
    await user.type(input, "Keep me");
    vi.mocked(read).mockRejectedValueOnce(
      new ApiError("request_network_failure", 0),
    );
    await refresh(key);
    expect(await screen.findByRole("alert")).toHaveTextContent(/network/i);
    expect(screen.getByRole("textbox")).toBe(input);
    if (name === "definition") expect(input).toHaveAttribute("readonly");
    await user.click(screen.getByRole("button", { name: /try again/i }));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(screen.getByRole("textbox")).toHaveValue("Keep me");
    expect(input).not.toHaveAttribute("readonly");
    expect(read).toHaveBeenCalledTimes(3);
  },
);

it.each(targets)(
  "does not restore a revoked $name when retry fails transiently",
  async ({ key, read }) => {
    const user = userEvent.setup();
    const { refresh } = mount();
    await screen.findByRole("textbox");
    vi.mocked(read).mockRejectedValueOnce(new ApiError("forbidden", 403));
    await refresh(key);
    expect(await screen.findByRole("alert")).toHaveTextContent(/permission/i);
    expect(screen.queryByRole("textbox")).toBeNull();
    vi.mocked(read).mockRejectedValueOnce(new ApiError("request_timeout", 0));
    await user.click(screen.getByRole("button", { name: /try again/i }));
    await waitFor(() =>
      expect(screen.getByRole("alert")).not.toHaveTextContent(/permission/i),
    );
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(read).toHaveBeenCalledTimes(3);
  },
);

it.each(targets)(
  "does not use a stale $name for a new target in the same application",
  async ({ key, read }) => {
    const { refresh, navigate } = mount();
    await screen.findByRole("textbox");
    vi.mocked(read).mockRejectedValue(new ApiError("unavailable", 503));
    await refresh(key);
    await screen.findByRole("alert");
    await navigate("/projects/7");
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.getByRole("alert")).toBeVisible();
  },
);

it("drops the old page when the authorization version changes", async () => {
  const { navigate } = mount();
  await screen.findByRole("textbox");
  session.authorizationVersion = "v2";
  vi.mocked(runtimeRead).mockRejectedValue(new ApiError("unavailable", 503));
  await navigate("/projects?page=2");
  await screen.findByRole("alert");
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(runtimeApplication).toHaveBeenCalledOnce();
});

it("discards malformed definitions instead of retaining the last rendering", async () => {
  const { refresh } = mount();
  await screen.findByRole("textbox");
  vi.mocked(runtimeApplication).mockResolvedValueOnce({});
  await refresh(["runtime-definition"]);
  expect(await screen.findByRole("alert")).toHaveTextContent("schema_invalid");
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByRole("button", { name: /try again/i })).toBeVisible();
});
