import { ApiError } from "@/api/client/request";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import {
  createMemoryRouter,
  Link,
  RouterProvider,
  useParams,
  useSearchParams,
} from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { runtimeRead } from "@/lib/capabilities";
import { useProtocolData } from "./protocol/data-resolver";
import type { ApplicationV3, ProtocolProvider } from "./protocol/types";
import {
  useWorkspaceActive,
  useWorkspaceDraft,
  WorkspaceHost,
} from "./workspace";

vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));

const pageIds = Array.from({ length: 8 }, (_, index) => String(index + 1));
const pollInterval = 1_000;
const provider: ProtocolProvider = {
  id: "list",
  adapter: "capability",
  inputSchema: "",
  outputSchema: "",
  permission: "authenticated",
  capability: { name: "test.page.read", version: "1.0.0" },
  input: [
    {
      target: "page",
      value: {
        kind: "path",
        path: "route.page",
        literal: "",
        items: [],
        fields: [],
      },
    },
  ],
  resultPath: "",
  keyField: "",
  labelField: "",
  pagination: "none",
  pageSize: 0,
  pollInterval,
  staleTimeMs: 60_000,
  tags: [],
};
const application: ApplicationV3 = {
  id: "workspace-test",
  version: "1.0.0",
  schemaVersion: "3.0",
  source: "test",
  runtimeCompatibility: "",
  labelKey: "test",
  permission: "authenticated",
  route: "/page",
  providers: [provider],
  pages: [],
};
const identity = "test-account";
const providerQueryKey = [
  "protocol-v3",
  identity,
  application.id,
  application.version,
];
const providers = new Map([[provider.id, provider]]);

function TestShell({ readShell }: { readShell: () => Promise<string> }) {
  useQuery({
    queryKey: ["test-shell"],
    queryFn: readShell,
    enabled: useWorkspaceActive(),
  });
  return (
    <>
      <nav>
        {pageIds.map((page) => (
          <Link key={page} to={`/page/${page}?filter=${page}`}>
            Page {page}
          </Link>
        ))}
      </nav>
      <WorkspaceHost />
    </>
  );
}

function TestPage() {
  const page = useParams().page ?? "missing";
  const [params] = useSearchParams();
  const [draft, setDraft] = useState("");
  const data = useProtocolData({
    application,
    page: {
      id: page,
      schemaVersion: application.schemaVersion,
      route: "/page/:page",
      titleKey: "test",
      permission: "authenticated",
      root: { type: "layout" },
    },
    occurrences: [
      {
        key: "result",
        path: "",
        spec: { id: "result", provider: provider.id },
      },
    ],
    providers,
    scope: { route: { page } },
    identity,
  });
  return (
    <>
      <h1>Workspace {page}</h1>
      <p>Filter {params.get("filter")}</p>
      <p>
        {typeof data.values.result === "string" ? data.values.result : null}
      </p>
      <label>
        Draft for page {page}
        <input
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
        />
      </label>
    </>
  );
}

afterEach(() => vi.useRealTimers());

it("releases read-only details on departure while preserving the editor draft", async () => {
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: [
          { path: "/edit", element: <input aria-label="Draft" /> },
          {
            path: "/notifications/:id",
            handle: { keepMounted: false },
            element: <article>Message</article>,
          },
        ],
      },
    ],
    { initialEntries: ["/edit"] },
  );
  const { container } = render(<RouterProvider router={router} />);
  await userEvent.setup().type(screen.getByLabelText("Draft"), "Keep this");
  for (let id = 1; id <= 100; id++) {
    await act(async () => {
      await router.navigate(`/notifications/${id}`);
    });
  }
  expect(container.querySelectorAll(".workspace-tab")).toHaveLength(2);
  expect(screen.getByText("Message")).toBeVisible();
  await act(async () => {
    await router.navigate("/edit");
  });
  expect(container.querySelectorAll(".workspace-tab")).toHaveLength(1);
  expect(screen.getByLabelText("Draft")).toHaveValue("Keep this");
  router.dispose();
});

