import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { i18n, changeLanguage } from "@/i18n";
import { AssistantProvider } from "./provider";
import { AssistantLauncher } from "./widget";

const mocks = vi.hoisted(() => ({
  status: vi.fn(),
  chat: vi.fn(),
  agent: vi.fn(),
  runs: vi.fn(),
  runDetail: vi.fn(),
  continueAfterApprovals: vi.fn(),
  approvals: vi.fn(),
  decide: vi.fn(),
  invoke: vi.fn(),
  capabilityInvoke: vi.fn(),
  departmentId: 1,
  permissions: ["assistant:use"] as string[],
  toolsAvailable: true,
}));

vi.mock("@/api/generated/baseline", () => ({
  assistantStatus: mocks.status,
  assistantChat: mocks.chat,
  assistantAgent: mocks.agent,
  aiRuns: mocks.runs,
  aiRunDetail: mocks.runDetail,
  aiContinueAfterApprovals: mocks.continueAfterApprovals,
  capabilityApprovals: mocks.approvals,
  capabilityDecide: mocks.decide,
  capabilityInvoke: mocks.capabilityInvoke,
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "test",
    account: { id: 1 },
    identityBindingId: String(mocks.departmentId),
    authorizationVersion: "test-version",
    permissions: mocks.permissions,
  }),
}));

vi.mock("@/features/webmcp/provider", () => ({
  useWebMcp: () => ({
    status: "disconnected",
    toolCount: 1,
    connection: {
      ensureLocalTools: async () => undefined,
      registry: {
        list: () =>
          mocks.toolsAvailable
            ? [
                {
                  name: "baseline_page_context",
                  description: "Read current route",
                  inputSchema: { type: "object", properties: {} },
                },
              ]
            : [],
        invoke: mocks.invoke,
      },
    },
  }),
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.sessionStorage.clear();
  mocks.departmentId = 1;
  mocks.permissions = ["assistant:use"];
  mocks.toolsAvailable = true;
});

it("renders a record card for a project returned by the floating assistant", async () => {
  await changeLanguage("en", false);
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "test",
    },
  });
  mocks.agent.mockResolvedValueOnce({
    status: 200,
    data: { content: "I found a project.", tools: ["project.get"], runId: 31 },
  });
  mocks.runDetail.mockResolvedValueOnce({
    status: 200,
    data: {
      id: 31,
      status: "completed",
      invocations: [
        {
          origin: "agent",
          capability: "project.get",
          status: "succeeded",
          version: "1.0.0",
          input: { id: 8 },
        },
      ],
    },
  });
  mocks.capabilityInvoke.mockResolvedValueOnce({
    status: 200,
    data: {
      status: "succeeded",
      data: { id: 8, name: "Data migration", status: "active" },
    },
  });
  const client = new QueryClient();
  render(
    <MemoryRouter>
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <AssistantProvider>
            <AssistantLauncher />
          </AssistantProvider>
        </I18nextProvider>
      </QueryClientProvider>
    </MemoryRouter>,
  );

  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  await user.type(screen.getByRole("textbox"), "Find the migration project");
  await user.click(screen.getByRole("button", { name: "Send" }));
  expect(
    await screen.findByRole("link", { name: "View record" }),
  ).toHaveAttribute("href", "/projects/8");
  expect(screen.getByText("Data migration")).toBeVisible();
});

it("does not execute a page tool that disappeared while the agent was planning", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "test",
    },
  });
  mocks.agent
    .mockImplementationOnce(async () => {
      mocks.toolsAvailable = false;
      return {
        status: 200,
        data: {
          content: "",
          tools: [],
          mode: "agent",
          model: "test",
          runId: 7,
          resumeToken: "single-use",
          pageCall: {
            id: "call-revoked",
            name: "baseline_page_context",
            arguments: "{}",
          },
        },
      };
    })
    .mockResolvedValueOnce({
      status: 200,
      data: {
        content: "The page tool is no longer available.",
        tools: [],
        mode: "agent",
        model: "test",
        runId: 7,
      },
    });
  renderAssistant();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  await user.type(
    screen.getByRole("textbox", { name: "Ask the assistant…" }),
    "Read this page",
  );
  await user.click(screen.getByRole("button", { name: "Send" }));
  await screen.findByText("The page tool is no longer available.");
  expect(mocks.invoke).not.toHaveBeenCalled();
  const resumed = mocks.agent.mock.calls[1][0];
  expect(JSON.parse(resumed.toolResult)).toEqual({
    content: '{"code":"tool_unavailable"}',
    isError: true,
  });
});

