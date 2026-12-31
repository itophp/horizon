import { beforeEach, expect, it, vi } from "vitest";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import {
  createMemoryRouter,
  MemoryRouter,
  Route,
  RouterProvider,
  Routes,
  useLocation,
} from "react-router";
import { changeLanguage, i18n } from "@/i18n";
import { ApiError } from "@/api/client/request";
import type { AIRun, CapabilityApproval } from "@/api/generated/models";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { HomePage } from "@/features/identity/home";
import { ApprovalResultMessages } from "./approval-results";
import { AiPage } from "./page";
import { AutomationView } from "./automation-view";
import { frontendExtensions } from "@/app/plugins/builtins";

vi.mock("@/features/application-runtime/page", () => ({
  ApplicationPage: ({ pageId }: { pageId: string }) =>
    pageId === "automation.list" ? <h1>Automation management</h1> : null,
}));

const api = vi.hoisted(() => ({
  status: vi.fn(),
  run: vi.fn(),
  stream: vi.fn(),
  runs: vi.fn(),
  runDetail: vi.fn(),
  runAttachment: vi.fn(),
  invocation: vi.fn(),
  invoke: vi.fn(),
  continueAfterApprovals: vi.fn(),
  conversations: vi.fn(),
  updateConversation: vi.fn(),
  approvals: vi.fn(),
  decide: vi.fn(),
  permissions: [] as string[],
  activeDepartment: 1,
}));

vi.mock("@/api/generated/baseline", async (original) => ({
  ...(await original<typeof import("@/api/generated/baseline")>()),
  aiStatus: api.status,
  aiRun: api.run,
  aiRuns: api.runs,
  aiConversations: api.conversations,
  aiUpdateConversation: api.updateConversation,
  aiRunDetail: api.runDetail,
  aiRunAttachment: api.runAttachment,
  capabilityInvocation: api.invocation,
  capabilityInvoke: api.invoke,
  aiContinueAfterApprovals: api.continueAfterApprovals,
  capabilityApprovals: api.approvals,
  capabilityDecide: api.decide,
}));

vi.mock("@/api/client/ai-stream", () => ({
  streamAIRun: (...args: unknown[]) => api.stream(...args),
}));

vi.mock("@/features/identity/console-menus", () => ({
  useMenuCatalog: () => ({
    routes: [],
    links: [{ to: "/ai", label: "AI workbench" }],
    shortcuts: [],
  }),
}));
vi.mock("@/features/home/api", () => ({
  useHomeLayout: () => ({ isPending: true }),
  useSaveHome: () => ({ isPending: false }),
}));
vi.mock("@/features/assistant/provider", () => ({
  useAssistant: () => ({ ready: false, configured: false }),
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant-a",
    identityBindingId: String(api.activeDepartment),
    permissions: api.permissions,
    account: { id: 4, fullName: "Ada", memberships: [] },
  }),
}));

const run: AIRun = {
  id: 9,
  question: "archive the record",
  answer: "The archive action is ready and waits for your confirmation.",
  status: "awaiting_approval",
  agent: "workspace_agent",
  model: "glm-test",
  instructionVersion: "test",
  origin: "human-ui",
  errorCode: "",
  toolCalls: 1,
  promptTokens: 12,
  completionTokens: 8,
  durationMs: 900,
  traceId: "trace-1234567890",
  correlationId: "trace-1234567890",
  causationId: "run:9",
  triggerDepth: 0,
  triggerPolicy: "",
  eventId: "",
  createdAt: "2026-10-31T02:00:00Z",
  finishedAt: "2026-10-31T02:00:01Z",
  invocations: [
    {
      invocationId: "inv_1",
      capability: "example.record.archive",
      version: "1.0.0",
      origin: "agent",
      status: "awaiting_approval",
      input: { id: 7 },
      inputDigest: "digest",
      result: undefined,
      errorCode: "approval_required",
      approvalId: 5,
      correlationId: "trace-1234567890",
      causationId: "run:9",
      triggerDepth: 0,
      durationMs: 3,
      traceId: "trace-1234567890",
      createdAt: "2026-10-31T02:00:00Z",
      finishedAt: "",
    },
  ],
};

const card: CapabilityApproval = {
  id: 5,
  invocationId: "inv_1",
  capability: "example.record.archive",
  version: "1.0.0",
  risk: "high",
  approval: "confirm",
  status: "pending",
  arguments: { id: 7 },
  requestedAt: "2026-10-31T02:00:00Z",
  expiresAt: "2026-10-31T02:10:00Z",
  decidedAt: "",
  decisionNote: "",
  executionCode: "",
  mine: true,
};

function SessionLocation() {
  return (
    <output data-testid="session-url" hidden>
      {useLocation().search}
    </output>
  );
}

function show(path = "/ai", captureLocation = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[path]}>
          {captureLocation && <SessionLocation />}
          <Routes>
            <Route path="/ai" element={<AiPage />} />
            <Route path="/ai/automation" element={<AutomationView />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { ...view, client };
}

beforeEach(async () => {
  await changeLanguage("en", false);
  api.permissions = ["assistant:use"];
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agents: [
        { ref: "review@2", name: "Review Agent", version: 2, isDefault: true },
      ],
      model: "glm-test",
      registryVersion: "test",
      capabilityCount: 7,
      tasksTotal: 0,
      tasksCompleted: 0,
      tasksFailed: 0,
      completionRate: 0,
      averageDurationMs: 0,
      promptTokens: 0,
      completionTokens: 0,
    },
  });
  api.stream.mockImplementation(async (input, options) => {
    const result = await api.run(input, { signal: options.signal });
    if (result.status !== 201) throw new Error("unavailable");
    options.onEvent({
      sequence: 1,
      kind: "started",
      delta: "",
      capability: "",
      status: "",
      errorCode: "",
      run: result.data,
    });
    options.onEvent({
      sequence: 2,
      kind: "completed",
      delta: "",
      capability: "",
      status: "",
      errorCode: "",
      run: result.data,
    });
    return result.data;
  });
  api.runDetail.mockResolvedValue({
    status: 200,
    data: {
      ...run,
      status: "completed",
      invocations: run.invocations.map((item) => ({
        ...item,
        status: "succeeded",
        errorCode: "",
      })),
    },
  });
  api.runs.mockResolvedValue({ status: 200, data: [] });
  api.continueAfterApprovals.mockResolvedValue({ status: 200, data: {} });
  api.invocation.mockResolvedValue({ status: 200, data: run.invocations[0] });
  api.conversations.mockResolvedValue({ status: 200, data: [] });
  api.approvals.mockResolvedValue({ status: 200, data: [card] });
  api.run.mockResolvedValue({ status: 201, data: run });
  api.updateConversation.mockResolvedValue({
    status: 200,
    data: {
      sessionId: "session-1",
      title: "archive the record",
      updatedAt: "2026-10-31T09:00:00Z",
      messageCount: 2,
      archived: false,
    },
  });
  api.decide.mockResolvedValue({
    status: 200,
    data: {
      invocationId: "inv_1",
      status: "succeeded",
      eventIds: ["evt_1"],
      errorCode: "",
      traceId: "trace-1234567890",
      replayed: false,
    },
  });
});

