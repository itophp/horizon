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
import { useWorkspaceActive, WorkspaceHost } from "./workspace";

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