function renderAssistant(
  client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  }),
) {
  return render(
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <AssistantProvider>
            <AssistantLauncher />
          </AssistantProvider>
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
}

it("refreshes the current identity's subscribed reads after a direct capability call", async () => {
  await changeLanguage("en", false);
  const client = new QueryClient();
  const action = "digitalEmployee.post.create";
  const current = [
    "ai",
    "test",
    1,
    "1",
    0,
    "",
    "test-version",
    "digitalemployees",
    "post.list",
  ];
  const other = ["ai", "different", ...current.slice(2)];
  for (const queryKey of [current, other]) {
    await client.fetchQuery({
      queryKey,
      queryFn: async () => [],
      meta: { refreshAfterTools: [action] },
    });
  }
  mocks.status.mockResolvedValue({
    status: 200,
    data: { enabled: true, configured: true, agentEnabled: true },
  });
  mocks.agent.mockResolvedValueOnce({
    status: 200,
    data: { content: "Employee saved.", tools: [action] },
  });
  renderAssistant(client);
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  await user.type(
    screen.getByRole("textbox", { name: "Ask the assistant…" }),
    "Create an employee",
  );
  await user.click(screen.getByRole("button", { name: "Send" }));
  await screen.findByText("Employee saved.");
  expect(client.getQueryState(current)?.isInvalidated).toBe(true);
  expect(client.getQueryState(other)?.isInvalidated).toBe(false);
  expect(mocks.invoke).not.toHaveBeenCalled();
  expect(mocks.decide).not.toHaveBeenCalled();
});

it.each([
  { capability: "mcp.token.rotate", field: "secret", label: "Secret key" },
  {
    capability: "identity.membership.invite",
    field: "code",
    label: "Invitation code",
  },
  {
    capability: "settings.password.verify",
    field: "proof",
    label: "Reauthentication proof",
  },
  { capability: "identity.mfa.enroll", field: "secret", label: "Secret key" },
])(
  "requires explicit private delivery of $capability outside the assistant and cache",
  async ({ capability, field, label }) => {
    await changeLanguage("en");
    const password = field !== "code";
    mocks.status.mockResolvedValue({
      status: 200,
      data: { enabled: true, configured: true, agentEnabled: true },
    });
    mocks.agent.mockResolvedValue({
      status: 200,
      data: {
        content: "Collect the result.",
        tools: [],
        approvalIds: [7],
        runId: 9,
      },
    });
    const invocation = {
      invocationId: "rotate",
      approvalId: 7,
      capability,
      status: "awaiting_approval",
    };
    mocks.runDetail.mockResolvedValue({
      status: 200,
      data: {
        id: 9,
        status: "awaiting_approval",
        origin: "human-ui",
        causationId: "",
        invocations: [invocation],
      },
    });
    mocks.continueAfterApprovals.mockResolvedValue({ status: 200, data: {} });
    mocks.approvals.mockResolvedValue({
      status: 200,
      data: [
        {
          id: 7,
          invocationId: invocation.invocationId,
          capability,
          risk: "high",
          expiresAt: "2026-11-29T00:00:00Z",
          arguments: {},
          secureFields: password ? ["password", "$receive"] : ["$receive"],
        },
      ],
    });
    const secret = "one-time-test-value";
    mocks.decide.mockResolvedValue({
      status: 200,
      data: {
        status: "succeeded",
        data: {
          [field]: secret,
          token: { name: "not-an-output-field" },
          ...(capability === "identity.mfa.enroll" && {
            uri: "otpauth://totp/Example?secret=" + secret,
          }),
        },
      },
    });
    const client = new QueryClient();
    renderAssistant(client);
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Open agent" }));
    await user.type(screen.getByRole("textbox"), "Issue a credential");
    await user.click(screen.getByRole("button", { name: "Send" }));
    const receive = await screen.findByRole("button", {
      name: "Run and receive",
    });
    expect(mocks.decide).not.toHaveBeenCalled();
    expect(screen.queryByText(/\$receive/)).toBeNull();
    if (password)
      await user.type(screen.getByLabelText("Password"), "fixture-password");
    mocks.approvals.mockResolvedValue({ status: 200, data: [] });
    await user.click(receive);
    const delivered = await screen.findByLabelText(label);
    if (capability === "identity.mfa.enroll") {
      expect(
        await screen.findByAltText("Authenticator setup QR code"),
      ).toHaveAttribute("src", expect.stringMatching(/^data:image\/svg\+xml,/));
    }
    expect(delivered).toHaveValue(secret);
    expect(delivered).toHaveAttribute("readonly");
    expect(screen.queryByText("not-an-output-field")).toBeNull();
    expect(mocks.decide).toHaveBeenCalledExactlyOnceWith(7, {
      approve: true,
      note: "",
      secureInput: password ? { password: "fixture-password" } : {},
    });
    await waitFor(() =>
      expect(mocks.continueAfterApprovals).toHaveBeenCalledOnce(),
    );
    expect(
      JSON.stringify([
        client
          .getQueryCache()
          .getAll()
          .map((entry) => entry.state.data),
        client
          .getMutationCache()
          .getAll()
          .map((entry) => entry.state),
        mocks.agent.mock.calls,
        mocks.continueAfterApprovals.mock.calls,
        mocks.invoke.mock.calls,
        sessionStorage,
      ]),
    ).not.toContain(secret);
    window.dispatchEvent(new Event("baseline:webmcp-revoke"));
    await waitFor(() => expect(screen.queryByDisplayValue(secret)).toBeNull());
  },
);

it("shows and completes the original secure mailbox form in the assistant", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: { enabled: true, configured: true, agentEnabled: true },
  });
  mocks.agent.mockResolvedValue({
    status: 200,
    data: {
      content: "Enter the code below.",
      tools: [],
      approvalIds: [7],
      runId: 9,
    },
  });
  const invocation = {
    invocationId: "mailbox-invocation",
    approvalId: 7,
    capability: "mail.mailbox.onboard",
    status: "awaiting_approval",
  };
  const run = {
    id: 9,
    status: "awaiting_approval",
    origin: "human-ui",
    causationId: "",
    question: "Connect my email",
    answer: "Enter the code below.",
    invocations: [invocation],
  };
  const followUp = {
    ...run,
    id: 10,
    status: "completed",
    causationId: "approval-continuation:9",
    invocations: [],
    answer: "Your mailbox is connected. You can ask me to find a message.",
  };
  mocks.runDetail.mockResolvedValue({ status: 200, data: run });
  mocks.continueAfterApprovals.mockResolvedValue({
    status: 200,
    data: { run: followUp },
  });
  mocks.approvals.mockResolvedValue({
    status: 200,
    data: [
      {
        id: 7,
        invocationId: invocation.invocationId,
        capability: "mail.mailbox.onboard",
        risk: "high",
        expiresAt: "2026-11-29T00:00:00Z",
        arguments: { emailAddress: "user@example.test" },
        secureFields: ["password"],
      },
    ],
  });
  mocks.decide.mockResolvedValue({
    status: 200,
    data: { status: "succeeded", data: { status: "active" } },
  });
  const view = renderAssistant();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  await user.type(
    screen.getByRole("textbox", { name: "Ask the assistant…" }),
    "Connect my email",
  );
  await user.click(screen.getByRole("button", { name: "Send" }));
  await user.type(
    await screen.findByLabelText("Mailbox authorization code"),
    "secure-test-code",
  );
  mocks.approvals.mockResolvedValue({ status: 200, data: [] });
  await user.click(screen.getByRole("button", { name: "Connect mailbox" }));
  expect(mocks.decide).toHaveBeenCalledWith(7, {
    approve: true,
    note: "",
    secureInput: { password: "secure-test-code" },
  });
  expect(mocks.agent).toHaveBeenCalledTimes(1);
  expect(
    await screen.findByText(
      "Mailbox connected. Sending and receiving were verified.",
    ),
  ).toBeVisible();
  expect(await screen.findByText(followUp.answer)).toBeVisible();
  expect(mocks.continueAfterApprovals).toHaveBeenCalledExactlyOnceWith(
    9,
    expect.anything(),
  );
  view.unmount();
  mocks.runs.mockResolvedValue({
    status: 200,
    data: [
      {
        ...run,
        status: "completed",
        invocations: [
          {
            ...invocation,
            status: "succeeded",
            result: { data: { status: "active" } },
          },
        ],
      },
      followUp,
    ],
  });
  renderAssistant();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  expect(await screen.findByText(followUp.answer)).toBeVisible();
  expect(screen.getAllByText(run.question)).toHaveLength(1);
  expect(
    screen.getByText("Mailbox connected. Sending and receiving were verified."),
  ).toBeVisible();
  expect(mocks.continueAfterApprovals).toHaveBeenCalledTimes(1);
});