function showHome(path = "/home") {
  const client = new QueryClient();
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: ["/home", "/ai"].map((path) => ({
          path,
          element: <HomePage />,
          handle: { keepMounted: true, workspaceKey: "workbench" },
        })),
      },
    ],
    { initialEntries: [path] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

it("shares a single live workbench between home and the full route without the browser assistant or a loaded layout", async () => {
  const user = userEvent.setup();
  let finish!: (value: AIRun) => void;
  api.stream.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const router = showHome("/home?refresh=1");
  const composer = await screen.findByRole("textbox", {
    name: "Ask the agent",
  });
  expect(screen.getAllByRole("textbox")).toHaveLength(1);
  expect(screen.getByRole("combobox", { name: "Agent" })).toHaveTextContent(
    "Review Agent",
  );
  expect(screen.getByRole("heading", { name: "AI chat" })).toBeVisible();
  expect(screen.getByRole("button", { name: "New chat" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Add attachment" })).toBeVisible();
  expect(screen.queryByRole("complementary", { name: "Tasks" })).toBeNull();
  expect(
    screen.queryByRole("heading", { name: "Waiting for confirmation" }),
  ).toBeNull();
  expect(api.conversations).not.toHaveBeenCalled();
  expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Background jobs" })).toBeNull();
  await user.type(composer, "Check my tasks");
  fireEvent.keyDown(composer, {
    key: "Enter",
    isComposing: true,
    keyCode: 229,
  });
  expect(api.stream).not.toHaveBeenCalled();
  await user.keyboard("{Enter}");
  const query = new URLSearchParams(router.state.location.search);
  const sessionId = query.get("session");
  expect(sessionId).toBeTruthy();
  expect(query.get("refresh")).toBe("1");
  expect(api.stream).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({
      sessionId,
      agentRef: "review@2",
      page: { route: "/home" },
    }),
    expect.anything(),
  );
  expect(api.conversations).not.toHaveBeenCalled();
  const expand = screen.getByRole("link", { name: "Expand AI workbench" });
  expect(expand).toHaveAttribute("href", `/ai?session=${sessionId}`);
  await user.click(expand);
  expect(
    await screen.findByRole("button", { name: "Background jobs" }),
  ).toBeVisible();
  expect(screen.getByRole("complementary", { name: "Tasks" })).toBeVisible();
  expect(screen.getByRole("button", { name: "New task" })).toBeVisible();
  expect(api.conversations).toHaveBeenCalled();
  expect(screen.getByLabelText("Ask the agent")).toBe(composer);
  expect(api.stream.mock.calls[0][1].signal.aborted).toBe(false);
  await act(async () =>
    finish({ ...run, status: "completed", invocations: [] }),
  );
  expect(await screen.findByText(run.answer)).toBeVisible();
  await user.type(composer, "Follow up");
  await act(async () => {
    await router.navigate("/home");
  });
  expect(screen.getByLabelText("Ask the agent")).toBe(composer);
  expect(composer).toHaveValue("Follow up");
  expect(screen.queryByRole("complementary", { name: "Tasks" })).toBeNull();
  expect(screen.getByText(run.answer)).toBeVisible();
  expect(api.stream).toHaveBeenCalledOnce();
});

it("selects a saved task in the full workbench and stops its follow-up back on home", async () => {
  api.conversations.mockResolvedValue({
    status: 200,
    data: [
      {
        sessionId: "prior",
        title: "Saved conversation",
        messageCount: 2,
        updatedAt: run.createdAt,
        archived: false,
      },
    ],
  });
  let finish!: (value: AIRun) => void;
  api.stream.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const router = showHome();
  const user = userEvent.setup();
  await user.click(
    await screen.findByRole("link", { name: "Expand AI workbench" }),
  );
  await user.click(
    await screen.findByRole("button", { name: /^Saved conversation/ }),
  );
  expect(router.state.location.pathname).toBe("/ai");
  expect(router.state.location.search).toBe("?session=prior");
  await act(async () => {
    await router.navigate("/home");
  });
  expect(
    screen.queryByRole("button", { name: /^Saved conversation/ }),
  ).toBeNull();
  await user.type(
    screen.getByRole("textbox", { name: "Ask the agent" }),
    "Continue{Enter}",
  );
  expect(api.stream.mock.calls[0][0].sessionId).toBe("prior");
  await user.click(screen.getByRole("button", { name: "Stop waiting" }));
  expect(api.stream.mock.calls[0][1].signal.aborted).toBe(true);
  await act(async () => finish(run));
  expect(screen.queryByText(run.answer)).toBeNull();
});

it("starts a new chat in the home panel and keeps the current approval in the conversation", async () => {
  const user = userEvent.setup();
  const router = showHome("/home?session=prior&refresh=1");
  await user.click(await screen.findByRole("button", { name: "New chat" }));
  const query = new URLSearchParams(router.state.location.search);
  expect(router.state.location.pathname).toBe("/home");
  expect(query.get("refresh")).toBe("1");
  expect(query.get("session")).toBeTruthy();
  expect(query.get("session")).not.toBe("prior");
  await user.type(
    screen.getByRole("textbox", { name: "Ask the agent" }),
    "archive the record{Enter}",
  );
  expect(
    await screen.findByRole("button", { name: "Confirm and run" }),
  ).toBeVisible();
  expect(api.stream.mock.calls[0][0].sessionId).toBe(query.get("session"));
  expect(api.decide).not.toHaveBeenCalled();
  expect(api.conversations).not.toHaveBeenCalled();
  expect(
    screen.queryByRole("heading", { name: "Waiting for confirmation" }),
  ).toBeNull();
});

it("retains the selected draft through deep links, the task inbox and a plain home link", async () => {
  const router = showHome();
  const navigate = async (path: string) =>
    act(async () => {
      await router.navigate(path);
    });
  const textbox = () => screen.getByRole("textbox", { name: "Ask the agent" });
  await screen.findByRole("textbox", { name: "Ask the agent" });
  await navigate("/ai?session=one");
  const first = textbox();
  await userEvent.type(first, "Unsaved question");
  await navigate("/ai?session=two");
  expect(textbox()).not.toBe(first);
  expect(textbox()).toHaveValue("");
  api.invoke.mockResolvedValueOnce(receipt({ items: [] }));
  await navigate("/ai?view=tasks");
  expect(screen.queryByRole("textbox", { name: "Ask the agent" })).toBeNull();
  await navigate("/ai?session=one");
  await navigate("/home");
  expect(textbox()).toBe(first);
  expect(textbox()).toHaveValue("Unsaved question");
});

it("keeps the dashboard available without sending workbench requests for a member without the grant", () => {
  api.permissions = [];
  showHome();
  expect(screen.getByText("My widgets")).toBeVisible();
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(api.status).not.toHaveBeenCalled();
  expect(api.conversations).not.toHaveBeenCalled();
  expect(api.runs).not.toHaveBeenCalled();
});

it("does not load tasks or approvals on home when the workbench is disabled", async () => {
  api.status.mockResolvedValue({
    status: 200,
    data: { enabled: false, configured: true },
  });
  showHome();
  await waitFor(() => expect(api.status).toHaveBeenCalledOnce());
  expect(screen.getByText("My widgets")).toBeVisible();
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(api.conversations).not.toHaveBeenCalled();
  expect(api.runs).not.toHaveBeenCalled();
  expect(api.approvals).not.toHaveBeenCalled();
});

it("shows the Agent picker when the tenant has no published Agents", async () => {
  api.status.mockResolvedValue({
    status: 200,
    data: { enabled: true, configured: true, agents: [] },
  });
  const user = userEvent.setup();
  show();
  expect(await screen.findByText("No published Agents yet")).toBeVisible();
  expect(screen.getByRole("combobox", { name: "Agent" })).toBeDisabled();
  await user.type(
    screen.getByRole("textbox", { name: "Ask the agent" }),
    "Check this",
  );
  expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  expect(api.stream).not.toHaveBeenCalled();
});

it("requires a manual choice when even a single Agent has no default", async () => {
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agents: [{ ref: "review@2", name: "Review Agent", version: 2 }],
    },
  });
  const user = userEvent.setup();
  show();
  await screen.findByText("Choose an Agent to send");
  await user.type(screen.getByLabelText("Ask the agent"), "Check this{Enter}");
  expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  expect(api.stream).not.toHaveBeenCalled();
  await user.click(screen.getByRole("combobox", { name: "Agent" }));
  await user.click(
    await screen.findByRole("option", { name: "Review Agent · Version 2" }),
  );
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(api.stream).toHaveBeenCalledWith(
    expect.objectContaining({ agentRef: "review@2" }),
    expect.anything(),
  );
  expect(api.stream.mock.calls[0][0]).not.toHaveProperty("useDefault");
});

it("refreshes a changed default before resending and preserves the draft", async () => {
  const user = userEvent.setup();
  show();
  await screen.findByText("Review Agent · Version 2 (default)");
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agents: [
        { ref: "internal-agent-ref@4", name: "", version: 4, isDefault: true },
      ],
    },
  });
  api.stream.mockRejectedValueOnce(new ApiError("conflict", 409));
  const input = screen.getByLabelText("Ask the agent");
  await user.type(input, "Keep this draft");
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(await screen.findByText(/default Agent changed/i)).toBeVisible();
  expect(
    await screen.findByText("Unnamed Agent · Version 4 (default)"),
  ).toBeVisible();
  expect(screen.queryByText(/internal-agent-ref/)).not.toBeInTheDocument();
  expect(input).toHaveValue("Keep this draft");
  expect(api.stream).toHaveBeenCalledTimes(1);
});

it("uses the explicitly pinned default version until a manual selection", async () => {
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agents: [
        { ref: "review@3", name: "Review Agent", version: 3 },
        { ref: "review@2", name: "Review Agent", version: 2, isDefault: true },
        { ref: "support@3", name: "Support Agent", version: 3 },
      ],
    },
  });
  const user = userEvent.setup();
  show();
  const picker = await screen.findByRole("combobox", { name: "Agent" });
  expect(
    await within(picker).findByText("Review Agent · Version 2 (default)", {
      exact: true,
    }),
  ).toBeVisible();
  const composer = screen.getByRole("textbox", { name: "Ask the agent" });
  await user.type(composer, "Check this");
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(api.stream).toHaveBeenLastCalledWith(
    expect.objectContaining({
      agentRef: "review@2",
      useDefault: true,
      question: "Check this",
    }),
    expect.anything(),
  );
  await waitFor(() => expect(picker).toBeEnabled());
  await user.click(picker);
  const options = await screen.findAllByRole("option");
  expect(options.map((option) => option.textContent)).toEqual([
    "Review Agent · Version 3",
    "Review Agent · Version 2 (default)",
    "Support Agent · Version 3",
  ]);
  await user.click(
    screen.getByRole("option", { name: "Support Agent · Version 3" }),
  );
  await user.type(composer, "Follow up");
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(api.stream).toHaveBeenLastCalledWith(
    expect.objectContaining({ agentRef: "support@3", question: "Follow up" }),
    expect.anything(),
  );
  expect(api.stream.mock.calls.at(-1)?.[0]).not.toHaveProperty("useDefault");
});

it("keeps the first conversation in the URL and restores its image after a reload", async () => {
  const first = show("/ai", true);
  const user = userEvent.setup();
  const composer = await screen.findByRole("textbox", {
    name: "Ask the agent",
  });
  const content =
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l0QAAAAASUVORK5CYII=";
  const name = "chart.PNG";
  fireEvent.paste(composer, {
    clipboardData: {
      files: [
        new File(
          [Uint8Array.from(atob(content), (char) => char.charCodeAt(0))],
          name,
          { type: "image/png" },
        ),
      ],
    },
  });
  await user.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() => expect(api.stream).toHaveBeenCalled());
  const search = screen.getByTestId("session-url").textContent ?? "";
  const session = new URLSearchParams(search).get("session");
  expect(session).toBeTruthy();
  expect(api.stream).toHaveBeenCalledWith(
    expect.objectContaining({ sessionId: session }),
    expect.anything(),
  );
  first.unmount();

  api.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        status: "completed",
        invocations: [],
        question: "Summarize the attached file.",
        hasAttachment: true,
      },
      {
        ...run,
        id: run.id + 1,
        status: "completed",
        invocations: [],
        question: "Older text message",
      },
    ],
  });
  api.runAttachment.mockResolvedValueOnce({
    status: 200,
    data: { name, content },
  });
  show(`/ai${search}`);

  const log = within(screen.getByRole("log", { name: "Conversation" }));
  const image = await log.findByRole("img", { name });
  expect(image).toBeVisible();
  expect(
    log.getByRole("button", { name: `View attachment ${name}` }),
  ).toContainElement(image);
  expect(log.getByText("Older text message")).toBeVisible();
  expect(api.runAttachment).toHaveBeenCalledExactlyOnceWith(
    run.id,
    expect.anything(),
  );
});

