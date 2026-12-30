import { readFileSync } from "node:fs";
import type {
  RuntimeApplicationV2,
  RuntimeNode,
  RuntimeEventBinding,
} from "@/api/generated/runtime";
import {
  evaluate,
  validateInput,
} from "@/features/application-runtime/expression";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { ApiError } from "@/api/client/request";
import { errorText } from "@/lib/error-text";
import { chooseOption } from "@/test/choose-option";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ApprovalTemplateEditor } from "./forms";
import { blankDesign, designSchema, type Design } from "./design";

vi.mock("@/features/orchestration/graph", () => ({
  WorkflowGraph: ({
    diagram,
    onSelect,
  }: import("react").ComponentProps<
    typeof import("@/features/orchestration/graph").WorkflowGraph
  >) => (
    <div>
      {diagram.nodes.map((n) => (
        <button key={n.id} type="button" onClick={() => onSelect?.(n.id)}>
          {n.display?.title}
        </button>
      ))}
    </div>
  ),
}));
const api = vi.hoisted(() => ({
  references: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: api.permissions,
  }),
}));
vi.mock("@/lib/capabilities", () => ({
  approvalTemplateReferences: api.references,
}));

const events = ["create", "get", "update", "suggest", "refresh", "publish"];
const purchase: Design = {
  templateCode: "purchase",
  title: "Equipment",
  organizationIds: [11],
  fields: [{ key: "usage", label: "Reason", type: "text", required: true }],
  branches: ["rd", "prod"].map((id, i) => ({
    id,
    when: { organizationId: 11, departmentId: 101 + i },
    nodes: [{ selector: "direct_supervisor", mode: "single" }],
    cc: [],
  })),
};
beforeEach(async () => {
  await changeLanguage("en", false);
  api.permissions = [
    ...events.map((e) => `approval.template.${e}`),
    "assistant:use",
    "approval.template.references",
  ];
  api.references.mockReset().mockImplementation(async ({ source, ids }) => ({
    data: { items: [{ id: ids[0] ?? 11, label: source, code: "SZ" }] },
  }));
});

function setup(
  handler: ComponentRendererProps["emit"],
  props: Partial<ComponentRendererProps> = {},
) {
  const emit = vi.fn(handler);
  const client = new QueryClient();
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <ApprovalTemplateEditor
          props={{}}
          events={events}
          readOnly={false}
          emit={emit}
          {...props}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { emit, user: userEvent.setup() };
}
function editorBindings(node: RuntimeNode): RuntimeEventBinding[] {
  if (node.component?.kind === "approval-template-editor")
    return node.component.events ?? [];
  return node.layout?.children?.flatMap(editorBindings) ?? [];
}

it("maps a renamed legacy approver and CC recipients to the deployed update and publish contracts", async () => {
  const catalog = JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[];
  const page = catalog
    .find((app) => app.id === "approval")
    ?.protocol?.pages.find((p) => p.id === "approval.templates");
  if (!page) throw new Error("Missing approval editor");
  const bindings = editorBindings(page.root);
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({
          design: { ...purchase, icon: "lucide:factory" },
          revision: 1,
        });
      if (event === "update")
        options?.onResult?.({ templateCode: "purchase", revision: 2 });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  expect(await screen.findByText("factory")).toBeVisible();
  await user.click(await screen.findByRole("checkbox", { name: "Reason" }));
  await user.click(await screen.findByRole("button", { name: "Step 1" }));
  await user.type(control("Step name"), "Manager review");
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("CC recipient"), "accounts · SZ");
  await user.click(button("Save draft"));
  await screen.findByText("Draft saved · revision 2");
  await user.click(button("Publish"));
  await waitFor(() =>
    expect(emit.mock.calls.map(([event]) => event)).toContain("publish"),
  );
  for (const event of ["update", "publish"]) {
    const binding = bindings.find((b) => b.event === event);
    if (!binding?.payload || !binding.inputSchema)
      throw new Error("Missing template action schema");
    const payload = emit.mock.calls.find(([key]) => key === event)?.[1];
    const input = evaluate(binding.payload, { event: payload });
    validateInput(input, binding.inputSchema);
    expect(input).toMatchObject({
      expectedRevision: event === "update" ? 1 : 2,
      design: {
        icon: "lucide:factory",
        summaryFields: ["usage"],
        branches: [
          {
            nodes: [
              {
                selector: "direct_supervisor",
                nodeId: expect.any(String),
                name: "Manager review",
              },
            ],
            cc: [{ selector: "account", accountId: 11 }],
          },
          purchase.branches[1],
        ],
      },
    });
  }
});

