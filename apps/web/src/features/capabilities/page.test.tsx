import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { changeLanguage, i18n } from "@/i18n";
import type { CapabilityContract } from "@/api/generated/models";
import { readSystemData } from "@/features/application-runtime/protocol/system-data";
import {
  CapabilityRuntimeFixture,
  capabilityDefinition,
  ExampleRuntimeFixture,
  exampleDefinition,
} from "./runtime-fixture.test-helper";

const api = vi.hoisted(() => ({
  application: vi.fn(),
  definitions: vi.fn(),
  invoke: vi.fn(),
  events: vi.fn(),
  invocations: vi.fn(),
  approvals: vi.fn(),
  decide: vi.fn(),
  permissions: [] as string[],
}));

vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: api.application,
}));

vi.mock("@/api/generated/baseline", async (original) => ({
  ...(await original<typeof import("@/api/generated/baseline")>()),
  capabilityDefinitions: api.definitions,
  capabilityInvoke: api.invoke,
  capabilityEvents: api.events,
  capabilityInvocations: api.invocations,
  capabilityApprovals: api.approvals,
  capabilityDecide: api.decide,
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant-a",

    permissions: api.permissions,
    account: { id: 4, fullName: "Ada", memberships: [] },
  }),
}));

it("keeps protected collection out of the general approval queue without dropping business reviews", async () => {
  const review = {
    id: 1,
    invocationId: "r1",
    capability: "example.record.archive",
    version: "1.0.0",
    status: "pending",
    expiresAt: "2027-01-01T00:00:00Z",
    approval: "confirm",
    mine: true,
  };
  api.approvals.mockResolvedValueOnce({
    status: 200,
    data: [
      review,
      { ...review, id: 2, secureFields: ["$receive"] },
      { ...review, id: 3, secureFields: ["password"] },
    ],
  });
  const queue = await readSystemData(
    "system.capability-approvals",
    {},
    new AbortController().signal,
  );
  expect(queue).toEqual([review]);
  expect(api.decide).not.toHaveBeenCalled();
});

const contracts: CapabilityContract[] = [
  {
    name: "example.record.list",
    version: "1.0.0",
    title: "List example records",
    description: "List records.",
    domain: "example",
    entity: "example_record",
    permission: "example.record.list",
    authorization: "authorized",
    risk: "low",
    approval: "auto",
    idempotent: true,
    readOnly: true,
    executor: "go:example.list",
    tags: ["example"],
    successEvents: [],
    inputSchema: { type: "object" },
    outputSchema: { type: "object" },
  },
  {
    name: "example.record.archive",
    version: "1.0.0",
    title: "Archive example record",
    description: "Archive a record.",
    domain: "example",
    entity: "example_record",
    permission: "example.record.archive",
    authorization: "authorized",
    risk: "high",
    approval: "confirm",
    idempotent: true,
    readOnly: false,
    executor: "go:example.archive",
    tags: ["example"],
    successEvents: ["example.record.archived"],
    inputSchema: { type: "object" },
    outputSchema: { type: "object" },
  },
];

const records = {
  invocationId: "inv_records",
  status: "succeeded" as const,
  data: {
    records: [
      { id: 7, title: "Line 3 changeover", status: "draft" },
      { id: 8, title: "Old checklist", status: "archived" },
    ],
  },
  eventIds: [],
  errorCode: "",
  traceId: "trace",
  replayed: false,
};

function show(Fixture = CapabilityRuntimeFixture) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <Fixture />
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

