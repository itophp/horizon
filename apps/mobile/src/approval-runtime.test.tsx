import { readFileSync } from "node:fs";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, onTestFinished, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createMemoryRouter, RouterProvider } from "react-router";
import { I18nextProvider } from "react-i18next";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { ThemeProvider } from "@/app/providers/theme";
import { ApprovalLayout } from "./layout";
import "./i18n";
import en from "./locales/en.json";

const session = {
  tenantId: "test",
  account: { id: 1, username: "member" },
  permissions: [] as string[],
};
const api = vi.hoisted(() => ({ read: vi.fn(), execute: vi.fn() }));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => session,
  useAuth: () => ({ profile: session }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.execute,
  runtimeApplication: async () => definition,
}));
const definitions = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const definition = definitions.find((app) => app.id === "approval")!;
const navigation = runtimeNavigationFixture([definition]);
const request = {
  id: "request-42",
  instanceId: "request-42",
  version: 2,
  title: "Travel",
  templateCode: "travel",
  groupName: "Office",
  applicantId: 14,
  applicantName: "Jamie",
  applicantCode: "jamie",
  externalNo: "",
  submittedAt: "2026-10-02T08:00:00Z",
  submissionStatus: "accepted",
  businessStatus: "pending",
  myStatus: "approved",
  syncStatus: "synced",
  firstSeenAt: "2026-10-02T08:02:00Z",
  processedAt: "2026-10-02T08:04:00Z",
  summary: [{ label: "City", value: "Paris" }],
};
beforeEach(async () => {
  session.permissions = [];
  await changeLanguage("en", false);
  api.read
    .mockReset()
    .mockImplementation(async (name: string, input: { box?: string }) => {
      switch (name) {
        case "navigation.menu.read":
          return navigation;
        case "approval.inbox.list":
          return { items: input.box === "processed" ? [request] : [] };
        case "approval.inbox.get":
          return {
            ...request,
            syncedAt: request.processedAt,
            actualActions: [
              {
                status: "approved",
                time: request.processedAt,
                opinion: "Reviewed itinerary",
              },
            ],
          };
        case "approval.template.available":
          return {
            items: [
              {
                id: 9,
                templateCode: "travel",
                title: "Travel",
                version: 2,
                groupName: "Office",
                fields: [
                  {
                    key: "purpose",
                    label: "Purpose",
                    type: "text",
                    required: true,
                  },
                  { key: "city", label: "City", type: "text", required: false },
                ],
                departments: [{ id: 17, label: "Sales" }],
                drafts: [],
              },
            ],
          };
        default:
          throw new Error(name);
      }
    });
  api.execute.mockReset().mockResolvedValue({
    status: "succeeded",
    data: {
      applicantName: "Sam",
      requiredKeys: [],
      routeNodes: [],
      additionalCc: [],
      templateCc: [],
    },
  });
});
function mount(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const router = createMemoryRouter(
    [
      {
        element: <ApprovalLayout />,
        children: [
          {
            path: "/approval/*",
            handle: { runtimePage: true },
            element: <DynamicApplicationRoute />,
          },
        ],
      },
    ],
    { initialEntries: [path] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <ThemeProvider>
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </ThemeProvider>
    </I18nextProvider>,
  );
  return { user: userEvent.setup(), router };
}
it("uses the published inbox and returns to the same query from request details", async () => {
  const { user, router } = mount("/approval/inbox/processed?q=Paris");
  await user.click(await screen.findByRole("button", { name: /View details/ }));
  expect(await screen.findByText("Reviewed itinerary")).toBeVisible();
  expect(router.state.location.pathname).toEqual(
    "/approval/inbox/processed/request-42",
  );
  expect(
    api.read.mock.calls.find(([name]) => name === "approval.inbox.get")?.[1],
  ).toEqual({ box: "processed", instanceId: "request-42" });
  await user.click(screen.getByRole("button", { name: en.back }));
  await waitFor(() => expect(router.state.location.search).toBe("?q=Paris"));
  expect(await screen.findByRole("searchbox")).toHaveValue("Paris");
  expect(api.execute).not.toHaveBeenCalled();
});
it("opens the authorized template and evaluates it with the assigned department without submitting", async () => {
  const { user, router } = mount("/approval/inbox/pending");
  expect(await screen.findByText(en.pendingEmpty)).toBeVisible();
  const dock = screen.getByRole("navigation", { name: en.title });
  await user.click(within(dock).getByRole("link", { name: en.available }));
  await user.click(await screen.findByRole("button", { name: "Travel" }));
  expect(
    await screen.findByLabelText("Applicant department"),
  ).toHaveTextContent("Sales");
  expect(router.state.location.pathname).toEqual("/approval/apply/9");
  expect(screen.queryByRole("button", { name: en.smartFill })).toBeNull();
  await waitFor(() => expect(api.execute).toHaveBeenCalledOnce());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "approval.draft.evaluate",
    "1.0.0",
    { templateCode: "travel", version: 2, departmentId: 17, values: {} },
  ]);
});
function mountSubmission(
  problem?:
    | "missingApprover"
    | "conflict"
    | "interrupted"
    | "conditional"
    | "missingCity",
) {
  const review = { nodeId: "lead", mode: "all", name: "Review" };
  let interruptSubmit = problem === "interrupted";
  api.execute.mockImplementation(async (name, _, input) => {
    switch (name) {
      case "approval.draft.evaluate":
        return {
          status: "succeeded",
          data: {
            applicantName: "Sam",
            branchName: input.values.purpose ? "Business travel" : "General",
            requiredKeys:
              problem === "conditional" && input.values.purpose ? ["city"] : [],
            routeNodes:
              problem === "missingApprover"
                ? [{ ...review, selector: "applicant_choice", names: [] }]
                : [{ mode: "single", selector: "account", names: ["Alex"] }],
            approverNodes:
              problem === "missingApprover" ? [{ ...review, step: 1 }] : [],
            additionalCc: [],
            templateCc: [],
          },
        };
      case "approval.draft.save":
        return {
          status: "succeeded",
          data: { draftId: "draft-8", revision: 4 },
        };
      case "approval.instance.preview":
        if (problem === "conflict")
          return { status: "failed", errorCode: "conflict" };
        if (problem === "missingCity")
          return {
            status: "failed",
            errorCode: "invalid",
            issue: { reason: "required", field: "values.city" },
          };
        return {
          status: "succeeded",
          data: {
            draftId: "draft-8",
            expectedRevision: 4,
            departmentId: 17,
            templateCode: "travel",
            version: 2,
            previewId: "preview-8",
            branchId: "business",
            branchName: "Resolved route",
            nodes: [{ mode: "single", accountIds: [21], names: ["Alex"] }],
            ccNames: [],
            ccAccountIds: [],
            notifyType: 1,
            total: "0.00",
          },
        };
      case "approval.instance.submit":
        if (interruptSubmit) {
          interruptSubmit = false;
          return { status: "failed", errorCode: "internal" };
        }
        return {
          status: "succeeded",
          data: {
            instanceId: "instance-8",
            submissionStatus: "accepted",
            externalNo: "WECOM-731",
          },
        };
      default:
        throw new Error(name);
    }
  });
  const { user } = mount("/approval/apply/9");
  const submit = () => screen.getByRole("button", { name: en.submitAction });
  const writes = () =>
    api.execute.mock.calls.filter(
      ([name]) => name !== "approval.draft.evaluate",
    );
  async function fillPurpose() {
    await user.type(
      await screen.findByRole("textbox", { name: "Purpose" }),
      "Visit",
    );
    await screen.findByText("Business travel");
  }
  return { user, submit, writes, fillPurpose };
}