it("drops removed and replaced summary controls and excludes private fields", async () => {
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({
          design: {
            ...purchase,
            fields: [
              ...purchase.fields,
              { key: "cost", type: "money", label: "Cost", required: false },
              { key: "bank", type: "bank", label: "Bank", required: false },
              { key: "proof", type: "file", label: "Proof", required: false },
            ],
            summaryFields: ["usage", "cost"],
          },
          revision: 1,
        });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  expect(await screen.findByRole("checkbox", { name: "Reason" })).toBeChecked();
  expect(screen.getByRole("checkbox", { name: "Cost" })).toBeChecked();
  expect(screen.queryByRole("checkbox", { name: "Bank" })).toBeNull();
  expect(screen.queryByRole("checkbox", { name: "Proof" })).toBeNull();
  await user.click(screen.getAllByRole("button", { name: "Remove" })[0]);
  await chooseOption(
    user,
    screen.getAllByLabelText("Field type")[0],
    "Bank account",
  );
  expect(screen.queryByRole("checkbox", { name: "Cost" })).toBeNull();
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[1]?.[1]).toMatchObject({
      design: { summaryFields: [] },
    }),
  );
});

it("keeps the named step and its criteria when switching the approver", async () => {
  const { user, emit } = setup(() => {});
  await user.click(button("Add field"));
  await user.type(control("Field name"), "Reason");
  await user.click(button("Add branch"));
  await user.click(button("Add step"));
  await user.type(control("Step name"), "HR review");
  await user.click(screen.getByRole("checkbox", { name: "Include step when" }));
  await chooseOption(user, control("Condition source"), "Reason");
  await chooseOption(user, control("Operator"), "Contains");
  await user.type(control("Value"), "travel");
  expect(screen.getByText("Reason Contains travel")).toBeVisible();
  await chooseOption(user, control("Approver type"), "Multiple members");
  expect(button("HR review")).toBeVisible();
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[0][1]).toMatchObject({
      design: {
        branches: [
          {
            nodes: [
              {
                nodeId: expect.any(String),
                name: "HR review",
                selector: "multi_account",
                condition: {
                  groups: [
                    { conditions: [{ op: "contains", values: ["travel"] }] },
                  ],
                },
              },
            ],
          },
        ],
      },
    }),
  );
});
const button = (name: string) => screen.getByRole("button", { name });
const control = (name: string) => screen.getByLabelText(name);

it("offers applicant choice alongside the eight existing approver types", async () => {
  const { user } = setup(() => {});
  await user.click(button("Add branch"));
  await user.click(button("Add step"));
  await user.click(control("Approver type"));
  const options = await screen.findAllByRole("option");
  expect(options.map((option) => option.textContent)).toEqual([
    "Direct supervisor",
    "Department manager",
    "Parent department manager",
    "Named account",
    "Chosen by applicant",
    "IAM role",
    "Multiple members",
    "Supervisor chain",
    "Department manager chain",
  ]);
});

it("saves template presentation and a named applicant choice with any or all approval", async () => {
  const { user, emit } = setup(() => {});
  await user.type(control("Template name"), "Overtime");
  await user.type(control("Template code"), "overtime");
  await user.type(control("Template group"), "Attendance");
  await user.click(button("Template icon"));
  await user.type(
    await screen.findByRole("searchbox", { name: "Search by icon name" }),
    "Alarm Clock",
  );
  await user.click(button("alarm-clock-check"));
  expect(button("Template icon")).toHaveTextContent("alarm-clock-check");
  await user.click(button("Add branch"));
  await user.click(button("Add step"));
  await user.type(control("Step name"), "Review");
  await chooseOption(user, control("Approver type"), "Chosen by applicant");
  await user.click(control("Approval mode"));
  expect(
    (await screen.findAllByRole("option")).map((o) => o.textContent),
  ).toEqual(["Any", "All"]);
  await user.click(screen.getByRole("option", { name: "All" }));
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[0]?.[1]).toMatchObject({
      design: {
        groupName: "Attendance",
        icon: "lucide:alarm-clock-check",
        branches: [
          {
            nodes: [
              {
                name: "Review",
                selector: "applicant_choice",
                mode: "all",
                nodeId: expect.any(String),
              },
            ],
          },
        ],
      },
    }),
  );
});