it("restores server history after a reload and starts a fresh session after clearing", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: { enabled: true, configured: true, agentEnabled: true },
  });
  mocks.agent.mockResolvedValue({
    status: 200,
    data: { content: "First reply", tools: [] },
  });
  mocks.runs.mockResolvedValue({
    status: 200,
    data: [{ id: 7, question: "First question", answer: "First reply" }],
  });

  const user = userEvent.setup();
  async function open() {
    await user.click(await screen.findByRole("button", { name: "Open agent" }));
  }
  async function send(text: string) {
    await user.type(
      screen.getByRole("textbox", { name: "Ask the assistant…" }),
      text,
    );
    await user.click(screen.getByRole("button", { name: "Send" }));
  }

  const first = renderAssistant();
  await open();
  await send("First question");
  await screen.findByText("First reply");
  const { sessionId } = mocks.agent.mock.calls[0][0];
  expect(screen.getByLabelText("Open team workbench")).toHaveAttribute(
    "href",
    `/ai?session=${sessionId}`,
  );
  first.unmount();

  const restored = renderAssistant();
  await open();
  await screen.findByText("First reply");
  expect(screen.getByText("First question")).toBeInTheDocument();
  expect(mocks.runs).toHaveBeenCalledWith(
    { sessionId, limit: 100 },
    expect.anything(),
  );
  await send("Follow-up");
  expect(mocks.agent.mock.calls[1][0].sessionId).toBe(sessionId);
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "Stop" }),
    ).not.toBeInTheDocument(),
  );
  await user.click(screen.getByRole("button", { name: /clear/i }));
  expect(screen.getByLabelText("Open team workbench")).toHaveAttribute(
    "href",
    "/ai",
  );
  expect(screen.queryByText("First question")).not.toBeInTheDocument();
  await send("New question");
  expect(mocks.agent.mock.calls[2][0].sessionId).not.toBe(sessionId);
  restored.unmount();

  mocks.departmentId = 2;
  renderAssistant();
  await open();
  expect(mocks.runs).toHaveBeenCalledTimes(1);
  expect(screen.queryByText("First question")).not.toBeInTheDocument();
});

