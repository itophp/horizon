import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { AiUsageSummaryOutput } from "@/api/generated/capability-ai-config";
import {
  runtimeDeploymentCandidates,
  type RuntimeApplicationV2,
} from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { downloadContent } from "@/features/governance/shared";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeExecute, runtimeRead } from "@/lib/capabilities";
import { chooseOption } from "@/test/choose-option";

const session = vi.hoisted(() => ({
  tenantId: "usage-tenant",
  account: { id: 21 },
  identityBindingId: "one",
  permissions: ["ai.usage.summary"],
}));
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: vi.fn(),
  runtimeExecute: vi.fn(),
}));
vi.mock("@/features/governance/shared", async (original) => ({
  ...(await original<typeof import("@/features/governance/shared")>()),
  downloadContent: vi.fn(),
}));

const catalog = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const latestVersion = runtimeDeploymentCandidates
  .filter((plugin) => plugin.pluginId === "builtin:ai-usage")
  .map((plugin) => plugin.version)
  .sort((a, b) => b.localeCompare(a, "en", { numeric: true }))[0];
const application = catalog.find(
  (app) => app.id === "ai-usage" && app.version === latestVersion,
)!.protocol!;
const page = application.pages.find((entry) => entry.route === "/ai/usage")!;
const totals: AiUsageSummaryOutput["current"] = {
  requests: 3,
  runs: 2,
  measured: 3,
  reported: 3,
  totalTokens: 1234,
  inputMeasured: 3,
  inputTokens: 1000,
  outputMeasured: 3,
  outputTokens: 234,
  dimension: "",
  bucket: "",
  version: "",
  failedTokens: 0,
  failures: 0,
  p95RunTokens: 1000,
  averageRunTokens: 617,
  measuredRuns: 2,
};
const requestRow = {
  id: "cc3e08b7-3379-454b-a588-59bdf04f05bc",
  startedAt: "2026-01-02T12:00:00Z",
  agent: "usage-agent",
  version: "1",
  model: "first-page-model",
  provider: "test",
  origin: "workbench",
  invocationId: "",
  modelConfiguration: "",
  runRef: "ai:1",
  scene: "",
  status: "succeeded",
  usageStatus: "reported",
};

beforeEach(async () => {
  await changeLanguage("en", false);
  vi.resetAllMocks();
  session.identityBindingId = "one";
  session.permissions = ["ai.usage.summary"];
  vi.mocked(runtimeRead).mockImplementation(async (name, input) => {
    if (name === "ai.usage.summary")
      return {
        current: totals,
        previous: totals,
        workspaceAvailable: false,
      } satisfies AiUsageSummaryOutput;
    if (name === "ai.usage.list")
      return input.cursor
        ? { items: [{ ...requestRow, model: "second-page-model" }] }
        : { items: [requestRow], nextCursor: "next-request" };
    throw new Error("Unexpected provider " + name);
  });
});

function mount(path: string, readOnly = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const renderPage = () => (
    <MemoryRouter initialEntries={[path]}>
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <ProtocolPage
            application={application}
            page={page}
            readOnly={readOnly}
          />
        </I18nextProvider>
      </QueryClientProvider>
    </MemoryRouter>
  );
  const view = render(renderPage());
  return () => view.rerender(renderPage());
}