it("browses the library, clears the search on close and preserves the old icon until selection", async () => {
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({
          design: { ...purchase, icon: "calendar" },
          revision: 4,
        });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  expect(await screen.findByText("calendar-days")).toBeVisible();
  await user.click(button("Template icon"));
  expect(
    await screen.findByRole("button", { name: "calendar-days" }),
  ).toHaveAttribute("aria-pressed", "true");
  await user.click(button("Next"));
  expect(screen.queryByRole("button", { name: "calendar-days" })).toBeNull();
  await user.type(screen.getByRole("searchbox"), "nosuchicon");
  expect(
    screen.getByText("No matching icons. Try a different name."),
  ).toBeVisible();
  await user.keyboard("{Escape}");
  await waitFor(() => expect(button("Template icon")).toHaveFocus());
  expect(button("Template icon")).toHaveTextContent("calendar-days");
  expect(emit.mock.calls.map(([event]) => event)).toEqual(["get"]);
  await user.click(button("Template icon"));
  const search = await screen.findByRole("searchbox");
  expect(search).toHaveValue("");
  await user.type(search, "calendar");
  await user.click(button("calendar"));
  expect(button("Template icon")).toHaveTextContent(/^calendar$/);
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[1]?.[1]).toMatchObject({
      design: { icon: "lucide:calendar" },
    }),
  );
});

it("only accepts local library icons and disables the picker in read-only mode", () => {
  setup(() => {}, { readOnly: true });
  expect(button("Template icon")).toBeDisabled();
  for (const icon of [
    "lucide:unknown-icon",
    "https://example.com/logo.svg",
    "constructor",
  ])
    expect(designSchema.safeParse({ ...purchase, icon }).success).toBe(false);
});

it("selects a unique search result with Enter without submitting the template", async () => {
  await changeLanguage("zh-CN", false);
  const { user, emit } = setup(() => {});
  const trigger = button("模板图标");
  expect(trigger).toHaveAccessibleDescription("Lucide 图标库");
  await user.click(trigger);
  const search = await screen.findByRole("searchbox", {
    name: "按图标英文名搜索",
  });
  await user.type(search, "shopping basket{Enter}");
  expect(trigger).toHaveAccessibleDescription("shopping-basket");
  expect(emit).not.toHaveBeenCalled();
});

it("clears a saved department restriction only on the selected branch", async () => {
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({ design: purchase, revision: 4 });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  await user.click(
    await screen.findByRole("button", {
      name: /Remove department restriction/,
    }),
  );
  expect(screen.queryByText(/Remove department restriction/)).toBeNull();
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[1]?.[1]).toMatchObject({
      design: {
        branches: [
          { when: { organizationId: 11, departmentId: 0 } },
          purchase.branches[1],
        ],
      },
    }),
  );
});