it("keeps the workbench closed without the AI grant", async () => {
  api.permissions = [];
  show();
  expect(
    await screen.findByText(/does not hold the AI usage grant/i),
  ).toBeTruthy();
  expect(api.run).not.toHaveBeenCalled();
});

it("explains a disabled agent instead of failing on send", async () => {
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: false,
      configured: true,
      model: "glm-test",
      registryVersion: "test",
      capabilityCount: 7,
      tasksTotal: 0,
      tasksCompleted: 0,
      tasksFailed: 0,
      completionRate: 0,
      averageDurationMs: 0,
      promptTokens: 0,
      completionTokens: 0,
    },
  });
  show();
  expect(await screen.findByText(/agent is currently disabled/i)).toBeTruthy();
  expect(
    screen.getByRole("link", { name: "Open AI Configuration" }),
  ).toHaveAttribute("href", "/ai-settings?tab=general");
  expect(
    (screen.getByLabelText("Ask the agent") as HTMLTextAreaElement).disabled,
  ).toBe(true);
  expect(api.run).not.toHaveBeenCalled();
});

it("runs a question and renders business invocations", async () => {
  show();
  const composer = await screen.findByRole("textbox", {
    name: "Ask the agent",
  });
  await userEvent.type(composer, "archive the record");
  await userEvent.click(screen.getByRole("button", { name: /^Send$/ }));
  await waitFor(() =>
    expect(api.run).toHaveBeenCalledWith(
      expect.objectContaining({
        question: "archive the record",
        page: { route: "/ai" },
      }),
      expect.anything(),
    ),
  );
  expect(await screen.findByText(run.answer)).toBeTruthy();
  expect(screen.getAllByText("Archive example record").length).toBeGreaterThan(
    0,
  );
  expect(screen.getByText("Awaiting approval")).toBeTruthy();
  expect(api.approvals).toHaveBeenCalled();
});

it("requires an explicit confirmation before a high risk capability runs", async () => {
  show();
  const composer = await screen.findByLabelText("Ask the agent");
  await userEvent.type(composer, "archive the record");
  api.approvals.mockClear();
  await userEvent.click(screen.getByRole("button", { name: /^Send$/ }));
  const confirm = await screen.findByRole("button", {
    name: "Confirm and run",
  });
  expect(screen.getByText("This action needs your confirmation")).toBeTruthy();
  expect(api.decide).not.toHaveBeenCalled();
  expect(api.approvals).toHaveBeenCalledOnce();
  api.runs.mockClear();
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await userEvent.click(confirm);
  await waitFor(() =>
    expect(api.decide).toHaveBeenCalledWith(5, { approve: true, note: "" }),
  );
  await waitFor(() =>
    expect(
      screen.queryByText("This action needs your confirmation"),
    ).toBeNull(),
  );
  expect(await screen.findByText("Completed")).toBeVisible();
  expect(screen.queryByText("Awaiting approval")).not.toBeInTheDocument();
  expect(api.runs).toHaveBeenCalledOnce();
});

it("derives the selected approval from the current queue and removes stale actions", async () => {
  const { client } = show();
  const user = userEvent.setup();
  const refresh = () =>
    act(async () => {
      await client.invalidateQueries({
        predicate: ({ queryKey }) => queryKey.at(-1) === "approvals",
      });
    });
  await user.click(await screen.findByRole("button", { name: "Review" }));
  expect(screen.getByRole("button", { name: "Confirm and run" })).toBeVisible();
  api.approvals.mockResolvedValue({
    status: 200,
    data: [{ ...card, arguments: { id: 824 } }],
  });
  await refresh();
  expect(await screen.findByText("824")).toBeVisible();
  api.approvals.mockRejectedValueOnce(new ApiError("forbidden", 403));
  await refresh();
  await waitFor(() => expect(screen.queryByText("824")).toBeNull());
  expect(screen.queryByRole("button", { name: "Confirm and run" })).toBeNull();
  await refresh();
  expect(await screen.findByText("824")).toBeVisible();
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await refresh();
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "Confirm and run" }),
    ).toBeNull(),
  );
  expect(api.decide).not.toHaveBeenCalled();
});

it("submits the mailbox code through the task's secure form", async () => {
  const secureCard = {
    ...card,
    capability: "mail.mailbox.onboard",
    secureFields: ["password"],
    arguments: { emailAddress: "user@example.test" },
  };
  const invocation = {
    ...run.invocations[0],
    capability: secureCard.capability,
  };
  api.run.mockResolvedValue({
    status: 201,
    data: { ...run, invocations: [invocation] },
  });
  api.runDetail.mockResolvedValue({
    status: 200,
    data: {
      ...run,
      status: "completed",
      invocations: [
        {
          ...invocation,
          status: "succeeded",
          result: { data: { status: "unverified" } },
        },
      ],
    },
  });
  api.approvals.mockResolvedValue({ status: 200, data: [secureCard] });
  api.decide.mockResolvedValue({
    status: 200,
    data: { status: "succeeded", data: { status: "unverified" } },
  });
  show();
  const composer = await screen.findByLabelText("Ask the agent");
  await userEvent.type(composer, "Connect my IMAP mailbox");
  await userEvent.click(screen.getByRole("button", { name: /^Send$/ }));

  const credential = await screen.findByLabelText("Mailbox authorization code");
  expect(screen.getByRole("log", { name: "Conversation" })).toContainElement(
    credential,
  );
  expect(credential).toHaveAttribute("type", "password");
  expect(screen.getByText("user@example.test")).toBeVisible();
  await userEvent.type(credential, "secure-test-code");
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await userEvent.click(
    screen.getByRole("button", { name: "Connect mailbox" }),
  );
  expect(api.decide).toHaveBeenCalledWith(5, {
    approve: true,
    note: "",
    secureInput: { password: "secure-test-code" },
  });
  expect(api.run).toHaveBeenCalledTimes(1);
  expect(
    await screen.findByText(/Mailbox saved. Connection verification failed/i),
  ).toBeVisible();
  expect(composer).not.toHaveValue("secure-test-code");
});

it.each([
  { factor: "246810", key: "code" },
  { factor: "a".repeat(32), key: "recoveryCode" },
])(
  "delivers new recovery codes outside the thread after verifying $key",
  async ({ factor, key }) => {
    const capability = "identity.mfa.renewRecoveryCodes";
    const secureCard = {
      ...card,
      capability,
      secureFields: ["password", "?code", "?recoveryCode", "$receive"],
    };
    const invocation = { ...run.invocations[0], capability };
    api.run.mockResolvedValue({
      status: 201,
      data: { ...run, invocations: [invocation] },
    });
    api.runDetail.mockResolvedValue({
      status: 200,
      data: {
        ...run,
        status: "completed",
        invocations: [{ ...invocation, status: "succeeded" }],
      },
    });
    api.approvals.mockResolvedValue({ status: 200, data: [secureCard] });
    api.decide.mockResolvedValue({
      status: 200,
      data: {
        status: "succeeded",
        data: { recoveryCodes: ["issued-once", "second-code"] },
      },
    });
    const { client } = show();
    const user = userEvent.setup();
    await user.type(
      await screen.findByLabelText("Ask the agent"),
      "Renew recovery codes",
    );
    await user.click(screen.getByRole("button", { name: /^Send$/ }));
    const password = await screen.findByLabelText("Password");
    expect(password).toHaveAttribute("type", "password");
    await user.type(password, "account-secret");
    const receive = screen.getByRole("button", { name: "Run and receive" });
    await user.click(receive);
    expect(api.decide).not.toHaveBeenCalled();
    await user.type(
      screen.getByLabelText("Authenticator code or recovery code"),
      factor,
    );
    api.approvals.mockResolvedValue({ status: 200, data: [] });
    await user.click(receive);
    expect(api.decide).toHaveBeenCalledExactlyOnceWith(5, {
      approve: true,
      note: "",
      secureInput: { password: "account-secret", [key]: factor },
    });
    const output = await screen.findByText("issued-once");
    expect(screen.getByRole("dialog")).toContainElement(output);
    expect(screen.getByText("second-code")).toBeVisible();
    const recorded = JSON.stringify([
      client
        .getQueryCache()
        .getAll()
        .map((entry) => entry.state.data),
      client
        .getMutationCache()
        .getAll()
        .map((entry) => entry.state),
      api.run.mock.calls,
      api.continueAfterApprovals.mock.calls,
    ]);
    for (const value of [
      "issued-once",
      "second-code",
      "account-secret",
      factor,
    ])
      expect(recorded).not.toContain(value);
    await user.click(screen.getByRole("button", { name: "I have saved it" }));
    expect(screen.queryByText("issued-once")).toBeNull();
  },
);

it("lets the existing contact verification flow verify a password without an enrolled factor", async () => {
  api.approvals.mockResolvedValue({
    status: 200,
    data: [
      {
        ...card,
        capability: "identity.contact.start",
        secureFields: ["password", "?code", "?recoveryCode"],
      },
    ],
  });
  show();
  const user = userEvent.setup();
  await user.type(
    await screen.findByLabelText("Ask the agent"),
    "Verify my email",
  );
  await user.click(screen.getByRole("button", { name: /^Send$/ }));
  await user.type(await screen.findByLabelText("Password"), "fixture-password");
  expect(
    screen.getByLabelText(/Authenticator code or recovery code/),
  ).not.toBeRequired();
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await user.click(screen.getByRole("button", { name: "Submit and run" }));
  expect(api.decide).toHaveBeenCalledExactlyOnceWith(5, {
    approve: true,
    note: "",
    secureInput: { password: "fixture-password" },
  });
});

