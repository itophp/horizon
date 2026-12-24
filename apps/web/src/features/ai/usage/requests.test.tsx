import {
  act,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";
import { aiStatus } from "@/api/generated/baseline";
import { downloadContent } from "@/features/governance/shared";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeRead } from "@/lib/capabilities";
import { AIUsageDashboard } from "./dashboard";
import { UsageRequests } from "./requests";
import { useRuntimeUsageLocation } from "./runtime-location";

const session = vi.hoisted(() => ({
  tenantId: "test-workspace",
  account: { id: 1 },
  identityBindingId: "test-binding",
  permissions: ["ai.usage.list", "ai.usage.get"],
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => session,
}));
vi.mock("@/features/governance/shared", () => ({ downloadContent: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));
vi.mock("@/api/generated/baseline", () => ({ aiStatus: vi.fn() }));

it("keeps missing tokens distinct and resolves a request within the selected run", async () => {
  await changeLanguage("en", false);
  const row = {
    id: "3f3cb46e-b81e-4df7-aaf4-bb7f2d5d26e9",
    runRef: "ai:44",
    agent: "test-agent",
    agentName: "Initial name",
    agentNameStatus: "published",
    agentSource: "binding",
    purpose: "correction",
    version: "1",
    origin: "workbench",
    scene: "",
    provider: "fixture",
    model: "fixture-model",
    modelConfiguration: "fixture-profile",
    invocationId: "",
    startedAt: "2026-01-19T01:30:00Z",
    inputTokens: 0,
    status: "succeeded",
    usageStatus: "partial",
  };
  const cacheCases = [
    {
      id: "reported-cache",
      startedAt: "2026-01-19T02:00:00Z",
      inputTokens: 120,
      cachedTokens: 30,
      expected: ["30", "90", "25%"],
    },
    {
      id: "zero-cache",
      startedAt: "2026-01-19T03:00:00Z",
      inputTokens: 75,
      cachedTokens: 0,
      expected: ["0", "75", "0%"],
    },
    {
      id: "zero-input",
      startedAt: "2026-01-19T04:00:00Z",
      inputTokens: 0,
      cachedTokens: 0,
      expected: ["0", "0", "Unknown"],
    },
    {
      id: row.id,
      startedAt: row.startedAt,
      inputTokens: 0,
      cachedTokens: undefined,
      expected: ["Unknown", "Unknown", "Unknown"],
    },
  ];
  const logged = cacheCases.map(
    ({ id, startedAt, inputTokens, cachedTokens }) => ({
      ...row,
      id,
      startedAt,
      inputTokens,
      cachedTokens,
    }),
  );
  vi.mocked(runtimeRead).mockImplementation(async (name, input) =>
    name === "ai.usage.list"
      ? { items: logged }
      : logged.find((item) => item.id === input.id),
  );
  const base = {
    from: "2026-01-19",
    to: "2026-01-20",
    zone: "UTC",
    runRef: "ai:44",
  };
  const user = userEvent.setup();
  render(
    <MemoryRouter>
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <UsageRequests
            base={base}
            formatTime={(value) => value}
            format={String}
          />
        </I18nextProvider>
      </QueryClientProvider>
    </MemoryRouter>,
  );
  const button = await screen.findByRole("button", { name: row.startedAt });
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.list",
    expect.objectContaining({ runRef: "ai:44", sort: "sequence" }),
    expect.any(AbortSignal),
  );
  expect(screen.getAllByText("Unknown").length).toBeGreaterThan(0);
  const headers = screen.getAllByRole("columnheader");
  const cacheHeaders = [
    "Cached input tokens",
    "Uncached input tokens",
    "Input cache hit rate",
  ].map((label) =>
    headers.indexOf(screen.getByRole("columnheader", { name: label })),
  );
  for (const entry of cacheCases) {
    const requestRow = screen.getByRole("row", {
      name: new RegExp(entry.startedAt),
    });
    const cells = within(requestRow).getAllByRole("cell");
    expect(cacheHeaders.map((index) => cells[index].textContent)).toEqual(
      entry.expected,
    );
  }
  await user.click(button);
  expect(await screen.findByText(row.id)).toBeVisible();
  const detail = within(screen.getByRole("dialog"));
  expect(detail.getByText("Initial name")).toBeVisible();
  expect(detail.getByText("Scene binding")).toBeVisible();
  expect(detail.getByText("Format correction")).toBeVisible();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.get",
    expect.objectContaining({ id: row.id, runRef: "ai:44" }),
    expect.any(AbortSignal),
  );
  const dialog = screen.getByRole("dialog");
  expect(
    within(dialog).getByText("Input cache hit rate").nextElementSibling,
  ).toHaveTextContent("Unknown");
});