beforeEach(async () => {
  await changeLanguage("en", false);
  api.permissions = [
    "example.record.list",
    "example.record.create",
    "example.record.archive",
  ];
  api.application.mockImplementation(async (id: string) =>
    id === "example-playground" ? exampleDefinition : capabilityDefinition,
  );
  api.definitions.mockResolvedValue({ status: 200, data: contracts });
  api.events.mockResolvedValue({
    status: 200,
    data: [
      {
        eventId: "evt_1",
        type: "example.record.created",
        aggregateType: "example_record",
        aggregateId: "7",
        payload: { recordId: 7 },
        invocationId: "inv_2",
        correlationId: "trace",
        causationId: "run:1",
        depth: 0,
        createdAt: "2026-10-31T02:00:00Z",
        aiStatus: "completed",
        aiPolicy: "example-record-review",
        aiRunId: 3,
        deliveryProtocol: 1,
        deliveries: [],
        executions: [],
      },
    ],
  });
  api.invocations.mockResolvedValue({
    status: 200,
    data: [
      {
        invocationId: "inv_2",
        capability: "example.record.create",
        version: "1.0.0",
        origin: "human-ui",
        status: "succeeded",
        input: { title: "Line 3 changeover" },
        inputDigest: "digest",
        result: { id: 7 },
        errorCode: "",
        approvalId: 0,
        correlationId: "trace",
        causationId: "",
        triggerDepth: 0,
        durationMs: 4,
        traceId: "trace",
        createdAt: "2026-10-31T02:00:00Z",
        finishedAt: "2026-10-31T02:00:00Z",
      },
    ],
  });
  api.approvals.mockResolvedValue({ status: 200, data: [] });
  api.invoke.mockImplementation((name: string) => {
    if (name === "example.record.list") {
      return Promise.resolve({ status: 200, data: records });
    }
    if (name === "example.record.create") {
      return Promise.resolve({
        status: 200,
        data: {
          invocationId: "inv_3",
          status: "succeeded",
          data: { id: 9, title: "New record", status: "draft" },
          eventIds: ["evt_2"],
          errorCode: "",
          traceId: "trace",
          replayed: false,
        },
      });
    }
    return Promise.resolve({
      status: 200,
      data: {
        invocationId: "inv_4",
        status: "succeeded",
        data: { id: 7, title: "Line 3 changeover", status: "archived" },
        eventIds: ["evt_3"],
        errorCode: "",
        traceId: "trace",
        replayed: false,
      },
    });
  });
});

it("renders events with AI status and the catalog", async () => {
  show();
  expect(await screen.findByText("example.record.created")).toBeTruthy();
  expect(screen.getByText("AI reviewed")).toBeTruthy();
  expect(screen.getByText("Archive example record")).toBeTruthy();
  expect(screen.getByText("example.record.archive@1.0.0")).toBeTruthy();
  expect(screen.getAllByText("Grant required")).toHaveLength(2);
  // The entity tag renders the localized label, not the raw identifier.
  expect(screen.getAllByText("Example record").length).toBeGreaterThan(0);
  expect(screen.queryByText("example_record")).toBeNull();
});

it("distinguishes member and anonymous access without losing permission search", async () => {
  await changeLanguage("zh-CN", false);
  api.definitions.mockResolvedValue({
    status: 200,
    data: [
      contracts[0],
      {
        ...contracts[0],
        name: "example.profile.read",
        permission: "",
        authorization: "authenticated",
      },
      {
        ...contracts[0],
        name: "example.public.read",
        permission: "",
        authorization: "anonymous",
      },
    ],
  });
  show();
  expect(await screen.findByText("授权方式")).toBeTruthy();
  expect(screen.getByText("所需权限")).toBeTruthy();
  expect(screen.getByText("需单独授权")).toBeTruthy();
  expect(screen.getByText("成员默认可用")).toBeTruthy();
  expect(screen.getByText("匿名可用")).toBeTruthy();
  await userEvent.type(
    screen.getByPlaceholderText("搜索名称、领域或权限"),
    "example.record.list",
  );
  expect(screen.getByText("example.record.list")).toBeTruthy();
  expect(screen.queryByText("成员默认可用")).toBeNull();
  expect(screen.queryByText("匿名可用")).toBeNull();
});

it("separates policy progress and actual brief receipts", async () => {
  const policy = {
    policy: "project-task-brief",
    version: 1,
    status: "completed",
    runStatus: "completed",
    runId: 7,
    attempts: 1,
    errorCode: "",
    reviewReason: "",
    invocations: [],
  };
  const event = {
    eventId: "evt_2",
    aggregateType: "project_task",
    aggregateId: "8",
    depth: 0,
    createdAt: "2026-10-31T02:00:00Z",
    type: "project.task.assigned",
    deliveryProtocol: 2,
    deliveries: [],
    aiPolicy: "project-task-brief",
    aiStatus: "completed",
  };
  const approval = {
    invocationId: "i_1",
    capability: "project.task.brief.record",
    version: "1.0.0",
    status: "awaiting_approval",
    approvalId: 8,
    approvalStatus: "pending",
    receipts: [],
    errorCode: "",
    issueReason: "",
  };
  api.events.mockResolvedValue({
    status: 200,
    data: [
      {
        ...event,
        executions: [
          policy,
          {
            ...policy,
            policy: "follow-on",
            status: "running",
            runStatus: "running",
            reviewReason: "run_unconfirmed",
            runId: 9,
          },
        ],
      },
      {
        ...event,
        eventId: "evt_3",
        executions: [
          {
            ...policy,
            runStatus: "awaiting_approval",
            invocations: [approval],
          },
        ],
      },
      {
        ...event,
        eventId: "evt_4",
        executions: [
          {
            ...policy,
            invocations: [
              {
                ...approval,
                status: "succeeded",
                approvalStatus: "executed",
                receipts: ["project.task.brief.recorded"],
              },
            ],
          },
        ],
      },
      {
        ...event,
        eventId: "evt_5",
        executions: [
          {
            ...policy,
            invocations: [
              {
                ...approval,
                status: "failed",
                issueReason: "assignmentSuperseded",
              },
            ],
          },
        ],
      },
      {
        ...event,
        eventId: "evt_6",
        executions: [
          { ...policy, invocations: [{ ...approval, status: "succeeded" }] },
        ],
      },
    ],
  });
  const user = userEvent.setup();
  show();
  expect(await screen.findByText("No brief recorded")).toBeTruthy();
  expect(screen.getAllByText("Brief recorded")).toHaveLength(1);
  expect(screen.getByText("Brief pending")).toBeTruthy();
  expect(screen.getByText("Earlier assignment superseded")).toBeTruthy();
  expect(screen.getByText("Brief not verified")).toBeTruthy();
  await user.click(
    screen.getByRole("button", { name: "Delivery details (2)" }),
  );
  expect(await screen.findByText("follow-on · v1")).toBeTruthy();
  expect(screen.getByText("Review required · run_unconfirmed")).toBeTruthy();
  await user.click(
    screen.getAllByRole("button", { name: "Delivery details (1)" })[0],
  );
  expect(await screen.findByText("Approval #8 · Pending")).toBeTruthy();
});

