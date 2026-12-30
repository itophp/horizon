import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { beforeEach, expect, it, vi } from "vitest";
import { readFileSync } from "node:fs";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { changeLanguage, i18n } from "@/i18n";

import { home, runs, draftUrl } from "./workspace-api";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  write: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.write,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 51, memberships: [] },
    tenantId: "test",
    permissions: api.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, defaultValue: unknown) => defaultValue,
  }),
}));

const application = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).find(
  (app) => app.id === "digitalemployees" && app.version === "1.2.0",
)!.protocol!;
const agents = [
  { name: "Analyst", ref: "anna@2" },
  { name: "Verifier", ref: "vera@1" },
];
const source = {
  ref: "employee.directory@1.0.0",
  title: "Directory query",
  readOnly: true,
  events: ["employee.hired"],
  input: JSON.stringify({
    type: "object",
    properties: {
      keyword: { type: "string" },
      pageSize: { type: "integer", minimum: 1 },
      active: { type: "boolean" },
    },
  }),
};
const send = {
  ref: "message.send@1.0.0",
  title: "Send message",
  readOnly: false,
  events: [],
  input: JSON.stringify({
    type: "object",
    properties: { title: { type: "string" }, recipients: { type: "array" } },
  }),
};
const fields = {
  name: "Erin",
  role: "Reviewer",
  scope: "Current employees",
  goal: "Check new hires",
  criteria: "Verified facts",
  limits: "Draft only",
  source: source.ref,
  allow: [source.ref],
  deny: [],
  events: source.events,
  agents: agents.map((item) => item.ref),
  mode: "multi",
};
const post = {
  ...fields,
  resolved: agents,
  id: 5,
  revision: 2,
  enabled: true,
  triggers: ["event", "manual"],
};
const createdAt = "2026-12-29T12:00:00Z";
const run = {
  id: 10,
  postId: 5,
  name: post.name,
  role: post.role,
  revision: 2,
  trigger: "event",
  state: "succeeded",
  createdAt,
  elapsedMs: 4235,
  agents,
  hasDraft: true,
};
const steps = agents.map((agent, index) => ({
  ...agent,
  stage: index ? "final" : "sequence",
  input: "Input for " + agent.name,
  output: "Result from " + agent.name,
  elapsedMs: 220,
  startedAt: createdAt,
}));
const permissions = [
  ...[
    "post.list",
    "post.save",
    "post.get",
    "post.enable",
    "post.pause",
    "post.remove",
    "source.list",
    "run.start",
    "run.get",
    "run.list",
    "agent.list",
    "draft.get",
    "draft.review",
    "task.complete",
  ].map((item) => "digitalEmployee." + item),
  "assistant:use",
  "ai.config.read",
  "ai.config.agent.publish",
];
let accepted = false;
let removed = false;
let published = false;
let publishedTools: string[] = [];
beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en", false);
  accepted = false;
  removed = false;
  published = false;
  publishedTools = [];
  api.read.mockImplementation(
    async (action: string, input: Record<string, unknown>) => {
      switch (action) {
        case "digitalEmployee.source.list":
          return { items: [source, send] };
        case "digitalEmployee.agent.list":
          return {
            items: published
              ? [...agents, { ref: "new@1", name: "Architect" }]
              : agents,
          };
        case "digitalEmployee.post.list":
          return removed
            ? { items: [], total: 0 }
            : { items: [{ ...post, agents }], total: 1 };
        case "digitalEmployee.post.get":
          return post;
        case "digitalEmployee.run.list":
          return { items: [run], total: 1 };
        case "digitalEmployee.run.get":
          return {
            ...run,
            planned: agents,
            mode: "multi",
            reason: "Triggered by a business event",
            goal: fields.goal,
            steps,
            review: "pending",
          };
        case "digitalEmployee.draft.get":
          return {
            id: input.id,
            content: "Review output",
            review: accepted ? "approved" : "pending",
            createdAt,
          };
        case "ai.config.read":
          if (input.toolSearch)
            return {
              agentToolLimit: 10,
              agentToolOptions: [
                {
                  name: "employee.directory",
                  version: "1.0.0",
                  title: source.title,
                  write: false,
                },
                {
                  name: "message.send",
                  version: "1.0.0",
                  title: send.title,
                  write: true,
                },
                {
                  name: "digitalEmployee.post.list",
                  version: "1.0.0",
                  title: "Employee control",
                  write: false,
                },
              ],
            };
          return published
            ? {
                revision: 2,
                agents: [
                  {
                    id: "new",
                    name: "Architect",
                    version: 1,
                    instruction: "Lead",
                    tools: publishedTools,
                  },
                ],
              }
            : { revision: 1, agents: [] };
        default:
          throw new Error(action);
      }
    },
  );
  api.write.mockImplementation(
    async (action: string, _version: string, input: { tools: string[] }) => {
      if (action === "digitalEmployee.draft.review") accepted = true;
      if (action === "digitalEmployee.post.remove") removed = true;
      if (action === "ai.config.agent.publish") {
        published = true;
        publishedTools = input.tools;
      }
      return {
        status: "succeeded",
        data:
          action === "ai.config.agent.publish"
            ? { revision: 2 }
            : { id: action === "digitalEmployee.run.start" ? 10 : 5 },
      };
    },
  );
});
function mount(
  path: string,
  allow = permissions,
  readOnly = false,
  providedClient?: QueryClient,
) {
  api.permissions = allow;
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: application.pages.map((page) => ({
          path: page.route,
          element: (
            <ProtocolPage
              application={application}
              page={page}
              readOnly={readOnly}
              invocation={{
                applicationId: application.id,
                pageId: page.id,
                metadataVersion: "1",
                installationRevision: 1,
              }}
            />
          ),
        })),
      },
    ],
    { initialEntries: [path] },
  );

  const client =
    providedClient ??
    new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <RouterProvider router={router} />
      </I18nextProvider>
    </QueryClientProvider>,
  );
  return userEvent.setup();
}