it("discards a CSV arriving after the active identity changes", async () => {
  await changeLanguage("en", false);
  const original = { ...session };
  session.permissions = ["ai.usage.summary", "ai.usage.export"];
  try {
    let finishExport!: (result: { csv: string; rows: number }) => void;
    const pending = new Promise<{ csv: string; rows: number }>((resolve) => {
      finishExport = resolve;
    });
    let exportSignal: AbortSignal | undefined;
    vi.mocked(runtimeRead).mockImplementation(async (name, _input, signal) => {
      if (name === "ai.usage.export") {
        exportSignal = signal;
        return pending;
      }
      return { current: { requests: 1, runs: 1, reported: 1 }, items: [] };
    });
    const client = new QueryClient();
    const page = () => (
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <I18nextProvider i18n={i18n}>
            <AIUsageDashboard props={{}} readOnly={false} emit={vi.fn()} />
          </I18nextProvider>
        </QueryClientProvider>
      </MemoryRouter>
    );
    const user = userEvent.setup();
    const view = render(page());
    const button = screen.getByRole("button", { name: "Export CSV" });
    await waitFor(() => expect(button).toBeEnabled());
    await user.click(button);
    expect(exportSignal?.aborted).toBe(false);
    session.identityBindingId = "different-binding";
    view.rerender(page());
    expect(exportSignal?.aborted).toBe(true);
    await act(async () => finishExport({ csv: "usage", rows: 1 }));
    await waitFor(() => expect(button).toBeEnabled());
    expect(downloadContent).not.toHaveBeenCalled();
  } finally {
    Object.assign(session, original);
  }
});

it("shows names in the ranking and drills into the selected Agent by ID", async () => {
  await changeLanguage("en", false);
  const permissions = session.permissions;
  session.permissions = [
    "assistant:use",
    "ai.usage.summary",
    "ai.usage.breakdown",
  ];
  const id = "agent-99422b93";
  const name = "Customer Support";
  const current = {
    requests: 2,
    reported: 1,
    runs: 1,
    measured: 1,
    totalTokens: 10,
    cachedTokens: 3,
    uncachedTokens: 7,
    cacheRate: 0.3,
  };
  try {
    vi.mocked(runtimeRead).mockImplementation(async (capability, input) => {
      if (capability === "ai.usage.summary") return { current };
      if (input.group === "agent")
        return {
          items: [
            {
              ...current,
              dimension: id,
              version: "",
              agentName: name,
              agentNameStatus: "published",
            },
          ],
        };
      return { items: [] };
    });
    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={["/ai/usage?view=rankings&rankBy=version"]}>
        <QueryClientProvider client={new QueryClient()}>
          <I18nextProvider i18n={i18n}>
            <AIUsageDashboard props={{}} readOnly={false} emit={vi.fn()} />
          </I18nextProvider>
        </QueryClientProvider>
      </MemoryRouter>,
    );
    const agent = await screen.findByRole("button", { name });
    expect(aiStatus).not.toHaveBeenCalled();
    expect(screen.queryByRole("combobox", { name: "Group by" })).toBeNull();
    expect(
      within(screen.getByRole("row", { name: /Customer Support/ })).getByText(
        "30%",
      ),
    ).toBeVisible();
    expect(screen.queryByText(id)).toBeNull();
    await user.click(agent);
    await waitFor(() =>
      expect(runtimeRead).toHaveBeenCalledWith(
        "ai.usage.breakdown",
        expect.objectContaining({ agent: id, group: "run" }),
        expect.any(AbortSignal),
      ),
    );
  } finally {
    session.permissions = permissions;
  }
});

