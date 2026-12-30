import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  render,
  screen,
  within,
  waitFor,
  fireEvent,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { it, expect, vi, beforeEach } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import { ApiError } from "@/api/client/request";
import { EmployeeLifecycle } from "./lifecycle";
import { ProbationReview } from "./probation-review";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({ permissions: [] as string[] }));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 15 },
    permissions: session.permissions,
  }),
}));

const employee = {
  id: "8",
  revision: 3,
  name: "陈琳",
  department: "研发部",
  supervisor: "李刚",
  actualDate: "2026-01-01",
  probationDue: "2026-04-01",
  today: "2026-03-31",
  status: "probation",
  assignment: { job: "工程师", departmentId: 61, supervisorId: 34 },
  probation: { goals: "产品上线" },
  onboardingId: "hire-8",
  changes: [],
};
const change = {
  id: "change-8",
  revision: 5,
  kind: "transfer",
  effectiveDate: "2026-04-01",
  status: "ready",
  details: { type: "晋升" },
  approval: {},
  tasks: { duties: {}, account: {} },
  before: { job: "工程师" },
  after: { job: "高级工程师" },
};
const emit = vi.fn<RuntimeProps["emit"]>();
const events = [
  "complete",
  "request",
  "options",
  "jobOptions",
  "gradeOptions",
  "dossier",
  "reload",
  "plan",
  "apply",
  "task",
  "submit",
  "preview",
  "cancelChange",
  "evaluate",
];
const props = { emit, events, props: {}, readOnly: false };
function show(
  data: unknown,
  review = false,
  overrides: Partial<RuntimeProps> = {},
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const Area = review ? ProbationReview : EmployeeLifecycle;
  const tree = (value: unknown) => (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <Area {...props} {...overrides} data={value} />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  const view = render(tree(data));
  return {
    user: userEvent.setup(),
    update: (value: unknown) => view.rerender(tree(value)),
  };
}

beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.employee.get",
    "hr.lifecycle.request",
    "hr.lifecycle.apply",
    "hr.lifecycle.task",
    "hr.lifecycle.submit",
    "hr.lifecycle.cancel",
    "hr.probation.plan",
  ];
  emit.mockReset().mockImplementation((name, _, options) => {
    if (name !== "reload") options?.onResult?.({ id: "receipt", revision: 6 });
  });
});

const imported = {
  ...employee,
  status: "active",
  provision: "complete",
  actualDate: "",
  onboardingId: "",
  supervisor: "",
  assignment: { departmentId: 61 },
};

it("requires employee import permission and fills only missing assignment details", async () => {
  session.permissions.push("hr.employee.complete", "hr.directory.options");
  const { user, update } = show(imported);
  const button = { name: "补齐员工资料" };
  expect(screen.queryByRole("button", button)).not.toBeInTheDocument();
  session.permissions.push("hr.employee.import");
  update(imported);
  emit.mockImplementation((event, _, options) => {
    if (event === "options")
      options?.onResult?.({ items: [{ id: 34, label: "李刚", code: "A34" }] });
    if (event === "complete")
      options?.onResult?.({ id: imported.id, revision: 4 });
  });
  await user.click(screen.getByRole("button", button));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByLabelText("所在部门")).not.toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "保存资料" }));
  expect(emit).not.toHaveBeenCalled();
  fireEvent.change(dialog.getByLabelText("实际入职日"), {
    target: { value: "2025-04-15" },
  });
  await user.click(dialog.getByRole("combobox", { name: "直属主管" }));
  await user.click(await screen.findByRole("option", { name: "李刚 · A34" }));
  await user.type(dialog.getByLabelText("岗位"), "技术员");
  await user.type(dialog.getByLabelText("用工形式"), "全职");
  await user.click(dialog.getByRole("button", { name: "保存资料" }));
  await waitFor(() => expect(emit.mock.calls.at(-1)?.[0]).toBe("reload"));
  expect(emit.mock.calls.find(([event]) => event === "complete")?.[1]).toEqual({
    id: imported.id,
    revision: imported.revision,
    actualDate: "2025-04-15",
    assignment: { job: "技术员", employment: "全职", supervisorId: 34 },
    requestId: expect.any(String),
  });
  update({ ...imported, actualDate: "2025-04-15", revision: 4 });
  expect(screen.queryByRole("button", button)).not.toBeInTheDocument();
});