it("polls only the visible page and resumes a stale page with its draft intact", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const user = userEvent.setup();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const readShell = vi.fn(async () => "Shell data");
  const readPage = vi
    .mocked(runtimeRead)
    .mockImplementation(async (_, { page }) => `Data for page ${page}`);
  const router = createMemoryRouter(
    [
      {
        element: <TestShell readShell={readShell} />,
        children: [{ path: "/page/:page", element: <TestPage /> }],
      },
    ],
    { initialEntries: ["/page/1?filter=1"] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );

  expect(await screen.findByText("Data for page 1")).toBeVisible();
  await user.type(
    screen.getByRole("textbox", { name: "Draft for page 1" }),
    "Keep my draft",
  );
  for (const page of pageIds.slice(1)) {
    await user.click(screen.getByRole("link", { name: `Page ${page}` }));
  }
  expect(screen.getByRole("heading", { name: "Workspace 8" })).toBeVisible();
  expect(screen.getByText("Filter 1")).not.toBeVisible();
  expect(screen.getByText("Data for page 1")).not.toBeVisible();
  const pageQueries = client
    .getQueryCache()
    .findAll({ queryKey: providerQueryKey });
  expect(pageQueries).toHaveLength(8);
  expect(
    pageQueries
      .filter((query) => query.isActive())
      .map((query) => query.queryKey[providerQueryKey.length]),
  ).toEqual(["8"]);

  readPage.mockClear();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(pollInterval);
  });
  expect(readPage.mock.calls.map(([, input]) => input.page)).toEqual(["8"]);

  readPage.mockClear();
  await client.invalidateQueries({
    queryKey: [...providerQueryKey, "1"],
    refetchType: "none",
  });
  expect(readPage).not.toHaveBeenCalled();
  await user.click(screen.getByRole("link", { name: "Page 1" }));
  expect(screen.getByRole("textbox", { name: "Draft for page 1" })).toHaveValue(
    "Keep my draft",
  );
  expect(screen.getByText("Filter 1")).toBeVisible();
  expect(readPage.mock.calls.map(([, input]) => input.page)).toEqual(["1"]);

  readPage.mockClear();
  await user.click(screen.getByRole("link", { name: "Page 8" }));
  expect(screen.getByText("Data for page 8")).toBeVisible();
  expect(readPage).not.toHaveBeenCalled();
  expect(readShell).toHaveBeenCalledOnce();
});

it("bounds restorable Runtime views, retaining only live editors beyond the limit", async () => {
  function Route() {
    const { id } = useParams();
    const [draft, setDraft] = useState("");
    useWorkspaceDraft(draft.length > 0);
    return (
      <input
        aria-label={`Editor ${id}`}
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
      />
    );
  }
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: [
          {
            path: "/detail/:id",
            element: <Route />,
            handle: { runtimePage: true },
          },
        ],
      },
    ],
    { initialEntries: ["/detail/0"] },
  );
  const { container } = render(<RouterProvider router={router} />);
  const user = userEvent.setup();
  const editor = screen.getByLabelText("Editor 0");
  await user.type(editor, "Keep this");
  async function visit(id: number) {
    await act(async () => {
      await router.navigate(`/detail/${id}`);
    });
  }
  for (let id = 1; id <= 50; id++) await visit(id);
  expect(container.querySelectorAll(".workspace-tab")).toHaveLength(9);
  expect(screen.queryByLabelText("Editor 1")).toBeNull();
  expect(screen.getByLabelText("Editor 43")).not.toBeVisible();
  await visit(0);
  expect(editor).toBeVisible();
  expect(editor).toHaveValue("Keep this");
  await user.clear(editor);
  for (let id = 51; id <= 60; id++) await visit(id);
  expect(container.querySelectorAll(".workspace-tab")).toHaveLength(8);
  expect(editor).not.toBeInTheDocument();
  router.dispose();
});

it("stops provider timers after access is denied and rechecks on activation", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const read = vi
    .mocked(runtimeRead)
    .mockReset()
    .mockRejectedValueOnce(new ApiError("forbidden", 403))
    .mockResolvedValue("Authorized");
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: [
          { path: "/page/:page", element: <TestPage /> },
          { path: "/other", element: <span /> },
        ],
      },
    ],
    { initialEntries: ["/page/1"] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await act(async () => {
    await vi.advanceTimersByTimeAsync(pollInterval * 3);
  });
  expect(read).toHaveBeenCalledOnce();
  await act(async () => {
    await router.navigate("/other");
  });
  await act(async () => {
    await router.navigate("/page/1");
  });
  expect(await screen.findByText("Authorized")).toBeVisible();
  expect(read).toHaveBeenCalledTimes(2);
  router.dispose();
});