it("stays hidden for accounts without the assistant grant", async () => {
  await changeLanguage("en");
  mocks.permissions = [];
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "glm-5.3-flash",
    },
  });
  renderAssistant();
  await new Promise((resolve) => setTimeout(resolve, 20));
  expect(mocks.status).not.toHaveBeenCalled();
  expect(
    screen.queryByRole("button", { name: "Open agent" }),
  ).not.toBeInTheDocument();
});

it("stays hidden while the assistant is disabled", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: { enabled: false, configured: true, model: "glm-5.3-flash" },
  });
  renderAssistant();
  await waitFor(() => expect(mocks.status).toHaveBeenCalled());
  expect(
    screen.queryByRole("button", { name: "Open agent" }),
  ).not.toBeInTheDocument();
});

it("opens the floating panel and returns to the icon only when closed", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "glm-5.3-flash",
    },
  });
  renderAssistant();
  const user = userEvent.setup();
  const trigger = await screen.findByRole("button", { name: "Open agent" });
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();

  await user.click(trigger);
  expect(screen.getByRole("dialog", { name: "Assistant" })).toBeInTheDocument();
  expect(screen.getByText("glm-5.3-flash")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Close agent" }));
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(
    screen.getByRole("button", { name: "Open agent" }),
  ).toBeInTheDocument();
});