it("sends the second account password without inventing optional factors", async () => {
  api.approvals.mockResolvedValue({
    status: 200,
    data: [
      {
        ...card,
        capability: "identity.loginAssociation.link",
        secureFields: [
          "password",
          "?factor",
          "secondaryPassword",
          "?secondaryFactor",
        ],
      },
    ],
  });
  show();
  const user = userEvent.setup();
  await user.type(
    await screen.findByLabelText("Ask the agent"),
    "Link the two accounts",
  );
  await user.click(screen.getByRole("button", { name: /^Send$/ }));
  await user.type(await screen.findByLabelText("Password"), "one-test-only");
  await user.type(
    screen.getByLabelText("Second account password"),
    "two-test-only",
  );
  await user.type(
    screen.getByLabelText(/Second account authenticator/),
    "135790",
  );
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await user.click(screen.getByRole("button", { name: "Submit and run" }));
  expect(api.decide).toHaveBeenCalledExactlyOnceWith(5, {
    approve: true,
    note: "",
    secureInput: {
      password: "one-test-only",
      secondaryPassword: "two-test-only",
      secondaryFactor: "135790",
    },
  });
});

it("prepares an app-specific private value only on submission and delivers its receipt locally", async () => {
  const capability = "example.browser.issue";
  const key = capability + "@1.0.0";
  const prepare = vi.fn(async () => ({
    value: "browser-only",
    render: (result: unknown) => (
      <p>{(result as { receipt: string }).receipt}</p>
    ),
  }));
  frontendExtensions.secureControls.set(key, {
    field: "privateValue",
    prepare,
  });
  try {
    api.approvals.mockResolvedValue({
      status: 200,
      data: [
        {
          ...card,
          capability,
          secureFields: ["privateValue"],
        },
      ],
    });
    api.decide.mockResolvedValue({
      status: 200,
      data: { status: "succeeded", data: { receipt: "locally delivered" } },
    });
    const { client } = show();
    const user = userEvent.setup();
    await user.type(
      await screen.findByLabelText("Ask the agent"),
      "Create an access link",
    );
    await user.click(screen.getByRole("button", { name: /^Send$/ }));
    const receive = await screen.findByRole("button", {
      name: "Run and receive",
    });
    expect(prepare).not.toHaveBeenCalled();
    expect(screen.queryByLabelText(/privateValue/)).toBeNull();
    api.approvals.mockResolvedValue({ status: 200, data: [] });
    await user.click(receive);
    expect(await screen.findByText("locally delivered")).toBeVisible();
    expect(prepare).toHaveBeenCalledOnce();
    expect(api.decide).toHaveBeenCalledExactlyOnceWith(5, {
      approve: true,
      note: "",
      secureInput: { privateValue: "browser-only" },
    });
    const cached = JSON.stringify(
      client
        .getQueryCache()
        .getAll()
        .map((item) => item.state.data),
    );
    expect(cached).not.toContain("browser-only");
    expect(cached).not.toContain("locally delivered");
  } finally {
    frontendExtensions.secureControls.delete(key);
  }
});

it("shows each approval result and then adds one Agent reply to the same turn", async () => {
  const second = {
    ...card,
    id: 6,
    invocationId: "inv_2",
    arguments: { id: 8 },
  };
  const firstInvocation = run.invocations[0];
  const secondInvocation = {
    ...firstInvocation,
    approvalId: 6,
    invocationId: "inv_2",
  };
  const pending = { ...run, invocations: [firstInvocation, secondInvocation] };
  const afterFirst = {
    ...pending,
    invocations: [
      { ...firstInvocation, status: "succeeded" },
      secondInvocation,
    ],
  };
  const next: AIRun = {
    ...run,
    id: 10,
    status: "completed",
    causationId: "approval-continuation:9",
    invocations: [],
    answer: "I archived the first record. The second archive was cancelled.",
  };
  api.approvals.mockResolvedValue({ status: 200, data: [card, second] });
  api.run.mockResolvedValue({ status: 201, data: pending });
  api.runDetail.mockResolvedValue({ status: 200, data: afterFirst });
  api.continueAfterApprovals.mockResolvedValue({
    status: 200,
    data: { run: next },
  });
  show();
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Ask the agent"), run.question);
  await user.click(screen.getByRole("button", { name: /^Send$/ }));
  const confirm = await screen.findByRole("button", {
    name: "Confirm and run",
  });
  api.approvals.mockResolvedValue({ status: 200, data: [second] });
  await user.click(confirm);
  expect(
    await screen.findByText("Archive example record completed."),
  ).toBeVisible();
  expect(api.continueAfterApprovals).not.toHaveBeenCalled();
  await screen.findByText("8");

  api.decide.mockResolvedValue({ status: 200, data: { status: "cancelled" } });
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  await user.click(await screen.findByRole("button", { name: "Reject" }));
  expect(
    await screen.findByText("Archive example record was cancelled."),
  ).toBeVisible();
  const reply = await screen.findByText(next.answer);
  expect(reply).toBeVisible();
  expect(screen.getByRole("log", { name: "Conversation" })).toContainElement(
    reply,
  );
  expect(api.continueAfterApprovals).toHaveBeenCalledExactlyOnceWith(
    9,
    expect.anything(),
  );
  expect(api.run).toHaveBeenCalledTimes(1);
});

it("localizes only the verified action for a restored choice", async () => {
  const answer = "project.member.add@1.0.0 · succeeded";
  const child: AIRun = {
    ...run,
    id: 10,
    answer,
    status: "completed",
    causationId: "approval-continuation:9",
    invocations: [
      {
        ...run.invocations[0],
        capability: "project.member.add",
        causationId: "run:10",
        input: { projectId: 42, accountId: 11 },
        status: "succeeded",
        approvalId: 0,
        errorCode: "",
      },
    ],
  };
  api.runs.mockResolvedValue({
    status: 200,
    data: [
      { ...run, status: "completed", invocations: [] },
      child,
      { ...child, id: 11, causationId: "approval-continuation:10" },
    ],
  });
  show("/ai?session=session-1");
  expect(
    await screen.findByText("Add project member completed."),
  ).toBeVisible();
  expect(screen.getAllByText(answer)).toHaveLength(1);
});

it("ends the follow-up indicator when the server has no remaining step", async () => {
  const cancelled = { ...run.invocations[0], status: "cancelled" };
  api.run.mockResolvedValue({
    status: 201,
    data: { ...run, status: "completed", invocations: [cancelled] },
  });
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  api.invocation.mockResolvedValue({ status: 200, data: cancelled });
  api.continueAfterApprovals.mockResolvedValue({ status: 200, data: {} });
  show();
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText("Ask the agent"), run.question);
  await user.click(screen.getByRole("button", { name: /^Send$/ }));
  await waitFor(() =>
    expect(api.continueAfterApprovals).toHaveBeenCalledTimes(1),
  );
  await waitFor(() =>
    expect(
      screen.queryByText("The agent is following up on these results…"),
    ).toBeNull(),
  );
  expect(screen.getByText(/was cancelled/)).toBeVisible();
});

it("shows the saved validation reason when reopening a failed conversation", async () => {
  api.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        status: "failed",
        answer: "",
        errorCode: "invalid",
        invocations: [
          {
            ...run.invocations[0],
            status: "failed",
            approvalId: 0,
            errorCode: "invalid",
            result: {
              issue: {
                reason: "minLength",
                field: "input.title",
                constraint: "4",
              },
            },
          },
        ],
        issue: { reason: "minLength", field: "input.name", constraint: "2" },
      },
    ],
  });
  show("/ai?session=session-1");
  expect(
    await screen.findByText("input.name must contain at least 2 characters."),
  ).toBeVisible();
  expect(
    await screen.findByText(/input.title must contain at least 4 characters/),
  ).toBeVisible();
});

it("lists tasks and reopens one with its history", async () => {
  api.conversations.mockResolvedValue({
    status: 200,
    data: [
      {
        sessionId: "session-1",
        title: "archive the record",
        updatedAt: "2026-10-31T09:00:00Z",
        messageCount: 2,
        archived: false,
      },
    ],
  });
  api.runs.mockImplementation(async ({ sessionId }) => ({
    status: 200,
    data: sessionId === "session-1" ? [run] : [],
  }));
  show();
  const task = await screen.findByRole("button", {
    name: /^archive the record/,
  });
  await userEvent.click(task);
  expect(await screen.findByText("Awaiting approval")).toBeTruthy();
  await waitFor(() =>
    expect(api.runs).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId: "session-1" }),
      { signal: expect.any(AbortSignal) },
    ),
  );
});

const conversations = [
  {
    sessionId: "session-1",
    title: "archive the record",
    updatedAt: "2026-10-31T09:00:00Z",
    messageCount: 2,
    archived: false,
  },
  {
    sessionId: "session-2",
    title: "summarize the audit log",
    updatedAt: "2026-10-31T10:00:00Z",
    messageCount: 1,
    archived: false,
  },
  {
    sessionId: "session-3",
    title: "old backlog review",
    updatedAt: "2026-10-30T10:00:00Z",
    messageCount: 4,
    archived: true,
  },
  {
    sessionId: "session-4",
    title: "zzz follow up",
    updatedAt: "2026-10-31T08:00:00Z",
    messageCount: 1,
    archived: false,
  },
];