it("shows only metadata and follows a real step link, with separate output review", async () => {
  const user = mount(runs);
  expect(await screen.findByText("Erin")).toBeVisible();
  expect(screen.queryByText(steps[0].input)).toBeNull();
  await user.click(screen.getByRole("link", { name: /Analyst/ }));
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByText(steps[1].input)).toBeNull();
  await user.click(screen.getByRole("button", { name: /All steps/ }));
  expect(await screen.findByText(steps[1].input)).toBeVisible();
  await user.click(screen.getByRole("link", { name: /Open draft/ }));
  expect(await screen.findByText("Review output")).toBeVisible();
  await user.type(screen.getByRole("textbox", { name: "Review note" }), "OK");
  await user.click(screen.getByRole("button", { name: "Approve" }));
  expect(await screen.findByText("Approved")).toBeVisible();
  expect(api.write.mock.calls.map((call) => call.slice(0, 3))).toEqual([
    [
      "digitalEmployee.draft.review",
      "1.0.0",
      { id: 10, note: "OK", review: "approved" },
    ],
  ]);
});

it("creates a job manually, reorders pinned versions and confirms before running the saved revision", async () => {
  const user = mount(home);
  await user.click(
    await screen.findByRole("button", { name: "Add digital employee" }),
  );
  for (const [label, value] of [
    ["Employee name", fields.name],
    ["Job role", fields.role],
    ["Goal", fields.goal],
    ["Scope", fields.scope],
  ]) {
    await user.type(await screen.findByRole("textbox", { name: label }), value);
  }
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.click(await screen.findByRole("button", { name: /Analyst/ }));
  await user.click(await screen.findByRole("button", { name: /Verifier/ }));
  await user.click(
    await screen.findByRole("button", { name: "Move agent 2 up" }),
  );
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.click(
    await screen.findByRole("combobox", { name: "Data source" }),
  );
  expect(api.read).toHaveBeenCalledWith(
    "digitalEmployee.source.list",
    { agents: ["vera@1", "anna@2"] },
    expect.any(AbortSignal),
  );
  expect(screen.queryByRole("option", { name: /Send message/ })).toBeNull();
  await user.click(
    await screen.findByRole("option", { name: /Directory query/ }),
  );
  await user.click(await screen.findByRole("checkbox", { name: "On demand" }));
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.type(
    await screen.findByRole("textbox", { name: "Limits" }),
    fields.limits,
  );
  await user.type(
    screen.getByRole("textbox", { name: /Criteria/i }),
    fields.criteria,
  );
  await user.click(screen.getByRole("button", { name: "Next" }));
  expect(api.write).not.toHaveBeenCalled();
  await user.click(
    await screen.findByRole("button", {
      name: "Save and prepare test",
    }),
  );
  const dialog = await screen.findByRole("dialog");
  expect(api.write.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.post.save",
    "1.0.0",
    {
      ...fields,
      events: [],
      agents: ["vera@1", "anna@2"],
      triggers: ["manual"],
    },
  ]);
  expect(api.write.mock.calls[0][2]).not.toHaveProperty("constraints");
  expect(within(dialog).queryByRole("combobox")).toBeNull();
  expect(api.write).toHaveBeenCalledTimes(1);
  await user.click(within(dialog).getByRole("button", { name: "Test" }));
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByRole("dialog", { hidden: true })).toBeNull();
  expect(document.querySelector(".workspace-tab[hidden]")).not.toBeNull();
  expect(api.write.mock.calls[1].slice(0, 3)).toEqual([
    "digitalEmployee.run.start",
    "1.0.0",
    { id: 5, revision: 2, trigger: "test" },
  ]);
});