it("uses the final period for the summary and request Providers and resets the cursor on filter changes", async () => {
  session.permissions.push("ai.usage.list");
  const user = userEvent.setup();
  mount("/ai/usage?zone=UTC&from=2026-01-01&to=2026-01-03");
  expect(await screen.findByText("1,234")).toBeVisible();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.summary",
    expect.objectContaining({
      from: "2026-01-01",
      to: "2026-01-03",
      zone: "UTC",
    }),
    expect.any(AbortSignal),
    "1.0.0",
  );
  expect(screen.queryByRole("tab", { name: "Agent rankings" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Export CSV" })).toBeNull();
  expect(vi.mocked(runtimeRead).mock.calls.map(([name]) => name)).toEqual([
    "ai.usage.summary",
  ]);
  await user.click(screen.getByRole("tab", { name: "Model requests" }));
  expect(await screen.findByText("first-page-model")).toBeVisible();
  const table = screen.getByRole("table");
  const next = screen.getByRole("button", { name: "Next page" });
  await user.click(next);
  expect(table).toHaveAttribute("aria-busy", "true");
  expect(screen.queryByText("first-page-model")).not.toBeInTheDocument();
  expect(next).toBeDisabled();
  expect(await screen.findByText("second-page-model")).toBeVisible();
  expect(table).toBeInTheDocument();
  expect(next).toBeInTheDocument();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.list",
    expect.objectContaining({
      cursor: "next-request",
      limit: 30,
      sort: "time",
    }),
    expect.any(AbortSignal),
    "1.0.0",
  );
  const period = screen.getByRole("combobox", { name: "Date range" });
  await chooseOption(user, period, "Yesterday");
  await chooseOption(user, period, "Last 30 days");
  expect(table).toBeInTheDocument();
  await waitFor(() => {
    const inputs = (name: string) =>
      vi
        .mocked(runtimeRead)
        .mock.calls.filter(([capability]) => capability === name)
        .at(-1)?.[1];
    const summary = inputs("ai.usage.summary");
    const list = inputs("ai.usage.list");
    expect(summary?.zone).toBe("UTC");
    expect(
      Date.parse(String(summary?.to)) - Date.parse(String(summary?.from)),
    ).toBe(30 * 86400000);
    expect(list).toMatchObject({
      from: summary?.from,
      to: summary?.to,
      sort: "time",
    });
    expect(list?.cursor).toBeUndefined();
  });
  expect(await screen.findByText("first-page-model")).toBeVisible();
});

it("displays the report preview without starting providers or exposing actions", async () => {
  session.permissions.push("ai.usage.series", "ai.usage.export");
  mount("/ai/usage?zone=UTC&from=2026-01-01&to=2026-01-03", true);
  expect(await screen.findByText("Start date")).toBeVisible();
  expect(screen.getByText("2026-01-01")).toBeVisible();
  expect(screen.getByText("End date")).toBeVisible();
  expect(screen.getByText("2026-01-02")).toBeVisible();
  expect(screen.queryByRole("combobox", { name: "Date range" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Export CSV" })).toBeNull();
  expect(runtimeRead).not.toHaveBeenCalled();
  expect(runtimeExecute).not.toHaveBeenCalled();
});

it("recovers a custom date range with an invalid end date in a shared link", async () => {
  mount("/ai/usage?range=custom&zone=UTC&to=12%2F01%2F2026");
  expect(await screen.findByLabelText("End date")).toHaveValue(
    new Date().toISOString().slice(0, 10),
  );
  expect(await screen.findByText("1,234")).toBeVisible();
});

it("discards a late export after switching identity and downloads the new identity's own result", async () => {
  session.permissions.push("ai.usage.export");
  const user = userEvent.setup();
  type Result = Awaited<ReturnType<typeof runtimeExecute>>;
  let complete!: (result: Result) => void;
  const pending = new Promise<Result>((resolve) => {
    complete = resolve;
  });
  vi.mocked(runtimeExecute)
    .mockReturnValueOnce(pending)
    .mockResolvedValueOnce({
      status: "succeeded",
      data: { csv: "new data", rows: 1 },
    } as Result);
  const rerender = mount("/ai/usage?zone=UTC&from=2026-01-01&to=2026-01-03");
  const button = await screen.findByRole("button", { name: "Export CSV" });
  await waitFor(() => expect(button).toBeEnabled());
  await user.click(button);
  const [name, version, input, , , , signal] =
    vi.mocked(runtimeExecute).mock.calls[0];
  expect([name, version]).toEqual(["ai.usage.export", "1.0.0"]);
  expect(input).toMatchObject({
    from: "2026-01-01",
    to: "2026-01-03",
    zone: "UTC",
  });
  expect(signal?.aborted).toBe(false);
  session.identityBindingId = "two";
  rerender();
  expect(signal?.aborted).toBe(true);
  await act(async () => {
    complete({
      status: "succeeded",
      data: { csv: "old data", rows: 1 },
    } as Result);
  });
  expect(downloadContent).not.toHaveBeenCalled();
  const next = await screen.findByRole("button", { name: "Export CSV" });
  await waitFor(() => expect(next).toBeEnabled());
  await user.click(next);
  await waitFor(() =>
    expect(downloadContent).toHaveBeenCalledWith(
      expect.stringMatching(/\.csv$/),
      "\uFEFFnew data",
      "text/csv;charset=utf-8",
    ),
  );
});