it("polls only the selected conversation and refreshes its invalidated history when reopened", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  try {
    const user = userEvent.setup();
    api.conversations.mockResolvedValue({ status: 200, data: conversations });
    api.runs.mockResolvedValue({
      status: 200,
      data: [
        {
          ...run,
          origin: "automation",
          status: "running",
          answer: "",
          invocations: [],
        },
      ],
    });
    const { client } = show("/ai?session=session-1");
    const composer = await screen.findByRole("textbox", {
      name: "Ask the agent",
    });
    await user.type(composer, "Unsent draft");
    await user.click(
      screen.getByRole("button", { name: /^summarize the audit log/ }),
    );
    const reads = () => api.runs.mock.calls.map(([input]) => input.sessionId);
    api.runs.mockClear();
    await act(async () => {
      await client.invalidateQueries({
        predicate: ({ queryKey }) => queryKey.at(-1) === "session-1",
      });
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(reads()).toEqual(["session-2"]);
    api.runs.mockClear();
    await user.click(
      screen.getByRole("button", { name: /^archive the record/ }),
    );
    expect(composer).toBeVisible();
    expect(composer).toHaveValue("Unsent draft");
    expect(reads()).toEqual(["session-1"]);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(reads()).toEqual(["session-1", "session-1"]);
  } finally {
    vi.useRealTimers();
  }
});

it("pauses receipt reads in a hidden workspace, stops on denial and revalidates on return", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  api.invocation
    .mockClear()
    .mockRejectedValueOnce(new ApiError("forbidden", 403));
  const client = new QueryClient();
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: [
          { path: "/ai", element: <ApprovalResultMessages run={run} /> },
          { path: "/home", element: <div>Home</div> },
        ],
      },
    ],
    { initialEntries: ["/ai"] },
  );
  const view = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const navigate = (path: string) =>
    act(async () => {
      await router.navigate(path);
    });
  const advance = () =>
    act(async () => {
      await vi.advanceTimersByTimeAsync(7500);
    });
  try {
    await navigate("/home");
    expect(
      view.container.querySelector(".workspace-tab[hidden]"),
    ).not.toBeNull();
    await advance();
    expect(api.invocation).not.toHaveBeenCalled();
    await navigate("/ai");
    await advance();
    expect(api.invocation).toHaveBeenCalledOnce();
    expect(await screen.findByRole("alert")).toBeVisible();
    await navigate("/home");
    await navigate("/ai");
    await waitFor(() => expect(api.invocation).toHaveBeenCalledTimes(2));
  } finally {
    view.unmount();
    router.dispose();
    client.clear();
    vi.useRealTimers();
  }
});

it("pauses an inactive conversation's receipt reads without interrupting its running continuation", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const waiting = {
    ...run,
    id: 15,
    answer: "Other pending request",
    invocations: [
      { ...run.invocations[0], invocationId: "inv_2", approvalId: 6 },
    ],
  };
  const settled = {
    ...run,
    status: "completed" as const,
    invocations: [{ ...run.invocations[0], status: "succeeded" as const }],
  };
  const child = {
    ...run,
    id: 10,
    status: "running",
    invocations: [],
    causationId: "approval-continuation:9",
  };
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  api.runs.mockImplementation(async ({ sessionId }) => ({
    status: 200,
    data: sessionId === "session-1" ? [settled, waiting] : [],
  }));
  api.invocation.mockClear();
  api.continueAfterApprovals
    .mockClear()
    .mockResolvedValueOnce({ status: 200, data: { run: child } })
    .mockResolvedValue({
      status: 200,
      data: { run: { ...child, status: "completed", answer: "Work finished" } },
    });
  try {
    const user = userEvent.setup();
    show("/ai?session=session-1");
    await waitFor(() =>
      expect(api.continueAfterApprovals).toHaveBeenCalledOnce(),
    );
    await user.click(
      screen.getByRole("button", { name: /^summarize the audit log/ }),
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(7500);
    });
    expect(api.invocation).not.toHaveBeenCalled();
    expect(api.continueAfterApprovals).toHaveBeenCalledTimes(2);
    await user.click(
      screen.getByRole("button", { name: /^archive the record/ }),
    );
    expect(await screen.findByText("Work finished")).toBeVisible();
    expect(api.continueAfterApprovals).toHaveBeenCalledTimes(2);
  } finally {
    vi.useRealTimers();
  }
});

it("renames a task through the owner's own title", async () => {
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  show();
  await userEvent.click(
    await screen.findByRole("button", {
      name: "Rename archive the record",
    }),
  );
  const field = screen.getByLabelText("Task title");
  await userEvent.clear(field);
  await userEvent.type(field, "Line 3 changeover");
  await userEvent.click(screen.getByRole("button", { name: "Save title" }));
  await waitFor(() =>
    expect(api.updateConversation).toHaveBeenCalledWith("session-1", {
      title: "Line 3 changeover",
    }),
  );
  expect(screen.queryByLabelText("Task title")).toBeNull();
});

it("keeps a rename open and reports a refused write", async () => {
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  api.updateConversation.mockResolvedValue({ status: 404, data: {} });
  show();
  await userEvent.click(
    await screen.findByRole("button", {
      name: "Rename archive the record",
    }),
  );
  const field = screen.getByLabelText("Task title");
  await userEvent.type(field, " changed");
  await userEvent.click(screen.getByRole("button", { name: "Save title" }));
  await waitFor(() => expect(api.updateConversation).toHaveBeenCalled());
  expect(await screen.findByLabelText("Task title")).toBeTruthy();
});

it("archives an active task and restores it from the archive view", async () => {
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  show();
  await userEvent.click(
    await screen.findByRole("button", { name: "Archive archive the record" }),
  );
  await waitFor(() =>
    expect(api.updateConversation).toHaveBeenCalledWith("session-1", {
      archived: true,
    }),
  );

  await userEvent.click(screen.getByRole("button", { name: /^Archived/ }));
  expect(
    await screen.findByRole("button", { name: /^old backlog review/ }),
  ).toBeTruthy();
  expect(
    screen.queryByRole("button", { name: /^archive the record/ }),
  ).toBeNull();

  await userEvent.click(
    screen.getByRole("button", { name: "Restore old backlog review" }),
  );
  await waitFor(() =>
    expect(api.updateConversation).toHaveBeenCalledWith("session-3", {
      archived: false,
    }),
  );
});

it("confirms deletion only in the archive and closes the deleted conversation", async () => {
  const user = userEvent.setup();
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  api.invoke.mockImplementation(async () => {
    api.conversations.mockResolvedValue({
      status: 200,
      data: conversations.filter((task) => task.sessionId !== "session-3"),
    });
    return { status: 200, data: { status: "succeeded" } };
  });
  show("/ai?session=session-3", true);
  await screen.findByRole("button", { name: "Archive archive the record" });
  expect(screen.queryByRole("button", { name: /^Delete / })).toBeNull();
  await user.click(screen.getByRole("button", { name: /^Archived/ }));
  const remove = screen.getByRole("button", {
    name: "Delete old backlog review",
  });
  await user.click(remove);
  let dialog = screen.getByRole("alertdialog", {
    name: "Delete archived conversation?",
  });
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(api.invoke).not.toHaveBeenCalled();
  await user.click(remove);
  dialog = screen.getByRole("alertdialog", {
    name: "Delete archived conversation?",
  });
  await user.click(within(dialog).getByRole("button", { name: "Delete" }));
  await screen.findByText("No archived tasks.");
  expect(api.invoke).toHaveBeenCalledWith(
    "ai.conversation.delete",
    { input: { sessionId: "session-3" }, idempotencyKey: expect.any(String) },
    expect.anything(),
  );
  await waitFor(() =>
    expect(screen.getByTestId("session-url").textContent).not.toContain(
      "session-3",
    ),
  );
});

it("keeps the archived task and explains when a running conversation cannot be deleted", async () => {
  const user = userEvent.setup();
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  api.invoke.mockResolvedValue({
    status: 200,
    data: { status: "failed", errorCode: "conflict" },
  });
  show();
  await user.click(await screen.findByRole("button", { name: /^Archived/ }));
  await user.click(
    await screen.findByRole("button", { name: "Delete old backlog review" }),
  );
  const dialog = screen.getByRole("alertdialog");
  await user.click(within(dialog).getByRole("button", { name: "Delete" }));
  expect((await within(dialog).findByRole("alert")).textContent).toContain(
    "still running",
  );
  await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
  expect(
    screen.getByRole("button", { name: "Delete old backlog review" }),
  ).toBeTruthy();
});

it("sorts tasks by last activity, oldest first or title", async () => {
  api.conversations.mockResolvedValue({ status: 200, data: conversations });
  show();
  const titles = () =>
    screen
      .getAllByRole("button", { name: /turns/ })
      .map((item) => item.querySelector("strong")?.textContent);

  await waitFor(() =>
    expect(titles()).toEqual([
      "summarize the audit log",
      "archive the record",
      "zzz follow up",
    ]),
  );
  await userEvent.click(screen.getByRole("combobox", { name: "Sort tasks" }));
  await userEvent.click(
    await screen.findByRole("option", { name: "Oldest first" }),
  );
  await waitFor(() =>
    expect(titles()).toEqual([
      "zzz follow up",
      "archive the record",
      "summarize the audit log",
    ]),
  );
  await userEvent.click(screen.getByRole("combobox", { name: "Sort tasks" }));
  await userEvent.click(
    await screen.findByRole("option", { name: "Title A–Z" }),
  );
  await waitFor(() =>
    expect(titles()).toEqual([
      "archive the record",
      "summarize the audit log",
      "zzz follow up",
    ]),
  );
});

it("shows a PDF above the workbench textbox and sends its contents on an attachment-only turn", async () => {
  api.stream.mockRejectedValueOnce(new ApiError("ai_attachment_invalid", 400));
  show();
  const user = userEvent.setup();
  const composer = await screen.findByLabelText("Ask the agent");
  const picker = screen.getByLabelText("Source file");
  const pick = vi.spyOn(picker, "click");
  await user.click(screen.getByRole("button", { name: "Add attachment" }));
  expect(pick).toHaveBeenCalledTimes(1);
  await user.upload(
    picker,
    new File(["%PDF-1.4"], "report.pdf", { type: "application/pdf" }),
  );
  const card = screen.getByText("report.pdf");
  expect(
    card.compareDocumentPosition(composer) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(
    await screen.findByText(
      "The file is unsupported, empty, too large, or could not be read.",
    ),
  ).toBeVisible();
  expect(screen.getByText("report.pdf")).toBeVisible();
  const log = within(screen.getByRole("log", { name: "Conversation" }));
  expect(log.queryByText("report.pdf")).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Remove file" })).toBeEnabled();
  await user.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() =>
    expect(api.stream).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        question: "Summarize the attached file.",
        attachment: { name: "report.pdf", content: "JVBERi0xLjQ=" },
      }),
      expect.anything(),
    ),
  );
  expect(log.getByText("report.pdf")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Remove file" })).toBeNull();
});