it("publishes a saved supervisor chain with its depth, sequence and name", async () => {
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({ design: purchase, revision: 4 });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  await user.click(await screen.findByRole("button", { name: "Step 1" }));
  await user.type(control("Step name"), "Management");
  await chooseOption(user, control("Approver type"), "Supervisor chain");
  expect(screen.getByText(/Approval starts with/)).toBeVisible();
  expect(screen.queryByText(/Execution is not connected/)).toBeNull();
  expect(control("Levels")).toHaveValue(2);
  await user.clear(control("Levels"));
  await user.click(button("Publish"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "positive whole number",
  );
  expect(emit.mock.calls.map(([key]) => key)).toEqual(["get"]);
  await user.type(control("Levels"), "3");
  await user.click(button("Publish"));
  await waitFor(() => expect(emit.mock.calls[1]?.[0]).toBe("publish"));
  expect(emit.mock.calls[1][1]).toMatchObject({
    expectedRevision: 4,
    design: {
      branches: [
        {
          nodes: [
            {
              name: "Management",
              selector: "supervisor_chain",
              levels: 3,
              mode: "sequential",
            },
          ],
        },
        purchase.branches[1],
      ],
    },
  });
});

it("identifies all missing publication inputs and updates the list while editing", async () => {
  const { user, emit } = setup(() => {});
  await user.click(button("Publish"));
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent("Enter a template name.");
  expect(alert).toHaveTextContent("Enter a template code.");
  expect(alert).toHaveTextContent("Select an organization before publishing.");
  expect(alert).toHaveTextContent("Add at least one form field.");
  expect(alert).toHaveTextContent("Add at least one approval path.");
  await user.type(control("Template name"), "Equipment");
  expect(alert).not.toHaveTextContent("Enter a template name.");
  expect(emit).not.toHaveBeenCalled();
});

it("allows draft saving without an organization and submits the corrected design on publish", async () => {
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({
          design: { ...purchase, organizationIds: [] },
          revision: 1,
        });
      if (event === "update")
        options?.onResult?.({ templateCode: "purchase", revision: 2 });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  await user.click(button("Save draft"));
  await screen.findByText("Draft saved · revision 2");
  await user.click(button("Publish"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Select an organization before publishing.",
  );
  expect(emit.mock.calls.map(([event]) => event)).toEqual([
    "get",
    "update",
    "refresh",
  ]);
  await act(async () => {
    await i18n.changeLanguage("zh-CN");
  });
  expect(screen.getByRole("alert")).toHaveTextContent("发布前请选择适用组织。");
  await chooseOption(user, control("适用组织"), "organizations · SZ");
  expect(screen.queryByRole("alert")).toBeNull();
  await user.click(button("发布"));
  await waitFor(() => expect(emit.mock.calls[3]?.[0]).toBe("publish"));
  expect(emit.mock.calls[3][1]).toMatchObject({
    design: purchase,
    expectedRevision: 2,
  });
});

it("publishes directly after building paths first, retaining field identifiers across reordering", async () => {
  const { user, emit } = setup((event, _, options) => {
    if (event === "publish")
      options?.onResult?.({ version: 1, targets: [{ status: "active" }] });
  });
  await user.click(button("Add branch"));
  await user.click(button("Add step"));
  await user.click(button("Add field"));
  await user.type(control("Field name"), "Reason");
  await user.click(button("Add field"));
  await chooseOption(user, screen.getAllByLabelText("Field type")[1], "Table");
  await user.click(button("Add column"));
  await user.type(screen.getAllByLabelText("Field name")[1], "Lines");
  await user.type(screen.getAllByLabelText("Field name")[2], "Quantity");
  await user.type(control("Template name"), "Purchase");
  await user.type(control("Template code"), "purchase");
  await chooseOption(user, control("Organization"), "organizations · SZ");
  await user.type(control("Describe your requirements"), "adjust");
  await user.click(button("Generate suggestion"));
  const previous = (emit.mock.calls[0][1] as { design: Design }).design.fields;
  await user.click(screen.getAllByRole("button", { name: "Move up" })[1]);
  await user.click(button("Publish"));
  expect(await screen.findByText("Version 1 is live")).toBeVisible();
  expect(emit.mock.calls.map((call) => call[0])).toEqual([
    "suggest",
    "publish",
  ]);
  expect(emit.mock.calls[1][1]).toMatchObject({
    requestId: expect.any(String),
    design: {
      fields: [previous[1], previous[0]],
      title: "Purchase",
      branches: [
        { nodes: [{ selector: "direct_supervisor", mode: "single" }] },
      ],
    },
  });
  expect(emit.mock.calls[1][1]).not.toHaveProperty("expectedRevision");
});

it("saves, reloads the revision and updates without enabling unbound publication", async () => {
  const { user, emit } = setup(
    (event, _, o) => {
      if (event === "get") o?.onResult?.({ design: purchase, revision: 2 });
      if (event === "create" || event === "update")
        o?.onResult?.({
          templateCode: "purchase",
          revision: event === "create" ? 1 : 3,
        });
    },
    {
      events: events.filter((e) => e !== "publish"),
      data: { items: [{ title: "Equipment", templateCode: "purchase" }] },
    },
  );
  expect(button("Publish")).toBeDisabled();
  await user.type(control("Template name"), "Equipment");
  await user.type(control("Template code"), "purchase");
  await user.click(button("Save draft"));
  await user.click(await screen.findByRole("button", { name: "New template" }));
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  expect(control("Field name")).toHaveValue("Reason");
  expect(control("Template code")).toHaveAttribute("readonly");
  await user.type(control("Template name"), " order");
  await user.click(button("Save draft"));
  expect(await screen.findByText("Draft saved · revision 3")).toBeVisible();
  expect(emit.mock.calls.map((call) => call[0])).toEqual([
    "create",
    "refresh",
    "get",
    "update",
    "refresh",
  ]);
  expect(emit.mock.calls[3][1]).toMatchObject({
    expectedRevision: 2,
    requestId: expect.any(String),
    design: { ...purchase, title: "Equipment order" },
  });
});

it("applies a whole suggestion locally, then changes only the selected branch", async () => {
  const { user, emit } = setup((event, payload, o) => {
    if (event === "suggest")
      o?.onResult?.({
        design: (payload as { branchId: string }).branchId
          ? {
              ...purchase,
              title: "Ignored",
              fields: [],
              branches: purchase.branches.map((b) => ({ ...b, nodes: [] })),
            }
          : purchase,
      });
  });
  await user.type(control("Describe your requirements"), "buy laptops");
  await user.click(button("Generate suggestion"));
  expect(control("Template name")).toHaveValue("");
  await user.click(button("Apply suggestion"));
  await chooseOption(user, control("Suggestion scope"), "Branch 1");
  await user.click(button("Generate suggestion"));
  await user.click(button("Apply suggestion"));
  expect(emit.mock.calls.map((call) => call[0])).toEqual([
    "suggest",
    "suggest",
  ]);
  expect(emit.mock.calls[0][1]).toEqual({
    sourceText: "buy laptops",
    locale: "en",
    design: blankDesign(),
    branchId: "",
  });
  expect(emit.mock.calls[1][1]).toMatchObject({ branchId: "rd" });
  await user.click(button("Publish"));
  await waitFor(() =>
    expect(emit.mock.calls[2][1]).toMatchObject({
      design: {
        ...purchase,
        branches: [
          { ...purchase.branches[0], nodes: [] },
          purchase.branches[1],
        ],
      },
    }),
  );
});

it("rejects late suggestions and keeps manual drafts available after AI timeout", async () => {
  let finish: () => void = () => {};
  const { user, emit } = setup((event, _, o) => {
    if (event === "suggest")
      return new Promise<void>((resolve) => {
        finish = () => {
          o?.onResult?.({ design: purchase });
          resolve();
        };
      });
  });
  await user.type(control("Describe your requirements"), "purchase");
  await user.click(button("Generate suggestion"));
  await user.type(control("Template name"), "Manual");
  await act(async () => finish());
  expect(
    screen.getByText("Your edits changed. Generate a new suggestion."),
  ).toBeVisible();
  expect(screen.queryByRole("button", { name: "Apply suggestion" })).toBeNull();
  emit.mockImplementationOnce((_, __, o) => o?.onError?.("timeout"));
  await user.click(button("Generate suggestion"));
  expect(
    screen.getByText("Generation failed. You can keep editing manually."),
  ).toBeVisible();
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[2][1]).toMatchObject({
      design: { title: "Manual" },
    }),
  );
});