it("leaves a completed policy unverified when its source run cannot be matched", async () => {
  api.events.mockResolvedValue({
    status: 200,
    data: [
      {
        eventId: "evt_missing_run",
        type: "project.task.assigned",
        aggregateType: "project_task",
        aggregateId: "8",
        depth: 0,
        createdAt: "2026-10-31T02:00:00Z",
        deliveryProtocol: 2,
        deliveries: [],
        aiPolicy: "project-task-brief",
        aiStatus: "completed",
        executions: [
          {
            policy: "project-task-brief",
            version: 1,
            status: "completed",
            runStatus: "",
            runId: 0,
            attempts: 1,
            errorCode: "",
            reviewReason: "",
            invocations: [],
          },
        ],
      },
    ],
  });
  show();
  expect(await screen.findByText("Brief not verified")).toBeTruthy();
  expect(screen.queryByText("No brief recorded")).toBeNull();
  expect(screen.queryByText("Brief recorded")).toBeNull();
});

it("displays capability metadata when optional translations are absent", async () => {
  await changeLanguage("zh-CN", false);
  api.definitions.mockResolvedValue({
    status: 200,
    data: [
      {
        ...contracts[0],
        name: "plugin.report.list",
        description: "Read reports from the plugin.",
      },
      {
        ...contracts[1],
        name: "settings.history.rollback",
        entity: "settings_version",
        description: "Create a new revision from a published settings version.",
      },
    ],
  });
  const consoleError = vi.spyOn(console, "error");
  try {
    show();
    expect(
      await screen.findByText("Read reports from the plugin."),
    ).toBeTruthy();
    expect(screen.getByText("plugin.report.list")).toBeTruthy();
    expect(screen.getByText("回滚系统设置")).toBeTruthy();
    expect(screen.getByText("从已发布的设置版本创建一个新修订。")).toBeTruthy();
    expect(consoleError).not.toHaveBeenCalledWith(
      expect.stringContaining("Missing translation: capability:definitions."),
    );
  } finally {
    consoleError.mockRestore();
  }
});

it("creates a record through the capability gateway", async () => {
  show(ExampleRuntimeFixture);
  expect(await screen.findByText("Line 3 changeover")).toBeTruthy();
  const input = await screen.findByLabelText("Record title");
  await userEvent.type(input, "New record");
  await userEvent.click(screen.getByRole("button", { name: /Create record/ }));
  await waitFor(() =>
    expect(api.invoke).toHaveBeenCalledWith(
      "example.record.create",
      expect.objectContaining({
        input: { title: "New record" },
        idempotencyKey: expect.any(String),
      }),
    ),
  );
  expect(await screen.findByText(/Record #9 created/)).toBeTruthy();
});

it("archives with a stable idempotency key", async () => {
  show(ExampleRuntimeFixture);
  const buttons = await screen.findAllByRole("button", { name: /Archive/ });
  await userEvent.click(buttons[0]);
  await waitFor(() =>
    expect(api.invoke).toHaveBeenCalledWith(
      "example.record.archive",
      expect.objectContaining({
        input: { id: 7 },
        idempotencyKey: "archive:7",
      }),
    ),
  );
});

it("hides write actions and explains the missing grant", async () => {
  api.permissions = [];
  show(ExampleRuntimeFixture);
  expect(
    await screen.findByText(/you do not have access to this page/i),
  ).toBeTruthy();
  expect(screen.queryByLabelText("Record title")).toBeNull();
});