it("pastes a file into the workbench without changing the prompt or sending it", async () => {
  show();
  const user = userEvent.setup();
  const composer = await screen.findByRole("textbox", {
    name: "Ask the agent",
  });
  await user.click(composer);
  await user.paste("Read this report");

  fireEvent.paste(composer, {
    clipboardData: {
      files: [
        new File(["%PDF-1.4"], "report.pdf", { type: "application/pdf" }),
      ],
    },
  });
  expect(composer).toHaveValue("Read this report");
  expect(screen.getByText("report.pdf")).toBeVisible();
  expect(api.stream).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() =>
    expect(api.stream).toHaveBeenCalledWith(
      expect.objectContaining({
        question: "Read this report",
        attachment: { name: "report.pdf", content: "JVBERi0xLjQ=" },
      }),
      expect.anything(),
    ),
  );
});

it.each([
  [
    "meeting-notes.docx",
    "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  ],
  [
    "quarterly-results.xlsx",
    "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
  ],
])(
  "sends %s and displays its filename in the conversation",
  async (name, type) => {
    show();
    const user = userEvent.setup();
    const composer = await screen.findByRole("textbox", {
      name: "Ask the agent",
    });
    fireEvent.paste(composer, {
      clipboardData: { files: [new File(["test document"], name, { type })] },
    });

    await user.click(screen.getByRole("button", { name: "Send" }));

    const log = within(screen.getByRole("log", { name: "Conversation" }));
    expect(log.getByText(name)).toBeVisible();
    expect(log.getByText(name)).toHaveAttribute("title", name);
    expect(log.queryByRole("img", { name })).not.toBeInTheDocument();
    await waitFor(() =>
      expect(api.stream).toHaveBeenCalledWith(
        expect.objectContaining({
          attachment: { name, content: "dGVzdCBkb2N1bWVudA==" },
        }),
        expect.anything(),
      ),
    );
  },
);

it("moves a pasted screenshot into the message before the agent replies", async () => {
  let resolveRun!: (value: AIRun) => void;
  api.stream.mockImplementationOnce(
    () =>
      new Promise<AIRun>((resolve) => {
        resolveRun = resolve;
      }),
  );
  show();
  const user = userEvent.setup();
  const composer = await screen.findByRole("textbox", {
    name: "Ask the agent",
  });
  const send = screen.getByRole("button", { name: "Send" });

  fireEvent.paste(composer, {
    clipboardData: { files: [new File(["data"], "notes.txt")] },
  });
  expect(
    screen.getByText(
      "The file is unsupported, empty, too large, or could not be read.",
    ),
  ).toBeVisible();
  expect(send).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "Remove file" }));
  expect(screen.queryByText("notes.txt")).toBeNull();

  const screenshot = new File(
    [new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])],
    "",
    { type: "image/png" },
  );
  fireEvent.paste(composer, {
    clipboardData: {
      files: [],
      items: [{ kind: "file", getAsFile: () => screenshot }],
    },
  });
  expect(screen.getByText("image.png")).toBeVisible();
  await user.click(send);
  const log = within(screen.getByRole("log", { name: "Conversation" }));
  expect(log.getByRole("img", { name: "image.png" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "Remove file" })).toBeNull();
  expect(screen.getByRole("button", { name: "Stop waiting" })).toBeVisible();
  await waitFor(() =>
    expect(api.stream).toHaveBeenCalledWith(
      expect.objectContaining({
        question: "Summarize the attached file.",
        attachment: { name: "image.png", content: "iVBORw0KGgo=" },
      }),
      expect.anything(),
    ),
  );
  await act(async () => resolveRun(run));
  expect(log.getByRole("img", { name: "image.png" })).toBeVisible();
  expect(log.getByText(run.answer)).toBeVisible();
});

it.each([
  [
    "project.get",
    { id: 7, name: "Migration project", status: "active" },
    "/projects/7",
  ],
  [
    "project.task.get",
    { id: 7, title: "Prepare migration", projectId: 4, status: "todo" },
    "/projects/4/tasks/7",
  ],
] as const)(
  "shows an authorized card after an agent lookup with %s",
  async (capability, record, route) => {
    const invocation = {
      ...run.invocations[0],
      capability,
      status: "succeeded" as const,
      approvalId: 0,
      errorCode: "",
      result: {},
    };
    api.run.mockResolvedValueOnce({
      status: 201,
      data: {
        ...run,
        status: "completed",
        answer: "I found the record.",
        invocations: [invocation],
      },
    });
    api.invoke.mockResolvedValueOnce({
      status: 200,
      data: { status: "succeeded", data: record },
    });
    show();
    await userEvent.type(
      await screen.findByRole("textbox", { name: "Ask the agent" }),
      "Find this record",
    );
    await userEvent.click(screen.getByRole("button", { name: "Send" }));

    const log = within(screen.getByRole("log", { name: "Conversation" }));
    expect(
      await log.findByRole("link", { name: "View record" }),
    ).toHaveAttribute("href", route);
    expect(log.getByText("I found the record.")).toBeVisible();
    expect(
      log.getByText("name" in record ? record.name : record.title),
    ).toBeVisible();
    expect(api.invoke).toHaveBeenCalledWith(
      capability,
      expect.objectContaining({ input: { id: 7 } }),
      expect.anything(),
    );
  },
);

it("shows no card if the recorded lookup is no longer authorized", async () => {
  api.run.mockResolvedValueOnce({
    status: 201,
    data: {
      ...run,
      status: "completed",
      answer: "Lookup finished.",
      invocations: [
        {
          ...run.invocations[0],
          capability: "project.get",
          status: "succeeded",
          approvalId: 0,
          result: { data: { id: 7, name: "Revoked project" } },
        },
      ],
    },
  });
  api.invoke.mockRejectedValueOnce(new ApiError("forbidden", 403));
  show();
  await userEvent.type(
    await screen.findByRole("textbox", { name: "Ask the agent" }),
    "Find this record",
  );
  await userEvent.click(screen.getByRole("button", { name: "Send" }));

  expect(await screen.findByText("Lookup finished.")).toBeVisible();
  await waitFor(() => expect(api.invoke).toHaveBeenCalled());
  expect(screen.queryByText("Revoked project")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("link", { name: "View record" }),
  ).not.toBeInTheDocument();
});

it("allows a task reader to open automation management without model access", async () => {
  api.permissions = ["automation.task.list"];
  show("/ai/automation");
  expect(
    await screen.findByRole("heading", { name: "Automation management" }),
  ).toBeVisible();
  expect(screen.queryByRole("textbox", { name: "Ask the agent" })).toBeNull();
});

it("opens automation management on its own route from the workbench header", async () => {
  api.permissions = ["assistant:use", "automation.task.list"];
  show();
  const entry = screen.getByRole("button", { name: "Automations" });
  expect(entry).toHaveAttribute("href", "/ai/automation");
  await userEvent.click(entry);
  expect(
    await screen.findByRole("heading", { name: "Automation management" }),
  ).toBeVisible();
  expect(screen.queryByRole("textbox", { name: "Ask the agent" })).toBeNull();
});

it("opens an automation conversation from its link and sends a follow-up to the same session", async () => {
  const sessionId = "automation:11";
  api.conversations.mockResolvedValue({
    status: 200,
    data: [
      {
        sessionId,
        title: "Daily brief",
        updatedAt: "2026-11-17T01:00:00Z",
        automationAt: "2026-11-17T01:00:00Z",
        messageCount: 1,
        archived: false,
      },
    ],
  });
  api.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        sessionId,
        origin: "automation",
        question: "Report on orders",
        answer: "Orders increased.",
        invocations: [],
      },
    ],
  });
  show("/ai?session=automation%3A11");
  expect(await screen.findByText("Orders increased.")).toBeVisible();
  expect(screen.getByText("Daily brief")).toBeVisible();
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("Ask the agent"), "What changed?");
  await user.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() =>
    expect(api.stream).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId, question: "What changed?" }),
      expect.anything(),
    ),
  );
});

it("does not submit Enter while composing text or adding a new line", async () => {
  show();
  const composer = await screen.findByLabelText("Ask the agent");
  await userEvent.type(composer, "整理通知");
  fireEvent.keyDown(composer, {
    key: "Enter",
    isComposing: true,
    keyCode: 229,
  });
  expect(api.run).not.toHaveBeenCalled();
  fireEvent.keyDown(composer, { key: "Enter", shiftKey: true });
  expect(api.run).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() => expect(api.run).toHaveBeenCalledTimes(1));
});

it("stops waiting and ignores a late answer without deciding a business action", async () => {
  let resolveRun!: (value: { status: 201; data: AIRun }) => void;
  api.run.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        resolveRun = resolve;
      }),
  );
  show();
  await userEvent.type(
    await screen.findByLabelText("Ask the agent"),
    "archive the record",
  );
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  await userEvent.click(
    await screen.findByRole("button", { name: "Stop waiting" }),
  );
  expect(api.run.mock.calls.at(-1)?.[1].signal.aborted).toBe(true);
  expect(screen.getByText(/server task may still finish/)).toBeVisible();
  await act(async () => {
    resolveRun({ status: 201, data: run });
  });
  expect(screen.queryByText(run.answer)).not.toBeInTheDocument();
  expect(api.decide).not.toHaveBeenCalled();
});

it("aborts the response wait when leaving the workbench", async () => {
  let resolveRun!: (value: { status: 201; data: AIRun }) => void;
  api.run.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        resolveRun = resolve;
      }),
  );
  const view = show();
  await userEvent.type(
    await screen.findByLabelText("Ask the agent"),
    "archive the record",
  );
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  const signal = api.run.mock.calls.at(-1)?.[1].signal;
  view.unmount();
  expect(signal.aborted).toBe(true);
  await act(async () => {
    resolveRun({ status: 201, data: run });
  });
  expect(api.decide).not.toHaveBeenCalled();
});