async function publishWithTarget(
  locale: string,
  target: Record<string, unknown>,
) {
  await changeLanguage(locale, false);
  const { user } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({ design: purchase, revision: 1 });
      if (event === "publish")
        options?.onResult?.({
          templateCode: purchase.templateCode,
          revision: 2,
          version: 1,
          targets: [{ organizationId: 11, ...target }],
        });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(
    user,
    control(i18n.t("approval:drafts")),
    "Equipment · purchase",
  );
  await user.click(button(i18n.t("approval:publish")));
}

it.each([
  ["en", "channelInactive", /installed, enabled, and compatible/],
  ["zh-CN", "channelInactive", /已安装、已启用且版本兼容/],
  ["en", "wecom.corpId", /CorpID.+publish/],
  ["zh-CN", "wecom.corpId", /CorpID.+发布配置/],
  ["en", "wecom.agentId", /AgentId.+publish/],
  ["zh-CN", "wecom.agentId", /AgentId.+发布配置/],
  ["en", "wecom.secret", /Secret.+publish/],
  ["zh-CN", "wecom.secret", /Secret.+发布配置/],
  ["en", "configuration", /review the published connection settings/],
  ["zh-CN", "configuration", /已发布的连接配置/],
] as const)(
  "shows the localized %s publication failure for %s",
  async (locale, reason, message) => {
    await publishWithTarget(locale, { status: "failed", reason });
    expect(await screen.findByText(message)).toBeVisible();
    expect(screen.queryByText(/errcode/)).toBeNull();
    expect(screen.getByText(i18n.t("approval:failed"))).toBeVisible();
    expect(button(i18n.t("approval:publish"))).toBeEnabled();
  },
);

