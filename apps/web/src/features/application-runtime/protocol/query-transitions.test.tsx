import { readFileSync } from "node:fs";
import {
  QueryClient,
  QueryClientProvider,
  QueryObserver,
} from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it, onTestFinished, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import "../display-adapters";
import { ProtocolPage } from "./protocol-page";
import { invalidateRuntimeData } from "./runtime-invalidation";

const read = vi.hoisted(() => vi.fn());
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: read,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 17, memberships: [] },
    permissions: ["project.list"],
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

function projectList(search: boolean) {
  const application = (
    JSON.parse(
      readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
    ) as RuntimeApplicationV2[]
  ).find((item) => item.id === "projects")?.protocol;
  const page = application?.pages.find((item) => item.id === "project.list");
  if (!application || !page) throw new Error("Missing project list");
  if (search) {
    // Installed definitions can use server search without a filter schema.
    const provider = application.providers.find(
      (item) => item.id === "projects",
    );
    const table = page.root.layout?.children
      ?.flatMap((node) => node.layout?.children ?? [])
      .find((node) => node.component?.kind === "table-panel")?.component;
    if (!provider || !table) throw new Error("Missing project table");
    delete provider.filters;
    table.props.search = true;
  }
  return { application, page };
}

function result(page: number) {
  return {
    items: [
      {
        id: page,
        name: "Sample-" + page,
        code: "P" + page,
        ownerId: 1,
        ownerName: "Owner",
        priority: "high",
        status: "active",
      },
    ],
    page,
    pageSize: 20,
    total: 41,
  };
}

async function setup(search: boolean) {
  await changeLanguage("en", false);
  const props = projectList(search);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  read.mockReset().mockResolvedValue(result(1));
  const router = createMemoryRouter(
    [{ path: "/projects", element: <ProtocolPage {...props} allowed /> }],
    { initialEntries: ["/projects"] },
  );
  const view = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  onTestFinished(() => {
    view.unmount();
    router.dispose();
    client.clear();
  });
  await screen.findByText("Sample-1");
  return { client, router, container: view.container };
}

it.each([true, false])(
  "keeps controls mounted when paging and reuses fresh results (server search %s)",
  async (search) => {
    const { router, container } = await setup(search);
    const panel = container.querySelector(".protocol-page");
    const table = screen.getByRole("table");
    const pagination = container.querySelector(".table-pagination");
    const input = container.querySelector('input:not([type="hidden"])');
    let finish!: (rows: ReturnType<typeof result>) => void;
    read.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    await act(() => router.navigate("/projects?page=2"));
    await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
    for (const control of [panel, table, pagination, input])
      expect(control).toBeInTheDocument();
    expect(table).toHaveAttribute("aria-busy", "true");
    expect(screen.queryByText("Sample-1")).not.toBeInTheDocument();
    await act(async () => finish(result(2)));
    await screen.findByText("Sample-2");
    await act(() => router.navigate(-1));
    await screen.findByText("Sample-1");
    expect(table).toBeInTheDocument();
    expect(read).toHaveBeenCalledTimes(2);
  },
);

it("uses the declared status and priority labels without reloading on a language change", async () => {
  await setup(false);
  const table = screen.getByRole("table");
  expect(table).toHaveTextContent("Active");
  expect(table).toHaveTextContent("High");
  await act(async () => {
    await changeLanguage("zh-CN", false);
  });
  expect(table).toHaveTextContent("进行中");
  expect(table).toHaveTextContent("高");
  expect(read).toHaveBeenCalledTimes(1);
});

it("retains the focused input and cancels obsolete keyword requests", async () => {
  const { container } = await setup(true);
  const input =
    container.querySelector<HTMLInputElement>(".list-search input")!;
  input.focus();
  const obsolete = vi.fn();
  read
    .mockImplementationOnce(
      (_name, _input, signal: AbortSignal) =>
        new Promise((resolve) => {
          signal.addEventListener("abort", () => {
            obsolete();
            resolve(result(2));
          });
        }),
    )
    .mockResolvedValueOnce(result(3));
  fireEvent.change(input, { target: { value: "a" } });
  fireEvent.change(input, { target: { value: "ab" } });
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  expect(read.mock.calls[1][1]).toMatchObject({ keyword: "ab" });
  expect(input).toHaveFocus();
  fireEvent.change(input, { target: { value: "abc" } });
  await screen.findByText("Sample-3");
  expect(obsolete).toHaveBeenCalledTimes(1);
  expect(input).toHaveFocus();
  expect(input).toHaveValue("abc");
  expect(screen.queryByText("Sample-2")).not.toBeInTheDocument();
});

it("keeps same-query results on a transient error and forgets them after revocation", async () => {
  const { client, container } = await setup(false);
  const search = container.querySelector('input:not([type="hidden"])');
  const table = screen.getByRole("table");
  async function fail(error: ApiError) {
    read.mockRejectedValueOnce(error);
    await act(() =>
      client.refetchQueries({ queryKey: ["protocol-v3"], type: "active" }),
    );
    await screen.findByRole("alert");
  }
  await fail(new ApiError("request_network_failure", 0));
  expect(table).toBeInTheDocument();
  expect(screen.getByText("Sample-1")).toBeVisible();
  expect(search).toBeInTheDocument();
  await fail(new ApiError("forbidden", 403));
  await waitFor(() =>
    expect(screen.queryByText("Sample-1")).not.toBeInTheDocument(),
  );
  await fail(new ApiError("request_timeout", 0));
  expect(screen.queryByText("Sample-1")).not.toBeInTheDocument();
});

it("invalidates applications from the same source and explicit dependents only", async () => {
  const client = new QueryClient();
  const { application } = projectList(false);
  const keys = [
    ["protocol-v3", "current", application.id],
    ["protocol-v3", "another", application.id],
    ["protocol-v3", "current", "mail"],
  ];
  for (const key of keys) client.setQueryData(key, 1);
  for (const identity of ["current", "another"]) {
    const queryKey = ["protocol-v3", identity, "related"];
    keys.push(queryKey);
    await client.fetchQuery({
      queryKey,
      meta: { runtimeSource: application.source },
      queryFn: async () => 1,
    });
  }
  await client.fetchQuery({
    queryKey: ["badge"],
    meta: { refreshAfter: ["project.update"] },
    queryFn: async () => 1,
  });
  await invalidateRuntimeData(
    client,
    { identity: "current", application },
    "project.update",
  );
  expect(
    [...keys, ["badge"]].map((key) => client.getQueryState(key)?.isInvalidated),
  ).toEqual([true, false, false, true, false, true]);
  client.clear();
});

it("restarts a still pending initial list read when a write succeeds", async () => {
  const client = new QueryClient();
  const { application } = projectList(true);
  const queryKey = ["protocol-v3", "current", application.id];
  let finish!: (value: string) => void;
  const initial = new Promise<string>((resolve) => {
    finish = resolve;
  });
  const queryFn = vi
    .fn()
    .mockReturnValueOnce(initial)
    .mockResolvedValueOnce("after");
  const observer = new QueryObserver(client, { queryKey, queryFn });
  const unsubscribe = observer.subscribe(() => {});
  onTestFinished(() => {
    unsubscribe();
    client.clear();
  });
  const refresh = invalidateRuntimeData(
    client,
    { identity: "current", application },
    "project.create",
  );
  finish("before");
  await refresh;
  expect(queryFn).toHaveBeenCalledTimes(2);
  expect(client.getQueryData(queryKey)).toBe("after");
});