it("names missing fields before writing and submits with one tap after correction", async () => {
  const { user, submit, writes, fillPurpose } = mountSubmission();
  await screen.findByText("General");
  expect(
    screen.queryByRole("button", { name: /preview|explain route/i }),
  ).toBeNull();
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent("Purpose");
  expect(screen.getByRole("textbox", { name: "Purpose" })).toHaveFocus();
  expect(writes()).toHaveLength(0);

  await fillPurpose();
  await user.click(submit());
  expect(await screen.findByText(/WECOM-731/)).toBeVisible();
  expect(screen.getByText("Accepted by WeCom")).toBeVisible();
  expect(screen.queryByText("Resolved route")).toBeNull();
  expect(
    writes().map(([name, version, input]) => [name, version, input]),
  ).toEqual([
    [
      "approval.draft.save",
      "1.0.0",
      {
        templateCode: "travel",
        version: 2,
        departmentId: 17,
        values: { purpose: "Visit" },
        requestId: expect.any(String),
      },
    ],
    [
      "approval.instance.preview",
      "1.0.0",
      {
        draftId: "draft-8",
        expectedRevision: 4,
        departmentId: 17,
        requestId: expect.any(String),
      },
    ],
    [
      "approval.instance.submit",
      "1.0.0",
      {
        draftId: "draft-8",
        expectedRevision: 4,
        previewId: "preview-8",
        requestId: expect.any(String),
      },
    ],
  ]);
  const keys = writes().map(([, , input, key]) => {
    expect(key).toBe(input.requestId);
    return key;
  });
  expect(new Set(keys).size).toBe(3);
});

