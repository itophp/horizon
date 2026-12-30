import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  render,
  screen,
  waitFor,
  within,
  fireEvent,
} from "@testing-library/react";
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
  (app) => app.id === "digitalemployees" && app.version === "1.1.0",
)!.protocol!;
const aiva = { name: "Aiva", ref: "aiva@1" };
const agents = [
  { name: "Analyst", ref: "anna@2" },
  { name: "Verifier", ref: "vera@1" },
];
const fields = {
  name: "Erin",
  role: "Reviewer",
  scope: "Synthetic only",
  goal: "Check inventory",
  criteria: "Verified facts",
  limits: "Draft only",
  source: "mail",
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
    "run.start",
    "run.get",
    "run.list",
    "agent.list",
    "aiva.ask",
    "draft.get",
    "draft.review",
    "task.complete",
  ].map((item) => "digitalEmployee." + item),
  "assistant:use",
  "ai.config.read",
  "ai.config.agent.publish",
];
let accepted = false;
let published = false;
beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en", false);
  accepted = false;
  published = false;
  api.read.mockImplementation(
    async (action: string, input: Record<string, unknown>) => {
      switch (action) {
        case "digitalEmployee.agent.list":
          return {
            aiva,
            items: published
              ? [...agents, { ref: "new@1", name: "Architect" }]
              : agents,
          };
        case "digitalEmployee.post.list":
          return { items: [{ ...post, agents }], total: 1 };
        case "digitalEmployee.post.get":
          return post;
        case "digitalEmployee.aiva.ask":
          return {
            agent: aiva,
            answer: "A proposal, not saved.",
            suggestion: fields,
          };
        case "digitalEmployee.run.list":
          return { items: [run], total: 1 };
        case "digitalEmployee.run.get":
          return {
            ...run,
            planned: agents,
            mode: "multi",
            reason: "Triggered by synthetic observation",
            goal: fields.goal,
            steps,
            review: "pending",
          };
        case "digitalEmployee.draft.get":
          return {
            id: input.id,
            content: "Trial output",
            review: accepted ? "approved" : "pending",
            createdAt,
          };
        case "ai.config.read":
          return published
            ? {
                revision: 2,
                agents: [
                  {
                    id: "new",
                    name: "Architect",
                    version: 1,
                    instruction: "Lead",
                  },
                ],
              }
            : { revision: 1, agents: [] };
        default:
          throw new Error(action);
      }
    },
  );
  api.write.mockImplementation(async (action: string) => {
    if (action === "digitalEmployee.draft.review") accepted = true;
    if (action === "ai.config.agent.publish") published = true;
    return {
      status: "succeeded",
      data:
        action === "ai.config.agent.publish"
          ? { revision: 2 }
          : { id: action === "digitalEmployee.run.start" ? 10 : 5 },
    };
  });
});
function mount(path: string, allow = permissions, readOnly = false) {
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

  const client = new QueryClient({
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

it("shows only metadata and follows a real step link, with scoped Aiva and separate output review", async () => {
  const user = mount(runs);
  expect(await screen.findByText("Erin")).toBeVisible();
  expect(screen.queryByText(steps[0].input)).toBeNull();
  await user.click(screen.getByRole("link", { name: /Analyst/ }));
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByText(steps[1].input)).toBeNull();
  await user.click(
    await screen.findByRole("button", { name: /Explain the selected agent/ }),
  );
  await screen.findByText("A proposal, not saved.");
  expect(api.read).toHaveBeenCalledWith(
    "digitalEmployee.aiva.ask",
    expect.objectContaining({ runId: 10, agentRef: "anna@2" }),
  );
  await user.click(screen.getByRole("button", { name: /All steps/ }));
  expect(await screen.findByText(steps[1].input)).toBeVisible();
  await user.click(screen.getByRole("link", { name: /Open draft/ }));
  expect(await screen.findByText("Trial output")).toBeVisible();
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

it("applies an Aiva proposal only after confirmation, reorders pinned versions, then saves before test", async () => {
  const user = mount(home);
  await user.click(
    await screen.findByRole("button", { name: "Draft a digital employee" }),
  );
  await screen.findByText("A proposal, not saved.");
  expect(screen.queryByRole("textbox", { name: "Employee name" })).toBeNull();
  await user.click(
    screen.getByRole("button", { name: "Apply to editable draft" }),
  );
  expect(
    await screen.findByRole("textbox", { name: "Employee name" }),
  ).toHaveValue("Erin");
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.click(
    await screen.findByRole("button", { name: "Move agent 2 up" }),
  );
  await user.click(screen.getByRole("button", { name: "Next" }));
  await user.click(await screen.findByRole("checkbox", { name: "Event" }));
  await user.click(screen.getByRole("button", { name: "Next" }));
  await screen.findByRole("textbox", { name: "Limits" });
  await user.click(screen.getByRole("button", { name: "Next" }));
  expect(api.write).not.toHaveBeenCalled();
  await user.click(
    await screen.findByRole("button", {
      name: "Save and choose a test sample",
    }),
  );
  const dialog = await screen.findByRole("dialog");
  expect(api.write.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.post.save",
    "1.0.0",
    { ...fields, agents: ["vera@1", "anna@2"], triggers: ["event"] },
  ]);
  await user.click(within(dialog).getByRole("combobox"));
  await user.click(await screen.findByRole("option", { name: /H01/ }));
  await user.click(within(dialog).getByRole("button", { name: "Test" }));
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByRole("dialog", { hidden: true })).toBeNull();
  expect(document.querySelector(".workspace-tab[hidden]")).not.toBeNull();
  expect(api.write.mock.calls[1].slice(0, 3)).toEqual([
    "digitalEmployee.run.start",
    "1.0.0",
    { id: 5, revision: 2, trigger: "test", sample: "H01" },
  ]);
});

it("prefers Aiva's existing lead and retains the optional instructions for explicit creation", async () => {
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (action: string, input: Record<string, unknown>) =>
      action === "digitalEmployee.aiva.ask"
        ? {
            agent: aiva,
            answer: "Use this team",
            suggestion: {
              ...fields,
              mode: "main",
              instruction: "Optional lead draft",
            },
          }
        : previous(action, input),
  );
  const user = mount(home + "?setup=new");
  await user.click(
    await screen.findByRole("button", { name: /Suggest available agents/ }),
  );
  await user.click(
    await screen.findByRole("button", { name: "Apply to editable draft" }),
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
  ).toHaveValue("Optional lead draft");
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

it("does not expose review or Aiva without the additional permissions", async () => {
  mount(
    draftUrl(10),
    permissions.filter(
      (item) =>
        !["assistant:use", "digitalEmployee.task.complete"].includes(item),
    ),
  );
  expect(await screen.findByText("Trial output")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Ask Aiva" })).toBeNull();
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
  expect(screen.queryByRole("button", { name: "Ask Aiva" })).toBeNull();
  expect(api.write).not.toHaveBeenCalled();
});

it("requires the configured inspection interval and clears follow-up time when deselected", async () => {
  const user = mount(home + "?setup=5");
  await user.click(await screen.findByRole("button", { name: "Sensing" }));
  await user.click(screen.getByRole("checkbox", { name: "Inspection" }));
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

it("preserves Aiva's suggestion when the panel is folded and does not resubmit", async () => {
  const user = mount(home);
  await user.click(
    await screen.findByRole("button", { name: "Draft a digital employee" }),
  );
  const answer = await screen.findByText("A proposal, not saved.");
  await user.click(screen.getByRole("button", { name: "Collapse Aiva" }));
  expect(answer).not.toBeVisible();
  await user.click(screen.getByRole("button", { name: "Open Aiva" }));
  expect(answer).toBeVisible();
  expect(
    api.read.mock.calls.filter(
      (call) => call[0] === "digitalEmployee.aiva.ask",
    ),
  ).toHaveLength(1);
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
        ? { aiva, items: [{ name: "Analyst", ref: "anna@3" }, agents[1]] }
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

it("delivers a synthetic observation only with a selected sample, key, object, and timestamp", async () => {
  const user = mount(home);
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Submit synthetic event" }),
  );
  const dialog = within(await screen.findByRole("dialog"));
  const submit = dialog.getByRole("button", { name: "Submit synthetic event" });
  expect(submit).toBeDisabled();
  await user.click(dialog.getByRole("combobox"));
  await user.click(await screen.findByRole("option", { name: /H02/ }));
  await user.click(submit);
  expect(api.write).not.toHaveBeenCalled();
  await user.type(dialog.getByLabelText("Unique event key"), "evt-1");
  await user.type(dialog.getByLabelText("Synthetic object reference"), "obj");
  const observedAt = "2026-12-29T12:00";
  fireEvent.change(dialog.getByLabelText("Observation time (local)"), {
    target: { value: observedAt },
  });
  await user.click(submit);
  expect(await screen.findByText(steps[0].input)).toBeVisible();
  expect(screen.queryByRole("dialog", { hidden: true })).toBeNull();
  expect(document.querySelector(".workspace-tab[hidden]")).not.toBeNull();
  expect(api.write.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.run.start",
    "1.0.0",
    {
      id: 5,
      revision: 2,
      trigger: "event",
      sample: "H02",
      eventKey: "evt-1",
      objectRef: "obj",
      observedAt: new Date(observedAt).toISOString(),
    },
  ]);
});