it("keeps creation of a lead separate from selecting an existing agent", async () => {
  const user = mount(home + "?setup=new");
  await user.click(await screen.findByRole("button", { name: "Agents" }));
  await user.click(
    await screen.findByRole("button", { name: "Select lead agent" }),
  );
  expect(
    await screen.findByRole("button", { name: "Select lead agent" }),
  ).toHaveAttribute("aria-pressed", "true");
  expect(
    screen.queryByRole("textbox", { name: "Lead agent instructions" }),
  ).toBeNull();
  await user.click(screen.getByRole("button", { name: "Create lead agent" }));
  expect(
    await screen.findByRole("textbox", { name: "Lead agent instructions" }),
  ).toHaveValue("");
  expect(api.write).not.toHaveBeenCalled();
});

it("requires separate approval to publish a tool-free lead and never binds it automatically", async () => {
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Agents" }));
  await user.click(screen.getByRole("button", { name: "Create lead agent" }));
  await user.type(
    screen.getByRole("textbox", { name: "Lead agent name" }),
    "Architect",
  );
  await user.type(
    screen.getByRole("textbox", { name: "Lead agent instructions" }),
    "Lead",
  );
  await user.click(screen.getByRole("button", { name: "Preview publication" }));
  const dialog = await screen.findByRole("dialog");
  expect(api.write).not.toHaveBeenCalled();
  await user.click(
    within(dialog).getByRole("button", { name: "Publish and select" }),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await screen.findByText("Lead");
  expect(api.write.mock.calls.map((call) => call.slice(0, 3))).toEqual([
    [
      "ai.config.agent.publish",
      "1.0.0",
      {
        baseRevision: 1,
        name: "Architect",
        instruction: "Lead",
        modelProfile: "",
        maxIterations: 5,
        tools: [],
        contextSources: [],
        allTools: false,
        sceneOnly: false,
      },
    ],
  ]);
});

it("does not expose review without the additional permissions", async () => {
  mount(
    draftUrl(10),
    permissions.filter(
      (item) =>
        !["assistant:use", "digitalEmployee.task.complete"].includes(item),
    ),
  );
  expect(await screen.findByText("Review output")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  expect(api.read.mock.calls.map((call) => call[0])).toEqual([
    "digitalEmployee.draft.get",
  ]);
});

it("keeps Runtime preview read-only", async () => {
  mount(home, permissions, true);
  await screen.findByText("Erin");
  expect(
    screen.queryByRole("button", { name: "Add digital employee" }),
  ).toBeNull();
  expect(api.write).not.toHaveBeenCalled();
});

it("requires the configured inspection interval and clears follow-up time when deselected", async () => {
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Sensing" }));
  await user.click(await screen.findByRole("checkbox", { name: "Inspection" }));
  await user.click(screen.getByRole("button", { name: "Next" }));
  const inspection = screen.getByLabelText("Inspection interval in minutes");
  await waitFor(() =>
    expect(inspection).toHaveAttribute("aria-invalid", "true"),
  );
  await user.type(inspection, "15");
  const follow = screen.getByRole("checkbox", { name: "Follow-up" });
  await user.click(follow);
  await user.type(screen.getByLabelText("Follow-up delay in minutes"), "30");
  await user.click(follow);
  await user.click(screen.getByRole("button", { name: "Save and test" }));
  await user.click(screen.getByRole("button", { name: "Save configuration" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toEqual({
    ...fields,
    id: 5,
    revision: 2,
    triggers: [...post.triggers, "interval"],
    intervalMinutes: 15,
  });
});

it("loads only job metadata on the list and does not fetch a separate assistant", async () => {
  mount(home);
  await screen.findByText("Erin");
  expect(screen.queryByRole("complementary")).toBeNull();
  expect(api.read.mock.calls.map(([name]) => name)).toEqual([
    "digitalEmployee.post.list",
  ]);
  expect(api.write).not.toHaveBeenCalled();
});

it("keeps planning and synthesis in order when filtering the lead agent", async () => {
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.run.get"
        ? {
            ...run,
            mode: "main",
            planned: agents,
            reason: "Agent team",
            goal: "Synthesize",
            review: "pending",
            steps: [
              { ...steps[0], stage: "plan", output: "Initial delegation" },
              { ...steps[1], stage: "member" },
              { ...steps[0], stage: "summary", output: "Synthesized answer" },
            ],
          }
        : previous(action, input),
  );
  const user = mount(runs + "/10");
  await user.click(await screen.findByRole("button", { name: /Analyst/ }));
  expect(screen.getByText("Initial delegation")).toBeVisible();
  expect(screen.getByText(/You can view step summaries/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Model exchange" })).toBeNull();
  expect(screen.getByText("Lead synthesis")).toBeVisible();
  expect(screen.queryByText("Member task")).toBeNull();
  await user.click(screen.getByRole("button", { name: /All steps/ }));
  expect(screen.getByText("Member task")).toBeVisible();
  expect(api.write).not.toHaveBeenCalled();
});

it("shows failed calls, uncalled members and no fabricated draft", async () => {
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.run.get"
        ? {
            ...run,
            state: "failed",
            mode: "multi",
            planned: agents,
            agents: [agents[0]],
            hasDraft: false,
            reason: "No answer",
            goal: "Check",
            steps: [{ ...steps[0], output: "", error: "unavailable" }],
          }
        : previous(action, input),
  );
  const user = mount(runs + "/10");
  expect(
    await screen.findByText("This execution produced no draft."),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: /Open draft/ })).toBeNull();
  await user.click(screen.getByRole("button", { name: /Verifier/ }));
  expect(screen.queryByText(steps[0].input)).toBeNull();
  expect(screen.getAllByText("Not called").length).toBeGreaterThan(0);
  expect(api.write).not.toHaveBeenCalled();
});

it.each([
  ["assignment_missing", "主 Agent 未给每位成员分配任务。"],
  ["assignment_duplicate", "主 Agent 重复给同一位成员分配了任务。"],
  ["assignment_unknown", "主 Agent 指定的成员或版本与岗位配置不符。"],
  ["assignment_invalid", "主 Agent 返回的分工格式有误。"],
])(
  "explains %s on the run and the failed planning step",
  async (error, message) => {
    await changeLanguage("zh-CN", false);
    const previous = api.read.getMockImplementation()!;
    api.read.mockImplementation(
      (action: string, input: Record<string, unknown>) => {
        if (action === "digitalEmployee.run.get")
          return {
            ...run,
            state: "failed",
            mode: "main",
            planned: agents,
            agents: [agents[0]],
            hasDraft: false,
            reason: "Test",
            goal: fields.goal,
            error,
            steps: [{ ...steps[0], stage: "plan", output: "", error }],
          };
        if (action === "ai.usage.list") return { items: [] };
        return previous(action, input);
      },
    );
    const user = mount(runs + "/10", [
      ...permissions,
      "ai.usage.list",
      "ai.usage.get",
    ]);
    expect(await screen.findAllByText(message)).toHaveLength(2);
    expect(screen.getByText("本步任务与输入摘要")).toBeVisible();
    expect(
      api.read.mock.calls.some(([action]) => action.startsWith("ai.usage.")),
    ).toBe(false);
    await user.click(screen.getByRole("button", { name: "模型交互" }));
    expect(
      await screen.findByText(/当前身份下没有可查看的对应请求/),
    ).toBeVisible();
    expect(api.read).toHaveBeenCalledWith(
      "ai.usage.list",
      expect.objectContaining({
        scene: "digitalEmployee.run.plan",
        runRef: "digitalEmployee:10",
      }),
      expect.any(AbortSignal),
    );
    expect(
      api.read.mock.calls.some(([action]) => action === "ai.usage.get"),
    ).toBe(false);
  },
);

it("shows a pinned earlier version and saves only editable fields at the loaded revision", async () => {
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.agent.list"
        ? { items: [{ name: "Analyst", ref: "anna@3" }, agents[1]] }
        : previous(action, input),
  );
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Agents" }));
  expect(await screen.findByText("Analyst · v2")).toBeVisible();
  expect(await screen.findByText("Analyst · v3")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Select lead agent" }));
  await user.click(screen.getByRole("button", { name: "Save and test" }));
  await user.click(screen.getByRole("button", { name: "Save configuration" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toEqual({
    ...fields,
    id: 5,
    revision: 2,
    mode: "main",
    triggers: post.triggers,
  });
});

it("runs on demand only after confirmation and does not collect a fabricated event", async () => {
  const user = mount(home);
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  const manual = await screen.findByRole("menuitem", { name: "Run on demand" });
  expect(screen.queryByRole("menuitem", { name: /event/i })).toBeNull();
  await user.click(manual);
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByRole("textbox")).toBeNull();
  expect(dialog.queryByRole("combobox")).toBeNull();
  expect(api.write).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "Run on demand" }));
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByRole("dialog", { hidden: true })).toBeNull();
  expect(document.querySelector(".workspace-tab[hidden]")).not.toBeNull();
  expect(api.write.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.run.start",
    "1.0.0",
    {
      id: 5,
      revision: 2,
      trigger: "manual",
    },
  ]);
});