it("waits for the last edit to resolve and coalesces a double tap", async () => {
  const { user, submit, writes } = mountSubmission();
  await user.type(
    await screen.findByRole("textbox", { name: "Purpose" }),
    "Visit",
  );
  await user.dblClick(submit());
  expect(await screen.findByText(/WECOM-731/)).toBeVisible();
  expect(writes().map(([name]) => name)).toEqual([
    "approval.draft.save",
    "approval.instance.preview",
    "approval.instance.submit",
  ]);
});

it("stops on newly required data even when submit precedes the evaluation result", async () => {
  const { user, submit, writes } = mountSubmission("conditional");
  await user.type(
    await screen.findByRole("textbox", { name: "Purpose" }),
    "Visit",
  );
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent("City");
  expect(screen.getByRole("textbox", { name: /City/ })).toHaveFocus();
  expect(writes()).toHaveLength(0);
});

it("translates server field paths to their visible labels and focuses the input", async () => {
  const { user, submit, writes, fillPurpose } = mountSubmission("missingCity");
  await fillPurpose();
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "City is required",
  );
  expect(screen.getByRole("textbox", { name: "City" })).toHaveFocus();
  expect(writes().map(([name]) => name)).toEqual([
    "approval.draft.save",
    "approval.instance.preview",
  ]);
});

it("saves an incomplete draft without submitting or demanding required fields", async () => {
  const { user, writes } = mountSubmission();
  await user.click(await screen.findByRole("button", { name: en.draftAction }));
  expect(await screen.findByText(en.draftSaved)).toBeVisible();
  expect(writes().map(([name]) => name)).toEqual(["approval.draft.save"]);
});

it("identifies the step missing a required approver on submit before writing", async () => {
  const { user, submit, writes, fillPurpose } =
    mountSubmission("missingApprover");
  await fillPurpose();
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    en.missingApprover.replace("{{step}}", "1"),
  );
  expect(writes()).toHaveLength(0);
});

it("reports a preflight conflict without submitting or discarding the entry", async () => {
  const { user, submit, writes, fillPurpose } = mountSubmission("conflict");
  await fillPurpose();
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("admin:errors.conflict"),
  );
  expect(screen.getByRole("textbox", { name: "Purpose" })).toHaveValue("Visit");
  expect(writes().map(([name]) => name)).toEqual([
    "approval.draft.save",
    "approval.instance.preview",
  ]);
});