it.each([
  ["zh-CN", "getToken", 60020, "rejected", /获取访问令牌.+出口 IP.+可信 IP/],
  [
    "en",
    "createTemplate",
    301088,
    "rejected",
    /create the approval template.+authorized apps.+approval data/,
  ],
  [
    "zh-CN",
    "getTemplate",
    301055,
    "unavailable",
    /回读审批模板.+可调用接口的应用.+审批数据权限/,
  ],
  [
    "zh-CN",
    "createTemplate",
    301086,
    "rejected",
    /创建审批模板.+同名审批模板.+字段类型和控件参数/,
  ],
  [
    "en",
    "createTemplate",
    301086,
    "rejected",
    /create the approval template.+already exists.+field types and control settings/,
  ],
  [
    "zh-CN",
    "updateTemplate",
    301086,
    "rejected",
    /更新审批模板.+模板名称、字段类型和控件参数/,
  ],
  [
    "en",
    "updateTemplate",
    301086,
    "rejected",
    /update the approval template.+template name, field types, and control settings/,
  ],
  [
    "zh-CN",
    "updateTemplate",
    301115,
    "rejected",
    /更新审批模板.+自定义打印格式.+不支持通过接口更新/,
  ],
  [
    "en",
    "updateTemplate",
    301115,
    "rejected",
    /update the approval template.+does not allow API updates.+custom print layout/,
  ],
  [
    "en",
    "createTemplate",
    301087,
    "rejected",
    /create the approval template.+template limit/,
  ],
  [
    "en",
    "getToken",
    40013,
    "credentials",
    /access token.+Invalid WeCom credentials/,
  ],
  [
    "zh-CN",
    "createTemplate",
    45009,
    "rate_limited",
    /创建审批模板.+请求过于频繁/,
  ],
  [
    "en",
    "createTemplate",
    -1,
    "rejected",
    /create the approval template.+look up this error code/,
  ],
] as const)(
  "shows %s guidance for %s errcode %i without exposing the upstream response",
  async (locale, stage, code, reason, message) => {
    await publishWithTarget(locale, {
      status: "failed",
      reason,
      channelError: { stage, code, errmsg: "private-upstream-text" },
    });
    expect(await screen.findByText(message)).toHaveTextContent(
      `errcode ${code}`,
    );
    expect(screen.queryByText(/private-upstream-text/)).toBeNull();
    expect(button(i18n.t("approval:publish"))).toBeEnabled();
  },
);

it("keeps publishing blocked when WeCom returns an unfamiliar readback code", async () => {
  await publishWithTarget("zh-CN", {
    status: "unknown",
    reason: "unknown",
    channelError: { stage: "getTemplate", code: 777777 },
  });
  expect(
    await screen.findByText(/回读审批模板.+errcode 777777.+查询该错误码/),
  ).toBeVisible();
  expect(screen.getByText(i18n.t("approval:unknown"))).toBeVisible();
  expect(button("发布")).toBeDisabled();
});

it("retains content on rejection and blocks another publish after an unknown receipt", async () => {
  const { user, emit } = setup(
    (event, _, o) => {
      if (event === "get") o?.onResult?.({ design: purchase, revision: 1 });
      if (event === "publish")
        o?.onResult?.({ targets: [{ status: "failed" }] });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  emit.mockClear();
  await user.clear(control("Template name"));
  await user.type(control("Template name"), "Equipment");
  await user.click(button("Publish"));
  expect(
    await screen.findByText("Publishing failed. Your edits are intact."),
  ).toBeVisible();
  expect(control("Template name")).toHaveValue("Equipment");
  emit.mockImplementationOnce((_, __, o) =>
    o?.onResult?.({ targets: [{ status: "unknown" }] }),
  );
  await user.click(button("Publish"));
  expect(
    await screen.findByText(
      "Publication status unknown. Do not publish again.",
    ),
  ).toBeVisible();
  expect(button("Publish")).toBeDisabled();
  expect(emit.mock.calls[1][1]).toEqual(emit.mock.calls[0][1]);
});

it("does not query or expose AI actions during preview", async () => {
  const { user, emit } = setup(() => {}, { readOnly: true });
  expect(button("Publish")).toBeDisabled();
  expect(
    screen.queryByRole("button", { name: "Generate suggestion" }),
  ).toBeNull();
  await user.click(control("Organization"));
  expect(api.references).not.toHaveBeenCalled();
  expect(emit).not.toHaveBeenCalled();
});

it("shows authorized department ancestors during search and saves only the selected department", async () => {
  const items = [
    { id: 33, label: "Sales East", code: "E01", parentId: 22 },
    { id: 11, label: "HQ", code: "HQ" },
    { id: 22, label: "Sales", code: "SA", parentId: 11 },
    { id: 44, label: "Ops", code: "OPS" },
  ];
  api.references.mockImplementation(async ({ ids }) => ({
    data: { items: items.filter((d) => !ids.length || ids.includes(d.id)) },
  }));
  const { user, emit } = setup(() => {});
  await user.click(button("Add branch"));
  await user.click(
    screen.getByRole("checkbox", { name: "Use this branch when" }),
  );
  await chooseOption(user, control("Condition source"), "Request department");
  await user.click(button("Add selection"));
  await user.click(control("Request department"));
  const leaf = await screen.findByRole("treeitem", {
    name: "Sales East · E01",
  });
  expect(leaf).toHaveAttribute("aria-level", "3");
  await user.click(button("Collapse Sales"));
  expect(
    screen.queryByRole("treeitem", { name: "Sales East · E01" }),
  ).toBeNull();
  await user.type(control("Search by department name or code"), "e01");
  expect(screen.getByRole("treeitem", { name: "HQ · HQ" })).toBeVisible();
  expect(screen.queryByRole("treeitem", { name: "Ops · OPS" })).toBeNull();
  await user.keyboard("{ArrowDown}{ArrowRight}{ArrowRight}{Enter}");
  expect(control("Request department")).toHaveTextContent("Sales East");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[0][1]).toMatchObject({
      design: {
        branches: [
          {
            when: { departmentId: 0 },
            condition: {
              groups: [{ conditions: [{ source: "department", ids: [33] }] }],
            },
          },
        ],
      },
    }),
  );
});