it("removes only the selected revision after confirming the loss of all history", async () => {
  const user = mount(home);
  const open = async () => {
    await user.click(await screen.findByRole("button", { name: "Actions" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Remove employee" }),
    );
    return within(await screen.findByRole("dialog"));
  };
  const first = await open();
  expect(first.getByText(/permanently deletes/)).toBeVisible();
  await user.click(first.getByRole("button", { name: "Cancel" }));
  expect(api.write).not.toHaveBeenCalled();
  const second = await open();
  await user.click(second.getByRole("button", { name: "Remove employee" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.post.remove",
    "1.0.0",
    { id: 5, revision: 2 },
  ]);
  expect(await screen.findByText("No digital employees yet.")).toBeVisible();
  expect(screen.queryByText("Erin")).toBeNull();
});
it("hides deletion when the removal grant is absent", async () => {
  const user = mount(
    home,
    permissions.filter((p) => p !== "digitalEmployee.post.remove"),
  );
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  await screen.findByRole("menuitem", { name: "Edit digital employee" });
  expect(
    screen.queryByRole("menuitem", { name: "Remove employee" }),
  ).toBeNull();
});
it("binds selected events, typed query parameters and explicit denials to the chosen source", async () => {
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Sensing" }));
  const events = await screen.findByRole("checkbox", { name: "Event" });
  await user.click(events);
  await user.click(events);
  await user.click(screen.getByRole("button", { name: "Next" }));
  const picker = screen.getByLabelText("Subscribed events");
  await waitFor(() => expect(picker).toHaveAttribute("aria-invalid", "true"));
  await user.click(picker);
  await user.click(
    await screen.findByRole("option", { name: source.events[0] }),
  );
  await user.keyboard("{Escape}");
  await user.type(screen.getByLabelText("Keyword"), "sales");
  await user.type(screen.getByLabelText("Page size"), "25");
  await user.click(screen.getByRole("button", { name: "Next" }));
  const write = await screen.findByRole("combobox", { name: /Send message/ });
  expect(
    screen.getByRole("combobox", { name: /Directory query/ }),
  ).toBeDisabled();
  await user.click(write);
  await user.click(await screen.findByRole("option", { name: "Deny" }));
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.click(
    await screen.findByRole("button", { name: "Save configuration" }),
  );
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toEqual({
    ...fields,
    id: 5,
    revision: 2,
    triggers: ["manual", "event"],
    parameters: { keyword: "sales", pageSize: 25 },
    deny: [send.ref],
  });
});
it("retains assistant-configured fixed arguments when editing the job", async () => {
  const previous = api.read.getMockImplementation()!;
  const constraints = { [send.ref]: { recipients: ["team"], title: "Review" } };
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.post.get"
        ? { ...post, allow: [source.ref, send.ref], constraints }
        : previous(action, input),
  );
  const user = mount(home + "?setup=5");
  await user.click(
    await screen.findByRole("button", { name: "Limits and output" }),
  );
  const fixed = await screen.findByLabelText("Title");
  expect(fixed).toHaveValue("Review");
  expect(screen.getByText(/existing value of Recipients/)).toBeVisible();
  await user.type(fixed, " now");
  await user.click(
    await screen.findByRole("button", { name: "Save and test" }),
  );
  await user.click(
    await screen.findByRole("button", { name: "Save configuration" }),
  );
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toMatchObject({
    constraints: { [send.ref]: { title: "Review now", recipients: ["team"] } },
    allow: [source.ref, send.ref],
  });
});
it("refreshes the visible list only when the current identity receives a successful create approval", async () => {
  const client = new QueryClient();
  mount(home, permissions, false, client);
  await screen.findByText("Erin");
  const key = client
    .getQueryCache()
    .getAll()
    .find((q) => q.queryKey.includes("post.list"))!.queryKey;
  const scope = key.slice(0, key.indexOf("digitalemployees"));
  const capability = "digitalEmployee.post.create";
  act(() => {
    client.setQueryData([...scope, "approval-result", "1"], {
      status: "failed",
      capability,
    });
    client.setQueryData([...scope, "approval-result", "2"], {
      status: "succeeded",
      capability: "digitalEmployee.post.enable",
    });
    client.setQueryData(
      ["ai", "different", ...scope.slice(2), "approval-result", "3"],
      { status: "succeeded", capability },
    );
  });
  expect(api.read).toHaveBeenCalledTimes(1);
  act(() => {
    client.setQueryData([...scope, "approval-result", "4"], {
      status: "succeeded",
      capability,
    });
  });
  await waitFor(() => expect(api.read).toHaveBeenCalledTimes(2));
  expect(api.read.mock.calls[1][0]).toBe("digitalEmployee.post.list");
  expect(api.write).not.toHaveBeenCalled();
});
it("publishes explicit read and write actions without employee management tools", async () => {
  const user = mount(home + "?setup=new");
  await user.click(await screen.findByRole("button", { name: "Agents" }));
  await user.click(screen.getByRole("button", { name: "Create lead agent" }));
  await user.type(screen.getByLabelText("Lead agent name"), "Architect");
  await user.type(screen.getByLabelText("Lead agent instructions"), "Lead");
  await user.click(
    await screen.findByRole("combobox", { name: "Lead agent actions" }),
  );
  const item = await screen.findByRole("option", { name: /Directory query/ });
  expect(screen.queryByRole("option", { name: /Employee control/ })).toBeNull();
  await user.click(item);
  await user.click(await screen.findByRole("option", { name: /Send message/ }));
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("button", { name: "Preview publication" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/Directory query/)).toBeVisible();
  expect(dialog.getByText(/Send message/)).toBeVisible();
  expect(api.write).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "Publish and select" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(api.write.mock.calls[0][2]).toMatchObject({
    tools: [source.ref, send.ref],
    allTools: false,
  });
  await user.click(screen.getByRole("button", { name: "Next" }));
  await screen.findByRole("combobox", { name: "Data source" });
  expect(api.read).toHaveBeenCalledWith(
    "digitalEmployee.source.list",
    { agents: ["new@1"] },
    expect.any(AbortSignal),
  );
});
it("clears subscriptions and query conditions when changing the source and explains event-only lookups", async () => {
  const previous = api.read.getMockImplementation()!;
  const other = {
    ...source,
    ref: "employee.record@1.0.0",
    title: "Employee record",
    input: JSON.stringify({
      type: "object",
      properties: { id: { type: "integer" } },
      required: ["id"],
    }),
  };
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.source.list"
        ? { items: [source, other] }
        : previous(action, input),
  );
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Sensing" }));
  await user.type(await screen.findByLabelText("Keyword"), "Old filter");
  await user.click(screen.getByLabelText("Data source"));
  await user.click(
    await screen.findByRole("option", { name: /Employee record/ }),
  );
  await user.click(screen.getByRole("checkbox", { name: "On demand" }));
  expect(
    await screen.findByText(/The event identifies the record/),
  ).toBeVisible();
  const picker = screen.getByLabelText("Subscribed events");
  await user.click(screen.getByRole("button", { name: "Next" }));
  await waitFor(() => expect(picker).toHaveAttribute("aria-invalid", "true"));
  await user.click(picker);
  await user.click(
    await screen.findByRole("option", { name: source.events[0] }),
  );
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("button", { name: "Save and test" }));
  await user.click(screen.getByRole("button", { name: "Save configuration" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toEqual({
    ...fields,
    source: other.ref,
    allow: [other.ref],
    id: 5,
    revision: 2,
    triggers: ["event"],
  });
});
it("clears fixed parameters when revoking the final write action", async () => {
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.post.get"
        ? {
            ...post,
            allow: [source.ref, send.ref],
            constraints: { [send.ref]: { title: "Reminder" } },
          }
        : previous(action, input),
  );
  const user = mount(home + "?setup=5");
  await user.click(
    await screen.findByRole("button", { name: "Limits and output" }),
  );
  expect(await screen.findByLabelText("Title")).toHaveValue("Reminder");
  await user.click(screen.getByRole("combobox", { name: /Send message/ }));
  await user.click(await screen.findByRole("option", { name: "Deny" }));
  expect(screen.queryByLabelText("Title")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Save and test" }));
  await user.click(screen.getByRole("button", { name: "Save configuration" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write.mock.calls[0][2]).toMatchObject({
    allow: [source.ref],
    deny: [send.ref],
  });
  expect(api.write.mock.calls[0][2]).not.toHaveProperty("constraints");
});