it("reuses the checked route and request ID when manually retrying an interrupted submission", async () => {
  const { user, submit, writes, fillPurpose } = mountSubmission("interrupted");
  await fillPurpose();
  await user.click(submit());
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("admin:errors.internal"),
  );
  const attempts = writes();
  expect(attempts.map(([name]) => name)).toEqual([
    "approval.draft.save",
    "approval.instance.preview",
    "approval.instance.submit",
  ]);
  const [, , input, key] = attempts[2];
  expect(input).toMatchObject({
    previewId: "preview-8",
    requestId: expect.any(String),
  });
  expect(key).toBe(input.requestId);

  await user.click(submit());
  expect(await screen.findByText(/WECOM-731/)).toBeVisible();
  expect(
    writes()
      .slice(attempts.length)
      .map((call) => call.slice(0, 4)),
  ).toEqual([["approval.instance.submit", "1.0.0", input, key]]);
});

it("uses one searchable sheet for CC and sends only the confirmed additions", async () => {
  const candidates = [
    { id: 31, label: "Alex", code: "alex" },
    { id: 32, label: "Jordan", code: "jordan" },
  ];
  api.execute.mockImplementation(async (_, __, input) => ({
    status: "succeeded",
    data: {
      requiredKeys: [],
      applicantName: "Sam",
      routeNodes: [
        { mode: "single", selector: "multi_account", names: ["Alex"] },
      ],
      templateCc: [{ id: 12, label: "Taylor" }],
      additionalCc: candidates.filter((person) =>
        input.additionalCcAccountIds?.includes(person.id),
      ),
      candidates: input.searchCc ? candidates : [],
    },
  }));
  const { user } = mount("/approval/apply/9");
  const open = async () => {
    await user.click(
      await screen.findByRole("button", { name: "Add CC recipient" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Add CC recipient",
    });
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(dialog).toHaveAttribute("data-side", "bottom");
    expect(dialog).toHaveAccessibleDescription(en.copyHint);
    expect(within(dialog).getByRole("searchbox")).toBeVisible();
    return within(dialog);
  };
  const first = await open();
  await user.click(await first.findByRole("button", { name: /Alex/ }));
  expect(
    first.getByRole("button", { name: "Confirm recipients" }),
  ).toBeEnabled();
  await user.click(first.getByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  const sheet = await open();
  const confirm = sheet.getByRole("button", { name: "Confirm recipients" });
  expect(confirm).toBeDisabled();
  await user.click(await sheet.findByRole("button", { name: /Alex/ }));
  await user.click(sheet.getByRole("button", { name: /Jordan/ }));
  expect(sheet.getByText("2 selected")).toBeVisible();
  expect(
    api.execute.mock.calls.some(([, , input]) => input.additionalCcAccountIds),
  ).toBe(false);
  await user.click(confirm);
  await screen.findByText("Jordan");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.getByText("Taylor")).toBeVisible();
  expect(screen.getAllByText("Alex")).toHaveLength(2);
  expect(api.execute.mock.calls.at(-1)?.[2]).toMatchObject({
    additionalCcAccountIds: [31, 32],
  });
  expect(
    api.execute.mock.calls.every(
      ([name]) => name === "approval.draft.evaluate",
    ),
  ).toBe(true);
});
it("mounts the phone controls in the published application and keeps the draft local during selection", async () => {
  vi.setSystemTime(new Date("2026-12-26T00:30:00Z"));
  onTestFinished(() => {
    vi.useRealTimers();
  });
  await changeLanguage("zh-CN", false);
  session.permissions = ["assistant:use"];
  api.read.mockImplementation(async (name: string) => {
    if (name === "navigation.menu.read") return navigation;
    if (name !== "approval.template.available") throw new Error(name);
    return {
      items: [
        {
          id: 17,
          templateCode: "punch",
          title: "补卡申请",
          version: 1,
          groupName: "考勤",
          fields: [
            { key: "reason", label: "补卡原因", type: "text", required: true },
            {
              key: "time",
              label: "补卡时间",
              type: "datetime",
              required: true,
            },
            { key: "file", label: "证明附件", type: "file", required: false },
          ],
          hasApproverChoices: true,
          defaultDepartmentId: 3,
          departments: [
            { id: 3, label: "设计部", code: "WX-D-4" },
            { id: 4, label: "工程部", code: "WX-D-5" },
          ],
          drafts: [],
        },
      ],
    };
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: {
      applicantName: "李明",
      requiredKeys: [],
      routeNodes: [
        {
          nodeId: "first",
          mode: "all",
          selector: "applicant_choice",
          names: [],
        },
        {
          nodeId: "second",
          mode: "single",
          selector: "department_manager",
          names: [],
        },
        {
          nodeId: "third",
          mode: "single",
          selector: "multi_account",
          names: ["陈华"],
        },
      ],
      approverNodes: [
        { nodeId: "first", name: "", step: 1, mode: "all" },
        { nodeId: "second", name: "", step: 2, mode: "single" },
      ],
      templateCc: [{ id: 10, label: "陈华" }],
      additionalCc: [],
      candidates: [{ id: 31, label: "林青", code: "lin" }],
    },
  });
  const { user } = mount("/approval/apply/17");
  await screen.findByRole("heading", { name: "审批流程" });
  expect(await screen.findAllByText("陈华")).toHaveLength(2);
  const brief = screen.getByRole("button", { name: "智能填写" });
  expect(brief).toHaveAttribute("aria-expanded", "false");
  expect(
    document.querySelector('input[type="date"], input[type="datetime-local"]'),
  ).toBeNull();
  expect(screen.getByText("添加附件")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "提交" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "请补充「补卡原因」",
  );
  expect(screen.getByRole("textbox", { name: "补卡原因" })).toHaveFocus();
  expect(screen.queryByText(/预览流程|预览审批路径|提交至企业微信/)).toBeNull();
  await user.click(brief);
  const prompt = screen.getByRole("textbox", { name: "描述申请事项" });
  await user.type(prompt, "上午补卡");
  await user.click(brief);
  await user.click(brief);
  expect(prompt).toHaveValue("上午补卡");
  await user.click(brief);
  await user.click(screen.getByRole("button", { name: "发起部门" }));
  const departments = within(
    await screen.findByRole("dialog", { name: "发起部门" }),
  );
  await user.click(departments.getByRole("treeitem", { name: /工程部/ }));
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "发起部门" })).toHaveTextContent(
      "工程部",
    ),
  );
  await user.click(screen.getByRole("button", { name: "补卡时间" }));
  const picker = within(
    await screen.findByRole("dialog", { name: "补卡时间" }),
  );
  expect(picker.getAllByRole("spinbutton")).toHaveLength(5);
  const minute = picker.getByRole("spinbutton", { name: "分" });
  expect(minute).toHaveAttribute("aria-valuenow", "30");
  await user.click(minute);
  await user.keyboard("{ArrowUp}");
  expect(minute).toHaveAttribute("aria-valuenow", "31");
  expect(
    api.execute.mock.calls.some(([, , payload]) => payload?.values?.time),
  ).toBe(false);
  await user.click(picker.getByRole("button", { name: "确定" }));
  await user.type(
    screen.getByRole("textbox", { name: "补卡原因" }),
    "外出开会",
  );
  await waitFor(() =>
    expect(
      api.execute.mock.calls.some(
        ([, , payload]) =>
          payload?.values?.time === "2026-12-26T08:31" &&
          payload?.values?.reason === "外出开会",
      ),
    ).toBe(true),
  );
  const choose = await screen.findByRole("button", { name: "选择审批人" });
  await waitFor(() => expect(choose).toBeEnabled());
  await user.click(choose);
  const people = within(
    await screen.findByRole("dialog", { name: "选择审批人" }),
  );
  const person = await people.findByRole("button", { name: /林青/ });
  await user.click(person);
  await waitFor(() =>
    expect(
      api.execute.mock.calls.some(
        ([, , payload]) =>
          payload?.departmentId === 4 &&
          payload.approverChoices?.[0]?.accountIds[0] === 31,
      ),
    ).toBe(true),
  );
  expect(
    api.execute.mock.calls.every(
      ([name]) => name === "approval.draft.evaluate",
    ),
  ).toBe(true);
  expect(screen.getByRole("button", { name: "补卡时间" })).toHaveTextContent(
    "2026-12-26 08:31",
  );
});