it("keeps failed input available and exposes trace expansion through the keyboard", async () => {
  api.run.mockRejectedValueOnce(new Error("unavailable"));
  show();
  const composer = await screen.findByLabelText("Ask the agent");
  await userEvent.type(composer, "archive the record");
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  await waitFor(() => expect(composer).toHaveValue("archive the record"));
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  const trace = await screen.findByRole("button", { name: "Execution steps" });
  expect(trace).toHaveAttribute("aria-expanded", "true");
  trace.focus();
  await userEvent.keyboard("{Enter}");
  expect(trace).toHaveAttribute("aria-expanded", "false");
  await userEvent.keyboard("{Enter}");
  expect(trace).toHaveAttribute("aria-expanded", "true");
});

it("renders invocation summaries without exposing raw tool input", async () => {
  api.run.mockResolvedValueOnce({
    status: 201,
    data: {
      ...run,
      invocations: [
        { ...run.invocations[0], input: { credential: "must-never-appear" } },
      ],
    },
  });
  show();
  await userEvent.type(
    await screen.findByLabelText("Ask the agent"),
    "archive the record",
  );
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  expect(await screen.findByText(run.answer)).toBeVisible();
  expect(screen.queryByText(/must-never-appear/)).not.toBeInTheDocument();
  expect(screen.queryByText("credential")).not.toBeInTheDocument();
});

it("lists a running conversation immediately and keeps its stream alive across chat switches", async () => {
  let finish!: (value: AIRun) => void;
  let signal!: AbortSignal;
  api.stream.mockImplementationOnce((_input, options) => {
    signal = options.signal;
    const event = {
      sequence: 1,
      kind: "started",
      delta: "",
      capability: "",
      status: "",
      errorCode: "",
      run: { ...run, status: "running", answer: "", invocations: [] },
    };
    options.onEvent(event);
    options.onEvent({
      ...event,
      sequence: 2,
      kind: "planning",
      run: undefined,
    });
    options.onEvent({
      ...event,
      sequence: 3,
      kind: "tool_start",
      capability: "example.record.archive",
      status: "running",
      run: undefined,
    });
    return new Promise((resolve) => {
      finish = resolve;
    });
  });
  show();
  await userEvent.type(
    await screen.findByRole("textbox", { name: "Ask the agent" }),
    "background request",
  );
  await userEvent.click(screen.getByRole("button", { name: "Send" }));
  expect(
    await screen.findByRole("button", { name: /^background request/ }),
  ).toHaveTextContent("Running");
  expect(screen.getByText(/Agent →/)).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "New task" }));
  expect(signal.aborted).toBe(false);
  await act(async () => {
    finish({ ...run, status: "completed", invocations: [] });
  });
  await userEvent.click(
    screen.getByRole("button", { name: /^background request/ }),
  );
  expect(await screen.findByText(run.answer)).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Stop waiting" }),
  ).not.toBeInTheDocument();
});

it.each(["tasks", "jobs"])(
  "keeps the %s pager mounted and clears old actions before the next page arrives",
  async (view) => {
    const user = userEvent.setup();
    const name = view === "tasks" ? "ai.task.list" : "ai.job.list";
    let finish!: () => void;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    const record = {
      jobId: 42,
      runId: 42,
      agentName: "Daily checks",
      agentRef: "daily@2",
      items: [],
      canCancel: true,
      createdAt: run.createdAt,
      status: view === "tasks" ? "waiting" : "queued",
    };
    api.invoke.mockImplementation(
      async (
        capability: string,
        { input }: { input: { beforeId?: number } },
      ) => {
        if (capability === "ai.task.get") return receipt(record);
        if (capability !== name) throw new Error(capability);
        if (input.beforeId) {
          await pending;
          return receipt({ items: [] });
        }
        return receipt({ items: [record], nextBeforeId: 42 });
      },
    );
    const { unmount, client } = show("/ai?view=" + view);
    const old = await screen.findByRole("button", {
      name: view === "tasks" ? "Stop remaining steps" : /Daily checks/,
    });
    const next = await screen.findByRole("button", { name: "Next page" });
    await user.click(next);
    expect(next).toBeDisabled();
    expect(screen.getByText("Loading…")).toHaveAttribute("role", "status");
    expect(old).not.toBeInTheDocument();
    const previous = screen.getByRole("button", { name: "Previous page" });
    expect(previous).toBeDisabled();
    expect(
      api.invoke.mock.calls
        .filter(([capability]) => capability === name)
        .map(([, req]) => req.input.beforeId),
    ).toEqual([undefined, 42]);
    finish();
    await waitFor(() => expect(previous).toBeEnabled());
    expect(screen.getByRole("button", { name: "Next page" })).toBe(next);
    expect(next).toBeDisabled();
    unmount();
    client.clear();
  },
);

it("confirms a current candidate by stable reference and refreshes the source", async () => {
  const user = userEvent.setup();
  const ref = "9028ca77-0d24-44c2-aa12-f4f185b4edb7";
  const card = {
    rootRunId: 42,
    runId: 42,
    revision: 2,
    status: "waiting",
    runStatus: "completed",
    canCancel: true,
    createdAt: "2026-01-01T12:00:00Z",
    sessionId: "a & b",
    items: [
      {
        kind: "clarification",
        ref,
        revision: 1,
        status: "waiting",
        canAct: true,
        choices: [
          { id: 10, label: "Lin", hint: "one@example.test" },
          { id: 11, label: "Lin", hint: "two@example.test" },
        ],
      },
    ],
  };
  let selected = false;
  api.invoke.mockImplementation(async (name: string) => {
    const result =
      name === "ai.task.list"
        ? { items: [card] }
        : name === "ai.task.get"
          ? selected
            ? {
                ...card,
                items: [
                  { ...card.items[0], status: "resolved", canAct: false },
                ],
              }
            : card
          : { status: "resolved" };
    if (name === "ai.task.choose") selected = true;
    return { status: 200, data: { status: "succeeded", data: result } };
  });
  show("/ai?view=tasks");
  await user.click(
    await screen.findByRole("button", { name: /two@example.test/ }),
  );
  expect(selected).toBe(false);
  expect(
    screen.getByRole("button", { name: "Open conversation" }),
  ).toHaveAttribute("href", "/ai?session=a%20%26%20b");
  await user.click(screen.getByRole("button", { name: "Confirm" }));
  expect(await screen.findByText("Resolved")).toBeInTheDocument();
  expect(screen.queryByText("one@example.test")).toBeNull();
  const selectedCalls = api.invoke.mock.calls.filter(
    ([name]) => name === "ai.task.choose",
  );
  expect(selectedCalls).toHaveLength(1);
  expect(selectedCalls[0][1].input).toEqual({
    runId: 42,
    ref,
    revision: 1,
    choiceId: 11,
  });
  expect(JSON.stringify(selectedCalls)).not.toContain("@example.test");
});

it("uses only the opaque reference in a handoff link and requires explicit cancellation", async () => {
  const user = userEvent.setup();
  const ref = "a8aff11c-72db-48a6-b302-65077222a431";
  let stopped = false;
  api.invoke.mockImplementation(async (name: string) => {
    if (name === "ai.task.cancel") stopped = true;
    const task = {
      rootRunId: 17,
      runId: 17,
      revision: 3,
      status: stopped ? "cancelled" : "waiting",
      runStatus: "completed",
      canCancel: !stopped,
      createdAt: "2026-01-01T12:00:00Z",
      items: [
        {
          kind: "device_sign_out",
          ref,
          revision: 1,
          status: stopped ? "cancelled" : "waiting",
          canAct: !stopped,
          resourceRef: "private-session-identifier",
        },
      ],
    };
    return {
      status: 200,
      data: {
        status: "succeeded",
        data: name === "ai.task.list" ? { items: [task] } : task,
      },
    };
  });
  show("/ai?view=tasks");
  expect(
    await screen.findByRole("button", { name: "Complete in workbench" }),
  ).toHaveAttribute("href", "/ai?handoff=" + ref);
  expect(document.body.textContent).not.toContain("private-session-identifier");
  await user.click(
    screen.getByRole("button", { name: "Stop remaining steps" }),
  );
  expect(stopped).toBe(false);
  await user.click(screen.getByRole("button", { name: "Confirm" }));
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "Stop remaining steps" }),
    ).toBeNull(),
  );
  expect(
    api.invoke.mock.calls
      .filter(([name]) => name === "ai.task.cancel")
      .map((call) => call[1].input),
  ).toEqual([{ runId: 17, revision: 3 }]);
  expect(api.continueAfterApprovals).not.toHaveBeenCalled();
});

function teamStatus() {
  api.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      capabilityCount: 4,
      model: "test",
      agents: [
        {
          ref: "lead@3",
          isDefault: true,
          name: "Reviewers",
          collaboration: "workflow",
          version: 3,
        },
      ],
    },
  });
}

it("refreshes the mounted Agent picker after a team is published", async () => {
  const { client } = show();
  const picker = await screen.findByRole("combobox", { name: "Agent" });
  expect(
    await within(picker).findByText("Review Agent · Version 2 (default)"),
  ).toBeVisible();
  const user = userEvent.setup();
  const draft = screen.getByLabelText("Ask the agent");
  await user.type(draft, "Review these records");

  teamStatus();
  // ProtocolPage invalidates dependent queries on a successful settings action.
  await act(async () => {
    await client.invalidateQueries({
      predicate: ({ meta }) =>
        Array.isArray(meta?.refreshAfter) &&
        meta.refreshAfter.includes("ai.config.agent.publish"),
    });
  });

  expect(
    await within(picker).findByText("Reviewers · Team · Version 3 (default)"),
  ).toBeVisible();
  expect(draft).toHaveValue("Review these records");
  expect(
    screen.getByRole("button", { name: "Run in background · Read only" }),
  ).toBeEnabled();
  expect(api.stream).not.toHaveBeenCalled();
});

function receipt(data: unknown) {
  return { status: 200, data: { status: "succeeded", data } };
}