it("passes Agent grouping to the Runtime Provider when opening a version-grouped link", () => {
  const permissions = session.permissions;
  session.permissions = ["ai.usage.summary", "ai.usage.breakdown"];
  try {
    const { result } = renderHook(useRuntimeUsageLocation, {
      wrapper: ({ children }) => (
        <MemoryRouter
          initialEntries={["/ai/usage?view=rankings&rankBy=version"]}
        >
          <I18nextProvider i18n={i18n}>{children}</I18nextProvider>
        </MemoryRouter>
      ),
    });
    expect(result.current.input).toMatchObject({
      view: "rankings",
      rankGroup: "agent",
    });
  } finally {
    session.permissions = permissions;
  }
});

it("shows localized cache rates and opens requests from the standard chart data table", async () => {
  await changeLanguage("en", false);
  const permissions = session.permissions;
  session.permissions = [
    "ai.usage.summary",
    "ai.usage.series",
    "ai.usage.list",
  ];
  const current = {
    requests: 2,
    reported: 1,
    runs: 1,
    measured: 1,
    totalTokens: 10,
    inputMeasured: 1,
    inputTokens: 10,
    outputMeasured: 0,
    cachedTokens: 4,
    uncachedTokens: 6,
    cacheRate: 0.4,
    cacheMeasuredRequests: 1,
  };
  const bucketStart = "2026-01-19T00:00:00Z";
  const bucketEnd = "2026-01-20T00:00:00Z";
  try {
    vi.mocked(runtimeRead).mockImplementation(async (capability) => {
      if (capability === "ai.usage.summary") return { current };
      if (capability === "ai.usage.series") {
        return {
          items: [
            {
              ...current,
              outputTokens: 0,
              cacheRate: 0.65,
              bucket: bucketStart,
              bucketStart,
              bucketEnd,
            },
          ],
        };
      }
      return { items: [] };
    });
    const user = userEvent.setup();
    render(
      <MemoryRouter
        initialEntries={[
          "/ai/usage?zone=UTC&grain=day&measure=cacheRate&from=2026-01-19&to=2026-01-20",
        ]}
      >
        <QueryClientProvider client={new QueryClient()}>
          <I18nextProvider i18n={i18n}>
            <AIUsageDashboard props={{}} readOnly={false} emit={vi.fn()} />
          </I18nextProvider>
        </QueryClientProvider>
      </MemoryRouter>,
    );
    expect(
      await screen.findByText("50%", { selector: "strong" }),
    ).toBeVisible();
    expect(screen.getByText("40%", { selector: "strong" })).toBeVisible();
    expect(
      screen.getByText("1 of 2 requests reported usable cache counts"),
    ).toBeVisible();
    const chart = await screen.findByRole("figure", {
      name: i18n.t("ai:usage.trend"),
    });
    await user.click(
      within(chart).getByRole("button", {
        name: i18n.t("runtime:components.chartData"),
      }),
    );
    expect(await within(chart).findByText("65%")).toBeVisible();
    await user.click(
      await within(chart).findByRole("button", { name: "Jan 19" }),
    );
    await waitFor(() =>
      expect(runtimeRead).toHaveBeenCalledWith(
        "ai.usage.list",
        expect.objectContaining({ from: bucketStart, to: bucketEnd }),
        expect.any(AbortSignal),
      ),
    );
  } finally {
    session.permissions = permissions;
  }
});