it("keeps CC recipients scoped to each branch outside the workflow and node selector", async () => {
  const { user } = setup(() => {});
  await user.click(button("Add branch"));
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("CC recipient"), "accounts · SZ");
  expect(screen.queryByRole("button", { name: "CC recipient" })).toBeNull();
  expect(control("Selected node")).toHaveTextContent("Applicant");
  await user.click(button("Add branch"));
  expect(screen.queryByLabelText("CC recipient")).toBeNull();
  await user.click(button("Branch 1"));
  expect(await screen.findByLabelText("CC recipient")).toHaveValue(
    "accounts · SZ",
  );
  expect(
    screen.queryByRole("button", { name: "Clear CC recipient" }),
  ).toBeNull();
  await user.click(button("Remove CC recipient"));
  expect(screen.queryByLabelText("CC recipient")).toBeNull();
});

it("searches authorized references and submits stable IDs, never typed text", async () => {
  const { user, emit } = setup(() => {});
  await user.click(button("Add branch"));
  expect(screen.queryByLabelText("Applicant department")).toBeNull();
  await user.type(control("Organization"), "SZ");
  await waitFor(() =>
    expect(api.references).toHaveBeenCalledWith(
      { source: "organizations", purpose: "design", search: "SZ", ids: [] },
      expect.any(AbortSignal),
    ),
  );
  await user.click(
    await screen.findByRole("option", { name: "organizations · SZ" }),
  );
  await user.click(button("Add step"));
  await chooseOption(user, control("Approver type"), "IAM role");
  await chooseOption(user, control("Role"), "roles · SZ");
  await chooseOption(user, control("Approval mode"), "All");
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("CC recipient"), "accounts · SZ");
  expect(screen.queryByRole("button", { name: "CC recipient" })).toBeNull();
  expect(control("Approval mode")).toHaveTextContent("All");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[0][1]).toMatchObject({
      design: {
        organizationIds: [11],
        branches: [
          {
            when: { organizationId: 11, departmentId: 0 },
            nodes: [
              {
                selector: "iam_role",
                roleId: 11,
                mode: "all",
                scope: "applicant_organization",
              },
            ],
            cc: [{ selector: "account", accountId: 11 }],
          },
        ],
      },
    }),
  );
});

it("requires AI and directory permissions independently of draft access", async () => {
  api.permissions = ["approval.template.create"];
  const { user } = setup(() => {});
  expect(button("Save draft")).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: "Generate suggestion" }),
  ).toBeNull();
  await user.click(control("Organization"));
  expect(api.references).not.toHaveBeenCalled();
});

it("localizes mapped controls and their validation errors with the field path", async () => {
  for (const language of ["en", "zh-CN"] as const) {
    await changeLanguage(language, false);
    for (const type of ["formula", "phone", "punch", "shift"])
      expect(i18n.t(`approval:control.wecom.${type}`)).toContain(
        language === "en" ? "WeCom" : "企微",
      );
    for (const reason of [
      "approvalPhone",
      "approvalPunch",
      "approvalShift",
      "approvalFormula",
      "approvalFormulaZero",
      "approvalFormulaLimit",
    ]) {
      const field = "values.lines[1].number";
      const message = errorText(
        new ApiError("invalid", 400, { reason, field }),
        i18n.t,
      );
      expect(message).toContain(field);
      expect(message).toMatch(language === "en" ? /[A-Z]/ : /[\u4e00-\u9fff]/);
    }
  }
});

