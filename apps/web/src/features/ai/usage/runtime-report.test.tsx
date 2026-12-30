import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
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

function mount(path: string, readOnly = false, definition = application) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const renderPage = () => (
    <MemoryRouter initialEntries={[path]}>
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <ProtocolPage
            application={definition}
            page={definition.pages.find(
              (entry) => entry.route === "/ai/usage",
            )!}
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
  // The dashboard renderers load lazily before the filter can start its provider.
  await act(() => vi.dynamicImportSettled());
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
  expect(
    screen.getByRole("columnheader", { name: "Started at" }),
  ).toBeVisible();
  expect(
    within(screen.getByRole("row", { name: /first-page-model/ })).queryByRole(
      "button",
    ),
  ).toBeNull();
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

it("opens the selected run in request order, loads one exchange at a time and closes it on identity change", async () => {
  session.permissions.push(
    "ai.usage.breakdown",
    "ai.usage.list",
    "ai.usage.get",
  );
  const first = {
    ...requestRow,
    origin: "component",
    runRef: "invocation:run-1",
  };
  const second = {
    ...first,
    id: "b99ca09b-53a1-457d-89ab-cf5c784fc993",
    model: "second-model",
  };
  const call = { id: "lookup-1", name: "lookup", arguments: '{"key":"abc"}' };
  const prompt = { role: "user", content: "Find the project" };
  const tools = { role: "assistant", toolCalls: [call] };
  const answer = "<img src=x>project result";
  vi.mocked(runtimeRead).mockImplementation(async (name, input) => {
    if (name === "ai.usage.summary")
      return { current: totals, previous: totals, workspaceAvailable: false };
    if (name === "ai.usage.breakdown")
      return {
        items: [
          {
            ...totals,
            dimension: first.runRef,
            firstAt: first.startedAt,
            runOrigin: first.origin,
            requests: 2,
          },
        ],
      };
    if (name === "ai.usage.list") return { items: [first, second] };
    if (name === "ai.usage.get")
      return input.id === first.id
        ? {
            ...first,
            traceStatus: "available",
            trace: {
              request: [prompt],
              response: [tools],
              partial: false,
              capabilityCalls: [
                {
                  capability: "project.get",
                  version: "1.0.0",
                  status: "succeeded",
                  durationMs: 9,
                  toolCallId: call.id,
                  input: '{"key":"[redacted]"}',
                  output: '{"project":"Project A"}',
                },
              ],
            },
          }
        : {
            ...second,
            traceStatus: "available",
            trace: {
              request: [
                prompt,
                tools,
                { role: "tool", toolCallId: call.id, redacted: true },
              ],
              response: [{ role: "assistant", content: answer }],
              partial: true,
            },
          };
    throw new Error("Unexpected provider " + name);
  });
  const user = userEvent.setup();
  const rerender = mount(
    "/ai/usage?view=runsTab&zone=UTC&from=2026-01-01&to=2026-01-03",
  );
  const run = await screen.findByRole("row", { name: /Runtime component/ });
  expect(
    screen.getByRole("columnheader", { name: "Started at · View requests" }),
  ).toBeVisible();
  await user.click(within(run).getByRole("button"));
  const request = await screen.findByRole("row", { name: /first-page-model/ });
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.list",
    expect.objectContaining({ runRef: first.runRef, sort: "sequence" }),
    expect.any(AbortSignal),
    "1.0.0",
  );
  expect(
    vi.mocked(runtimeRead).mock.calls.some(([name]) => name === "ai.usage.get"),
  ).toBe(false);
  expect(
    screen.getByRole("columnheader", { name: "Started at · View messages" }),
  ).toBeVisible();
  await user.click(within(request).getByRole("button"));
  const dialog = within(await screen.findByRole("dialog"));
  expect(await dialog.findByText(prompt.content)).toBeVisible();
  expect(dialog.getByText("project.get@1.0.0")).toBeVisible();
  expect(dialog.getByText('{"key":"[redacted]"}')).toBeVisible();
  expect(dialog.getByText('{"project":"Project A"}')).toBeVisible();
  expect(dialog.queryByText(call.arguments)).toBeNull();
  await user.click(
    dialog.getByRole("button", { name: "Model requested tool · lookup" }),
  );
  expect(await dialog.findByText(call.arguments)).toBeVisible();
  await user.click(dialog.getByRole("button", { name: "Next request" }));
  expect(await dialog.findByText(answer)).toBeVisible();
  expect(dialog.queryByRole("img")).toBeNull();
  expect(dialog.getByText("Protected content is hidden.")).toBeVisible();
  expect(dialog.getByText(/This record is incomplete/)).toBeVisible();
  expect(dialog.queryByText("project.get@1.0.0")).toBeNull();
  expect(
    dialog.getByText(/unclear whether any capabilities were called/),
  ).toBeVisible();
  expect(dialog.queryByText(call.arguments)).toBeNull();
  expect(dialog.queryByText(first.id)).toBeNull();
  expect(dialog.getByText(second.id)).toBeVisible();
  session.identityBindingId = "two";
  rerender();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByText(answer)).toBeNull();
  expect(
    vi
      .mocked(runtimeRead)
      .mock.calls.filter(([name]) => name === "ai.usage.get")
      .map(([, input]) => input.id),
  ).toEqual([first.id, second.id]);
});

it("keeps the 1.0.1 request provider usable without offering an unsupported name filter", async () => {
  session.permissions.push("assistant:use", "ai.usage.list");
  // The web catalog contains only the latest definition. Reproduce the old
  // request provider's input mapping, also asserted in the Go catalog test.
  const prior = structuredClone(application);
  prior.version = "1.0.1";
  const requests = prior.providers.find(
    (provider) => provider.id === "requests",
  )!;
  requests.input = requests.input.filter(
    (binding) => binding.target !== "unverifiedOnly",
  );
  mount(
    "/ai/usage?view=requestsTab&zone=UTC&from=2026-01-01&to=2026-01-03",
    false,
    prior,
  );
  await screen.findByRole("row", { name: /first-page-model/ });
  expect(
    screen.queryByRole("checkbox", { name: /Only historical names/ }),
  ).toBeNull();
  const request = vi
    .mocked(runtimeRead)
    .mock.calls.find(([name]) => name === "ai.usage.list");
  expect(request?.[1]).not.toHaveProperty("unverifiedOnly");
});

it("filters unverified names before pagination and resets the request cursor without changing totals", async () => {
  session.permissions.push("assistant:use", "ai.usage.list");
  const user = userEvent.setup();
  mount(
    "/ai/usage?view=requestsTab&zone=UTC&from=2026-01-01&to=2026-01-03&requestCursors=next-request",
  );
  await screen.findByRole("row", { name: /second-page-model/ });
  await user.click(
    await screen.findByRole("checkbox", { name: /Only historical names/ }),
  );
  await screen.findByRole("row", { name: /first-page-model/ });
  const calls = vi.mocked(runtimeRead).mock.calls;
  expect(
    calls.filter(([name]) => name === "ai.usage.list").at(-1)?.[1],
  ).toMatchObject({ unverifiedOnly: true });
  expect(
    calls
      .filter(([name]) => name === "ai.usage.summary")
      .every(([, input]) => !("unverifiedOnly" in input)),
  ).toBe(true);
  expect(screen.getByText(/Reports and CSV exports/)).toBeVisible();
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