it("keeps the original profile revision when a transfer arrives during completion", async () => {
  session.permissions.push("hr.employee.complete", "hr.employee.import");
  const assigned = {
    ...imported,
    assignment: { ...employee.assignment, employment: "全职" },
  };
  const { user, update } = show(assigned);
  await user.click(screen.getByRole("button", { name: "补齐员工资料" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByLabelText("岗位")).not.toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("实际入职日"), {
    target: { value: "2024-03-01" },
  });
  update({ ...assigned, revision: 4 });
  expect(dialog.getByRole("button", { name: "保存资料" })).toBeDisabled();
  expect(emit).not.toHaveBeenCalled();
});

it("saves only the selected assignment fields and protects the private dossier entry", async () => {
  const { user } = show(employee);
  expect(
    screen.queryByRole("button", { name: "原始入职档案" }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "发起异动" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: change.effectiveDate },
  });
  await user.click(dialog.getByRole("button", { name: "保存申请草稿" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent(
    "请至少变更一项任职信息",
  );
  expect(emit).not.toHaveBeenCalled();
  await user.type(dialog.getByLabelText(/新岗位/), "高级工程师");
  await user.click(dialog.getByRole("button", { name: "保存申请草稿" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][0]).toBe("request");
  expect(emit.mock.calls[0][1]).toEqual({
    id: "8",
    revision: 3,
    kind: "transfer",
    effectiveDate: change.effectiveDate,
    assignment: { job: "高级工程师" },
    requestId: expect.any(String),
  });
  expect(emit.mock.calls[1][0]).toBe("reload");
});

it("transfers only the selected catalog grade with its stable key and title", async () => {
  session.permissions.push("hr.grade.options");
  emit.mockImplementation((name, _, options) => {
    if (name === "gradeOptions")
      options?.onResult?.({
        items: [{ id: 32, label: "高级", code: "P5", active: true }],
      });
    if (name === "request") options?.onResult?.({ id: "receipt", revision: 6 });
  });
  const { user } = show({
    ...employee,
    assignment: {
      ...employee.assignment,
      jobId: 24,
      gradeId: 31,
      grade: "中级",
    },
  });
  await user.click(screen.getByRole("button", { name: "发起异动" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: change.effectiveDate },
  });
  expect(dialog.getByRole("textbox", { name: /新岗位/ })).toBeEnabled();
  await user.click(dialog.getByRole("combobox", { name: /新职级.*中级/ }));
  await user.click(await screen.findByRole("option", { name: "高级 · P5" }));
  await user.click(dialog.getByRole("button", { name: "保存申请草稿" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "request")?.[1],
    ).toHaveProperty("assignment", { grade: "高级", gradeId: 32 }),
  );
});

it("sends a manual job even when its text equals the previously linked title", async () => {
  session.permissions.push("hr.job.options");
  const { user } = show({
    ...employee,
    assignment: { ...employee.assignment, jobId: 24 },
  });
  await user.click(screen.getByRole("button", { name: "发起异动" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: change.effectiveDate },
  });
  await user.click(dialog.getByRole("button", { name: "手动填写岗位" }));
  await user.type(dialog.getByLabelText(/新岗位/), "工程师");
  await user.click(dialog.getByRole("button", { name: "保存申请草稿" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "request")?.[1],
    ).toHaveProperty("assignment", { job: "工程师" }),
  );
});

it("shows same-name job and grade changes without exposing internal keys", () => {
  show({
    ...employee,
    changes: [
      {
        ...change,
        before: { job: "工程师", jobId: 4201, grade: "中级", gradeId: 4202 },
        after: { job: "工程师", jobId: 4203, grade: "中级" },
      },
    ],
  });
  expect(screen.getByText("工程师（同名变更）")).toBeVisible();
  expect(screen.getByText("中级（同名变更）")).toBeVisible();
  expect(screen.queryByText(/420[123]/)).toBeNull();
});

it("keeps a dirty plan while rejecting a newer employee revision", async () => {
  const data = {
    ...employee,
    status: "active",
    probationDue: "",
    probation: {},
  };
  const { user, update } = show(data);
  await user.click(screen.getByRole("button", { name: "设置试用计划" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("试用期目标"), "检查交付内容");
  update({ ...data, revision: 4 });
  expect(dialog.getByLabelText("试用期目标")).toHaveValue("检查交付内容");
  expect(dialog.getByRole("button", { name: "保存试用计划" })).toBeDisabled();
  await user.click(dialog.getByRole("button", { name: "返回" }));
  expect(await dialog.findByText(/放弃这次修改/)).toBeVisible();
  await user.click(dialog.getByRole("button", { name: "撤销修改" }));
  expect(emit).not.toHaveBeenCalled();
});

it("submits the matching preview only for its applicant, with the change revision", async () => {
  const preview = {
    ...change,
    status: "preview",
    approval: {
      applicantId: 77,
      previewId: "preview-4",
      nodes: [{ nodeId: "supervisor", names: ["王琳"] }],
      values: { job: "工程师", changeSummary: "工程师 → 高级工程师" },
    },
  };
  const { user, update } = show({ ...employee, changes: [preview] });
  expect(screen.getByText("王琳")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "提交审批" }),
  ).not.toBeInTheDocument();
  update({
    ...employee,
    changes: [
      { ...preview, approval: { ...preview.approval, applicantId: 15 } },
    ],
  });
  await user.click(screen.getByRole("button", { name: "提交审批" }));
  await user.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "提交审批",
    }),
  );
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][1]).toEqual({
    id: change.id,
    revision: change.revision,
    previewId: "preview-4",
    requestId: expect.any(String),
  });
});