it("inserts same-level numeric field keys into formulas and allows structured corrections in table columns", async () => {
  const fields = [
    { key: "gross", label: "Gross amount", type: "money", required: true },
    {
      key: "lines",
      label: "Details",
      type: "table",
      required: false,
      children: [
        { key: "count", label: "Count", type: "number", required: true },
        { key: "price", label: "Price", type: "money", required: true },
        {
          key: "subtotal",
          label: "Subtotal",
          type: "formula",
          required: false,
        },
        { key: "phone", label: "Contact", type: "phone", required: false },
      ],
    },
  ];
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({ design: { ...purchase, fields }, revision: 1 });
    },
    { data: { items: [{ title: "Equipment", templateCode: "purchase" }] } },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  expect(
    await screen.findByText(/WeCom displays the phone number/),
  ).toBeVisible();
  await user.click(
    screen.getAllByRole("button", { name: "Field settings" })[4],
  );
  for (const name of ["Gross amount", "Subtotal", "Contact"])
    expect(screen.queryByRole("button", { name })).toBeNull();
  await user.click(button("Count"));
  await user.keyboard(" * ");
  await user.click(button("Price"));
  expect(control("Formula expression")).toHaveValue("[count] * [price]");
  expect(screen.getByText("Count * Price")).toBeVisible();
  for (const name of ["Punch correction", "Shift change"]) {
    await user.click(button("Add column"));
    await chooseOption(
      user,
      screen.getAllByLabelText("Field type").at(-1)!,
      name,
    );
  }
  expect(screen.getByText(/does not update the time clock/)).toBeVisible();
  expect(screen.getByText(/does not update the shift schedule/)).toBeVisible();
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "update")?.[1],
    ).toHaveProperty("design.fields.1.children", [
      fields[1].children![0],
      fields[1].children![1],
      expect.objectContaining({
        type: "formula",
        expression: "[count] * [price]",
      }),
      fields[1].children![3],
      expect.objectContaining({ type: "punch" }),
      expect.objectContaining({ type: "shift" }),
    ]),
  );
});

it("shows the simulated result for the current sample and never sends a formula value", async () => {
  api.permissions.push("approval.template.simulate");
  const fields = [
    { key: "n", label: "Count", type: "number", required: true },
    {
      key: "total",
      label: "Calculated amount",
      type: "formula",
      expression: "[n]*2",
      required: false,
    },
  ];
  const { user, emit } = setup(
    (event, _, options) => {
      if (event === "get")
        options?.onResult?.({ design: { ...purchase, fields }, revision: 1 });
      if (event === "simulate")
        options?.onResult?.({
          branchId: "rd",
          indices: [0],
          requiredKeys: [],
          missing: [],
          computedValues: { total: "8" },
        });
    },
    {
      events: [...events, "simulate"],
      data: { items: [{ title: "Equipment", templateCode: "purchase" }] },
    },
  );
  await chooseOption(user, control("Template drafts"), "Equipment · purchase");
  await user.click(
    await screen.findByRole("button", { name: "Simulate route" }),
  );
  await chooseOption(user, control("Applicant"), "accounts · SZ");
  await user.click(control("Applicant department"));
  await user.click(
    await screen.findByRole("treeitem", { name: "departments · SZ" }),
  );
  const count = screen.getByRole("spinbutton", { name: "Count" });
  await user.type(count, "4");
  await user.click(button("Run simulation"));
  expect(await screen.findByDisplayValue("8")).toHaveAttribute("readonly");
  await user.type(count, "2");
  expect(
    screen.getByRole("textbox", { name: "Calculated amount" }),
  ).toHaveValue("");
  await user.click(button("Run simulation"));
  expect(
    emit.mock.calls.filter(([event]) => event === "simulate").at(-1)?.[1],
  ).toHaveProperty("values", { n: 42 });
  await chooseOption(
    user,
    screen.getAllByLabelText("Field type")[0],
    "Formula",
  );
  await user.type(control("Formula expression"), "3 + 4");
  await user.click(button("Run simulation"));
  expect(
    emit.mock.calls.filter(([event]) => event === "simulate").at(-1)?.[1],
  ).toHaveProperty("values", {});
});

it("keeps choice settings, members and sequential approvers in the same draft", async () => {
  const { user, emit } = setup(() => {});
  await user.click(button("Single choice"));
  await user.click(button("Add option"));
  await user.type(control("Option name"), "Air");
  await user.click(button("Control library"));
  await user.click(button("Member"));
  await user.click(button("Add branch"));
  await user.click(button("Add step"));
  await chooseOption(user, control("Approver type"), "Multiple members");
  await user.click(button("Add member"));
  await chooseOption(user, control("Approval mode"), "Sequential");
  await user.click(button("Add CC recipient"));
  await user.click(await screen.findByRole("button", { name: "Step 1" }));
  expect(control("Approval mode")).toHaveTextContent("Sequential");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls[0][1]).toMatchObject({
      design: {
        fields: [
          {
            type: "single",
            options: [{ label: "Air", key: expect.any(String) }],
          },
          { type: "member" },
        ],
        branches: [
          {
            nodes: [
              {
                selector: "multi_account",
                mode: "sequential",
                members: [{ accountId: 0 }],
              },
            ],
          },
        ],
      },
    }),
  );
});