it("opens separate owner-only capability records for the lead and its specialist", async () => {
  teamStatus();
  api.permissions = ["assistant:use", "ai.usage.list", "ai.usage.get"];
  api.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        collaboration: "workflow",
        agent: "lead",
        status: "completed",
        invocations: [],
      },
    ],
  });
  api.invoke.mockImplementation(async (name) => {
    if (name === "ai.usage.list") return receipt({ items: [] });
    if (name !== "ai.team.get") throw Error(name);
    return receipt({
      runId: run.id,
      status: "completed",
      promptTokens: 1,
      completionTokens: 1,
      durationMs: 300,
      items: [
        {
          id: 42,
          agentRef: "facts@2",
          name: "Research",
          summary: "Verified facts",
          status: "completed",
          createdAt: run.createdAt,
          durationMs: 100,
          promptTokens: 1,
          completionTokens: 1,
          toolCalls: 1,
          dependsOn: [],
          canCancel: false,
        },
      ],
    });
  });
  const user = userEvent.setup();
  show("/ai?session=review");
  const branch = (await screen.findByText("Verified facts")).closest("li")!;
  const calls = () =>
    api.invoke.mock.calls.filter(([name]) => name === "ai.usage.list");
  expect(calls()).toHaveLength(0);
  const buttons = screen.getAllByRole("button", { name: "Capability calls" });
  expect(buttons).toHaveLength(2);
  for (const [button, runRef, scene] of [
    [buttons.find((item) => branch.contains(item))!, "branch:42", "specialist"],
    [buttons.find((item) => !branch.contains(item))!, "ai:9", "workbench"],
  ] as const) {
    await user.click(button);
    expect(
      await screen.findByText(/No matching request is available/),
    ).toBeVisible();
    expect(calls().at(-1)?.[1].input).toMatchObject({
      scope: "own",
      origin: "workbench",
      runRef,
      scene,
      from: run.createdAt,
    });
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  }
});

it("shows the current team and only allows stopping a cancellable branch", async () => {
  teamStatus();
  const user = userEvent.setup();
  const teamRun = {
    ...run,
    collaboration: "workflow",
    agent: "lead",
    instructionVersion: "3",
    status: "running",
    invocations: [],
    answer: "",
  };
  api.runs.mockResolvedValue({ status: 200, data: [teamRun] });
  let stopped = false;
  api.invoke.mockImplementation(async (name) => {
    if (name === "ai.team.cancel") {
      stopped = true;
      return receipt({ runId: 9, id: 3, status: "cancelled" });
    }
    if (name !== "ai.team.get") throw Error(name);
    const base = {
      model: "model-X",
      promptTokens: 23,
      completionTokens: 1234,
      durationMs: 75,
      toolCalls: 2,
      createdAt: run.createdAt,
    };
    return receipt({
      runId: 9,
      status: "running",
      promptTokens: 65,
      completionTokens: 43,
      durationMs: 300,
      items: [
        {
          ...base,
          id: 2,
          name: "Research",
          agentRef: "facts@2",
          summary: "Verified three records",
          limitations: ["No April records"],
          evidenceCount: 1,
          status: "completed",
          canCancel: false,
          dependsOn: [],
        },
        {
          ...base,
          id: 3,
          name: "Analysis",
          agentRef: "review@4",
          canCancel: !stopped,
          dependsOn: ["facts@2"],
          status: stopped ? "cancelled" : "running",
        },
        {
          ...base,
          id: 4,
          name: "Writing",
          agentRef: "write@1",
          canCancel: false,
          dependsOn: [],
          status: "running",
        },
      ],
    });
  });
  show("/ai?session=review");
  expect(await screen.findByText("Verified three records")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Capability calls" })).toBeNull();
  expect(screen.getByText("Depends on Research")).toBeVisible();
  expect(screen.getByText("No April records")).toBeVisible();
  expect(screen.getByText("1 cited receipt")).toBeVisible();
  expect(
    screen.getByText("Reported usage across the tasks shown · 3,879 tokens"),
  ).toBeVisible();
  expect(
    screen.getByText("65 input / 43 output tokens · 300 ms"),
  ).toBeVisible();
  expect(screen.getAllByText(/1,234 completion tokens/)).toHaveLength(3);
  expect(screen.queryByRole("button", { name: "Stop Writing" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "Stop Analysis" }));
  await screen.findByText("Cancelled");
  expect(api.invoke).toHaveBeenCalledWith(
    "ai.team.cancel",
    expect.objectContaining({
      input: { runId: 9, id: 3 },
      version: "1.0.0",
      idempotencyKey: expect.any(String),
    }),
  );
  expect(screen.queryByRole("button", { name: "Stop Analysis" })).toBeNull();
});

it("queues the selected version in the same conversation and retains the request key after an uncertain response", async () => {
  teamStatus();
  const user = userEvent.setup();
  api.invoke
    .mockRejectedValueOnce(new ApiError("unavailable", 503))
    .mockResolvedValueOnce(
      receipt({ jobId: 42, revision: 1, status: "queued" }),
    );
  show("/ai?session=team-thread");
  const background = await screen.findByRole("button", {
    name: "Run in background · Read only",
  });
  const draft = screen.getByLabelText("Ask the agent");
  expect(background).toBeDisabled();
  await user.type(draft, "Check open requests");
  await user.click(background);
  await waitFor(() => expect(background).toBeEnabled());
  expect(draft).toHaveValue("Check open requests");
  await user.click(background);
  expect(await screen.findByText("View job")).toHaveAttribute(
    "href",
    "/ai?view=jobs&job=42&session=team-thread",
  );
  expect(draft).toHaveValue("");
  const calls = api.invoke.mock.calls.filter(
    ([name]) => name === "ai.job.start",
  );
  expect(calls).toHaveLength(2);
  expect(calls[0][1]).toEqual({
    version: "1.0.0",
    input: {
      agentRef: "lead@3",
      question: "Check open requests",
      sessionId: "team-thread",
    },
    idempotencyKey: expect.any(String),
  });
  expect(calls[1][1]).toEqual(calls[0][1]);
  expect(api.stream).not.toHaveBeenCalled();
});

it("reads a background job and submits retry and cancellation using its current revision", async () => {
  const user = userEvent.setup();
  let status = "failed",
    revision = 2;
  api.invoke.mockImplementation(async (name) => {
    if (name === "ai.job.retry") {
      status = "queued";
      revision++;
    }
    if (name === "ai.job.cancel") {
      status = "cancelled";
      revision++;
    }
    const job = {
      status,
      revision,
      jobId: 18,
      runId: 99,
      agentName: "Daily checks",
      agentRef: "daily@2",
      attempts: 1,
      createdAt: run.createdAt,
      updatedAt: run.createdAt,
      sessionId: "work",
    };
    if (name === "ai.team.get")
      return receipt({
        runId: 99,
        promptTokens: 5,
        completionTokens: 4,
        durationMs: 22,
        status: "failed",
        items: [],
      });
    if (name === "ai.job.list") return receipt({ items: [job] });
    if (name === "ai.job.get")
      return receipt({ ...job, question: "Review the open work." });
    return receipt({ jobId: 18, status, revision });
  });
  show("/ai", true);
  await user.click(
    await screen.findByRole("button", { name: "Background jobs" }),
  );
  await user.click(await screen.findByRole("button", { name: /Daily checks/ }));
  expect(await screen.findByText("Review the open work.")).toBeVisible();
  await user.click(await screen.findByRole("button", { name: "Retry job" }));
  await user.click(await screen.findByRole("button", { name: "Cancel job" }));
  expect(status).toBe("queued");
  await user.click(screen.getByRole("button", { name: "Confirm" }));
  await screen.findByText("Cancelled");
  expect(
    api.invoke.mock.calls
      .filter(([name]) => ["ai.job.cancel", "ai.job.retry"].includes(name))
      .map(([name, req]) => [name, req.input]),
  ).toEqual([
    ["ai.job.retry", { jobId: 18, revision: 2 }],
    ["ai.job.cancel", { jobId: 18, revision: 3 }],
  ]);
  await user.click(screen.getByRole("button", { name: "Open conversation" }));
  expect(screen.getByTestId("session-url").textContent).toBe("?session=work");
});

it("loads older team results on demand and hides unavailable names and internal references", async () => {
  const user = userEvent.setup();
  api.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        agent: "lead",
        collaboration: "dynamic",
        question: "Compare",
        answer: "No evidence yet",
        status: "completed",
        invocations: [],
      },
      {
        ...run,
        id: 12,
        status: "completed",
        answer: "Solo result",
        invocations: [],
      },
    ],
  });
  api.invoke.mockImplementation(async (name) => {
    if (name !== "ai.team.get") throw Error(name);
    return receipt({
      runId: 9,
      status: "completed",
      promptTokens: 10,
      completionTokens: 4,
      durationMs: 120,
      items: [
        {
          id: 4,
          agentRef: "internal-reviewer@3",
          name: "",
          model: "model-X",
          promptTokens: 0,
          completionTokens: 0,
          durationMs: 25,
          toolCalls: 0,
          createdAt: run.createdAt,
          status: "failed",
          canCancel: false,
          dependsOn: ["internal-source@2"],
          errorCode: "dependency_failed",
        },
      ],
    });
  });
  show("/ai?session=reports");
  expect(await screen.findByText("Solo result")).toBeVisible();
  expect(api.invoke).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Team progress" }));
  expect(await screen.findByText("Agent name unavailable")).toBeVisible();
  expect(
    screen.getByText(/A required task did not finish successfully/),
  ).toBeVisible();
  expect(document.body.textContent).not.toContain("internal-reviewer");
  expect(document.body.textContent).not.toContain("internal-source");
  expect(api.invoke).toHaveBeenCalledOnce();
  expect(api.invoke).toHaveBeenCalledWith(
    "ai.team.get",
    { input: { runId: 9 }, version: "1.0.0" },
    { signal: expect.any(AbortSignal) },
  );
});