it("closes the panel with Escape", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "glm-5.3-flash",
    },
  });
  renderAssistant();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it.each([
  { isError: false, length: 0 },
  { isError: true, length: 0 },
  { isError: false, length: 9000 },
  { isError: false, length: 12000 },
])(
  "returns the WebMCP result within the continuation contract (isError=$isError, length=$length)",
  async ({ isError, length }) => {
    await changeLanguage("en");
    mocks.status.mockResolvedValue({
      status: 200,
      data: {
        enabled: true,
        configured: true,
        agentEnabled: true,
        model: "glm-5.3-flash",
      },
    });
    const content = JSON.stringify({
      route: "/accounts",
      text: "a".repeat(length),
    });
    mocks.invoke.mockResolvedValue({
      isError,
      content: [{ type: "text", text: content }],
    });
    mocks.agent
      .mockResolvedValueOnce({
        status: 200,
        data: {
          content: "",
          model: "glm-5.3-flash",
          mode: "agent",
          tools: [],
          runId: 42,
          resumeToken: "once",
          pageCall: {
            id: "call_1",
            name: "baseline_page_context",
            arguments: "{}",
          },
        },
      })
      .mockResolvedValueOnce({
        status: 200,
        data: {
          content: "You are on the accounts page.",
          model: "glm-5.3-flash",
          mode: "agent",
          tools: [],
          runId: 42,
          resumeToken: "once",
        },
      });

    renderAssistant();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Open agent" }));
    await user.type(
      screen.getByRole("textbox", { name: "Ask the assistant…" }),
      "Where am I?",
    );
    await user.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() =>
      expect(
        screen.getByText("You are on the accounts page."),
      ).toBeInTheDocument(),
    );
    expect(mocks.invoke).toHaveBeenCalledWith(
      "baseline_page_context",
      {},
      undefined,
    );
    const first = mocks.agent.mock.calls[0][0];
    const second = mocks.agent.mock.calls[1][0];
    expect(second).toMatchObject({
      runId: 42,
      resumeToken: "once",
      toolCallId: "call_1",
      sessionId: first.sessionId,
    });
    expect(JSON.parse(second.toolResult)).toEqual(
      length === 12000
        ? { code: "result_too_large", isError: true }
        : { content, isError },
    );
    expect(first.tools).toEqual([
      {
        name: "baseline_page_context",
        description: "Read current route",
        parameters: { type: "object", properties: {} },
      },
    ]);
    expect(mocks.chat).not.toHaveBeenCalled();
  },
);

it("uses the assistant directly without a page mode switch", async () => {
  await changeLanguage("en");
  mocks.status.mockResolvedValue({
    status: 200,
    data: {
      enabled: true,
      configured: true,
      agentEnabled: true,
      model: "glm-5.3-flash",
    },
  });
  mocks.agent.mockResolvedValue({
    status: 200,
    data: {
      content: "密码至少 12 位（账号规范）。",
      tools: ["knowledge_search"],
      model: "glm-5.3-flash",
      mode: "agent",
    },
  });
  renderAssistant();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Open agent" }));
  expect(
    screen.queryByRole("group", { name: "Answer mode" }),
  ).not.toBeInTheDocument();
  await user.type(
    screen.getByRole("textbox", { name: "Ask the assistant…" }),
    "密码要求是什么",
  );
  await user.click(screen.getByRole("button", { name: "Send" }));

  await waitFor(() =>
    expect(
      screen.getByText("密码至少 12 位（账号规范）。"),
    ).toBeInTheDocument(),
  );
  expect(mocks.agent).toHaveBeenCalledWith(
    expect.objectContaining({
      question: "密码要求是什么",
      sessionId: expect.any(String),
      tools: expect.any(Array),
    }),
    expect.objectContaining({ signal: expect.anything() }),
  );
  expect(mocks.chat).not.toHaveBeenCalled();
  expect(screen.getByText("Requested knowledge_search")).toBeInTheDocument();
});