it("uses the workspace business day and blocks a stale approval even after it is due", async () => {
  const { user, update } = show({ ...employee, changes: [change] });
  expect(screen.getByRole("button", { name: "确认生效" })).toBeDisabled();
  update({
    ...employee,
    today: change.effectiveDate,
    changes: [{ ...change, stale: true }],
  });
  expect(screen.getByText(/员工信息已更新/)).toBeVisible();
  expect(screen.getByRole("button", { name: "确认生效" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "登记账号与权限" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "取消申请" }));
  await user.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "取消申请",
    }),
  );
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][0]).toBe("cancelChange");
  expect(emit.mock.calls[0][1]).toEqual({
    id: change.id,
    revision: change.revision,
    requestId: expect.any(String),
  });
});

it("only offers cancellation for a fenced, unclaimed submission", () => {
  const pending = { ...change, status: "unknown" };
  const { update } = show({ ...employee, changes: [pending] });
  expect(screen.getByText(/请到审批中心核实/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "取消申请" })).toBeNull();
  update({ ...employee, changes: [{ ...pending, recoverable: true }] });
  expect(screen.getByText(/原审批草稿已更新/)).toBeVisible();
  expect(screen.getByRole("button", { name: "取消申请" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "确认生效" })).toBeNull();
});

it("keeps a failed handover receipt and reuses its request key on retry", async () => {
  emit.mockImplementationOnce((_, __, cb) =>
    cb?.onError?.("unavailable", new ApiError("unavailable", 503)),
  );
  const { user } = show({
    ...employee,
    changes: [{ ...change, status: "applied" }],
  });
  await user.click(screen.getByRole("button", { name: "登记账号与权限" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("办理结果"), "已核对角色");
  const save = dialog.getByRole("button", { name: "登记办理结果" });
  await user.click(save);
  expect(await dialog.findByRole("alert")).toBeVisible();
  expect(dialog.getByLabelText("办理结果")).toHaveValue("已核对角色");
  await user.click(save);
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(3));
  expect(emit.mock.calls.map(([name]) => name)).toEqual([
    "task",
    "task",
    "reload",
  ]);
  expect(emit.mock.calls[0][1]).toEqual({
    id: change.id,
    revision: 5,
    key: "account",
    result: "已核对角色",
    requestId: expect.any(String),
  });
  expect(emit.mock.calls[1][1]).toEqual(emit.mock.calls[0][1]);
});

it.each(["self", "manager"])(
  "honors the authenticated %s review projection with no HR grants",
  async (role) => {
    session.permissions = [];
    await changeLanguage("en", false);
    const { user } = show(
      {
        items: [
          {
            ...employee,
            job: "Engineer",
            goals: "Deliver",
            canSelfReview: role === "self",
            canManagerReview: role === "manager",
          },
        ],
      },
      true,
    );
    expect(
      screen.queryByRole("button", {
        name: role === "self" ? "Review employee" : "Write self-review",
      }),
    ).not.toBeInTheDocument();
    await user.click(
      screen.getByRole("button", {
        name: role === "self" ? "Write self-review" : "Review employee",
      }),
    );
    const dialog = within(await screen.findByRole("dialog"));
    await user.type(dialog.getByLabelText("Review"), "Complete");
    await user.click(dialog.getByRole("button", { name: "Save review" }));
    await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
    expect(emit.mock.calls[0][0]).toBe("evaluate");
    expect(emit.mock.calls[0][1]).toEqual({
      id: "8",
      revision: 3,
      role,
      review: "Complete",
      requestId: expect.any(String),
    });
  },
);

it("keeps the server event projection and read-only preview inert", () => {
  show({ ...employee, changes: [change] }, false, { readOnly: true });
  expect(
    screen.queryByRole("button", { name: "确认生效" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "申请转正" }),
  ).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});
