import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { EmployeeLifecycle } from "./lifecycle";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({
  tenantId: "A",
  account: { id: 5 },
  permissions: [] as string[],
  authorizationVersion: 1,
}));
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
const emit = vi.fn<RuntimeProps["emit"]>();
const events = [
  "reload",
  "request",
  "apply",
  "task",
  "settlementGet",
  "settlementSave",
  "settlementReview",
  "settlementPay",
  "settlementAdjust",
  "departureRemove",
  "departureReconcile",
];
const wecom = {
  target: "test-only-digest",
  member: "E***1",
  company: "A Corp",
  state: "pending",
  issue: "",
  code: 0,
  at: "",
};
const change = {
  id: "depart-1",
  revision: 5,
  kind: "departure",
  status: "ready",
  effectiveDate: "2026-07-01",
  approval: { externalNo: "EX1" },
  details: { lastWorkingDay: "2026-06-29" },
  tasks: { duties: {}, wecom: {} },
  before: {},
  after: {},
  settlementStage: "approved",
  wecom,
};
const employee = {
  id: "emp-1",
  revision: 3,
  employeeNo: "E081",
  name: "周云",
  department: "生产部",
  supervisor: "金华",
  actualDate: "2025-01-01",
  today: "2026-07-01",
  status: "regular",
  onboardingId: "",
  assignment: {},
  probation: {},
  probationDue: "",
  focusedChangeId: change.id,
};
const draft = {
  id: change.id,
  revision: 0,
  stage: "draft",
  own: false,
  canEdit: true,
  canPay: false,
  start: "",
  cutoff: "2026-06-30",
  differenceReason: "",
  attendance: "",
  days: "",
  minutes: "",
  fullDays: "",
  note: "",
  lines: [],
  gross: "0.00",
  deduction: "0.00",
  net: "0.00",
  paid: "0.00",
  due: "0.00",
  trial: "",
  payments: [],
  adjustments: [],
  reviewNote: "",
  history: [],
  basis: "test-basis",
  salaries: [
    {
      payer: "A Ltd",
      day: "2026-06-01",
      basis: "hourly",
      standard: "32.00",
      plan: "A",
    },
  ],
};
function show(c: unknown, details: unknown = draft, staff = false) {
  emit.mockImplementation((event, _, options) => {
    if (event !== "reload")
      options?.onResult?.(
        event === "settlementGet" ? details : { id: change.id, revision: 6 },
      );
  });
  const client = new QueryClient();
  const view = (item: unknown) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <I18nextProvider i18n={i18n}>
          <EmployeeLifecycle
            emit={emit}
            props={{}}
            events={events}
            readOnly={false}
            data={{
              ...employee,
              focusedChangeId: staff ? undefined : employee.focusedChangeId,
              changes: [item],
            }}
          />
        </I18nextProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const result = render(view(c));
  return {
    user: userEvent.setup(),
    update: (item: unknown) => result.rerender(view(item)),
  };
}
const button = (name: string) => screen.getByRole("button", { name });
const changeDate = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const result = (event: string) =>
  emit.mock.calls.find(([key]) => key === event)?.[1];

beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  emit.mockReset();
  session.permissions = [
    "hr.employee.get",
    "hr.lifecycle.apply",
    "hr.lifecycle.request",
    "hr.lifecycle.task",
    "hr.departure.remove",
    "hr.departure.reconcile",
    "hr.settlement.get",
    "hr.settlement.save",
    "hr.settlement.review",
    "hr.settlement.pay",
    "hr.settlement.adjust",
  ];
});

it("keeps the last worked day separate from the first day out of service", async () => {
  const { user } = show(change, draft, true);
  await user.click(button("发起离职"));
  changeDate("最后工作日", "2026-07-02");
  changeDate("离职生效日", "2026-07-05");
  await user.click(button("保存申请草稿"));
  await waitFor(() =>
    expect(result("request")).toMatchObject({
      lastWorkingDay: "2026-07-02",
      effectiveDate: "2026-07-05",
      kind: "departure",
    }),
  );
});

it("keeps planned handovers open and prevents manual WeCom receipts", async () => {
  const { user } = show(change);
  expect(screen.queryByRole("button", { name: "登记企微账号" })).toBeNull();
  await user.click(button("登记待办与职责转交"));
  changeDate("办理期限", "2026-06-30");
  await user.click(button("保存交接事项"));
  await waitFor(() =>
    expect(result("task")).toEqual({
      id: change.id,
      revision: 5,
      key: "duties",
      dueDate: "2026-06-30",
      requestId: expect.any(String),
    }),
  );
});

it("requires a reviewed settlement and due date, but no payment for confirmation", async () => {
  const { user, update } = show({ ...change, settlementStage: "pending" });
  expect(button("确认离职")).toBeDisabled();
  update({ ...change, effectiveDate: "2026-07-02" });
  expect(button("确认离职")).toBeDisabled();
  update(change);
  expect(screen.queryByRole("button", { name: "发起离职" })).toBeNull();
  await user.click(button("确认离职"));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/腾讯企业邮/)).toBeVisible();
  expect(dialog.getByText(/E\*\*\*1/)).toBeVisible();
  expect(dialog.queryByText(/test-only-digest/)).toBeNull();
  await user.click(dialog.getByRole("checkbox"));
  await user.click(button("确认离职并移除企微成员"));
  await waitFor(() =>
    expect(result("apply")).toEqual({
      id: change.id,
      revision: 5,
      wecomTarget: wecom.target,
      mailboxChecked: true,
      requestId: expect.any(String),
    }),
  );
  expect(emit.mock.calls.map(([e]) => e)).toEqual(["apply", "reload"]);
});

it("leaves removal pending without a separate grant and never submits a digest", async () => {
  session.permissions = ["hr.lifecycle.apply"];
  const { user } = show(change);
  expect(screen.queryByRole("button", { name: "查看结算单" })).toBeNull();
  await user.click(button("确认离职"));
  expect(screen.queryByRole("checkbox")).toBeNull();
  await user.click(button("确认离职，企微待处理"));
  await waitFor(() =>
    expect(result("apply")).toEqual({
      id: change.id,
      revision: change.revision,
      requestId: expect.any(String),
    }),
  );
});

it("fences an open confirmation after membership changes", async () => {
  const { user, update } = show(change);
  await user.click(button("确认离职"));
  await user.click(await screen.findByRole("checkbox"));
  update({ ...change, wecom: { ...wecom, target: "new-binding" } });
  expect(button("确认离职并移除企微成员")).toBeDisabled();
  expect(emit).not.toHaveBeenCalled();
});

it("requires fresh mailbox confirmation to retry a failed directory removal", async () => {
  const { user } = show({
    ...change,
    status: "applied",
    wecom: { ...wecom, state: "failed", issue: "rejected" },
  });
  await user.click(button("移除企微成员"));
  const dialog = within(await screen.findByRole("dialog"));
  const submit = dialog.getByRole("button", { name: "移除企微成员" });
  expect(submit).toBeDisabled();
  await user.click(dialog.getByRole("checkbox"));
  await user.click(submit);
  await waitFor(() =>
    expect(result("departureRemove")).toEqual({
      id: change.id,
      revision: change.revision,
      wecomTarget: wecom.target,
      mailboxChecked: true,
      requestId: expect.any(String),
    }),
  );
  expect(result("apply")).toBeUndefined();
});

it("permits only reconciliation on an unknown outcome", async () => {
  const { user } = show({
    ...change,
    status: "applied",
    wecom: { ...wecom, state: "unknown", issue: "notFound", code: 60111 },
  });
  expect(screen.queryByRole("button", { name: "移除企微成员" })).toBeNull();
  expect(screen.getByText(/60111/)).toBeVisible();
  await user.click(button("核实移除结果"));
  const dialog = within(await screen.findByRole("dialog"));
  await user.selectOptions(dialog.getByLabelText("核实结论"), "verified");
  await user.type(dialog.getByLabelText("核实依据"), "已核查");
  await user.click(dialog.getByRole("button", { name: "核实移除结果" }));
  await waitFor(() =>
    expect(result("departureReconcile")).toMatchObject({
      decision: "verified",
      note: "已核查",
    }),
  );
  expect(result("departureRemove")).toBeUndefined();
});

it("submits a settlement with structured item evidence and no payment", async () => {
  const { user } = show({ ...change, settlementStage: "draft" });
  await user.click(button("查看结算单"));
  await user.click(await screen.findByRole("button", { name: "编辑结算单" }));
  changeDate("结算起始日", "2026-06-01");
  await user.type(screen.getByLabelText("认定分钟"), "60");
  await user.type(screen.getByLabelText("考勤核对依据"), "核实");
  await user.click(button("新增结算项目"));
  for (const [label, value] of [
    ["项目名称", "工资"],
    ["金额（元）", "32.00"],
    ["归属期", "2026-06"],
    ["来源与凭据", "A"],
  ]) {
    await user.type(screen.getByLabelText(label), value);
  }
  await user.click(button("提交结算复核"));
  await waitFor(() =>
    expect(result("settlementSave")).toEqual({
      id: change.id,
      revision: 0,
      basis: draft.basis,
      start: "2026-06-01",
      cutoff: draft.cutoff,
      differenceReason: "",
      attendance: "核实",
      days: "",
      minutes: "60",
      fullDays: "",
      note: "",
      lines: [
        {
          kind: "earning",
          name: "工资",
          period: "2026-06",
          amount: "32.00",
          source: "A",
          quantity: "",
          unitPrice: "",
        },
      ],
      submit: true,
      requestId: expect.any(String),
    }),
  );
  expect(result("settlementPay")).toBeUndefined();
});

it("does not allow reviewing one's own settlement", async () => {
  const { user } = show(
    { ...change, settlementStage: "pending" },
    { ...draft, own: true, stage: "pending", canEdit: false },
  );
  await user.click(button("查看结算单"));
  expect(await screen.findByText(/本人提交/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "复核通过" })).toBeNull();
});

const receipt = {
  day: "2026-07-02",
  amount: "60.00",
  reference: "P1",
  actor: "李华",
  at: "2026-07-02T10:00:00Z",
};
it("keeps partial payment visible during re-review and prohibits adjustments before departure", async () => {
  const { user } = show(
    { ...change, settlementStage: "pending" },
    {
      ...draft,
      stage: "pending",
      canEdit: false,
      canPay: false,
      net: "100.00",
      paid: "60.00",
      due: "40.00",
      payments: [receipt],
    },
  );
  await user.click(button("查看结算单"));
  expect(await screen.findByText("部分付款")).toBeVisible();
  expect(screen.queryByText("已付清")).toBeNull();
  expect(screen.queryByRole("button", { name: "登记实际付款" })).toBeNull();
  expect(screen.queryByRole("button", { name: "登记补发或冲正" })).toBeNull();
});
it("shows existing adjustment vouchers without exposing an ungranted action", async () => {
  session.permissions = ["hr.settlement.get"];
  const { user } = show(
    { ...change, status: "applied" },
    {
      ...draft,
      stage: "approved",
      canEdit: false,
      adjustments: [{ ...receipt, kind: "reversal", note: "纠正凭证" }],
      history: [{ ...receipt, action: "adjust", note: "P1" }],
    },
  );
  await user.click(button("查看结算单"));
  expect(await screen.findByText("纠正凭证")).toBeVisible();
  expect(screen.getByText("冲正")).toBeVisible();
  expect(screen.queryByRole("button", { name: "登记补发或冲正" })).toBeNull();
});
it.each(["supplement", "reversal"])(
  "links a %s voucher to the approved settlement without rewriting payments",
  async (kind) => {
    session.permissions = ["hr.settlement.get", "hr.settlement.adjust"];
    const { user } = show(
      { ...change, status: "applied" },
      {
        ...draft,
        stage: "approved",
        canEdit: false,
        revision: 7,
        net: "60.00",
        paid: "60.00",
        payments: [receipt],
      },
    );
    await user.click(button("查看结算单"));
    expect(await screen.findByText("已付清")).toBeVisible();
    await user.click(button("登记补发或冲正"));
    await user.selectOptions(screen.getByLabelText("调整类型"), kind);
    changeDate("凭证日期", "2026-07-07");
    await user.type(screen.getByLabelText("金额（元）"), "15.00");
    await user.type(screen.getByLabelText("调整凭证"), "C7");
    await user.click(button("登记补发或冲正"));
    expect(result("settlementAdjust")).toBeUndefined();
    await user.type(screen.getByLabelText("调整原因"), "核对差额");
    await user.click(button("登记补发或冲正"));
    await waitFor(() =>
      expect(result("settlementAdjust")).toEqual({
        id: change.id,
        revision: 7,
        kind,
        day: "2026-07-07",
        amount: "15.00",
        reference: "C7",
        note: "核对差额",
        requestId: expect.any(String),
      }),
    );
    expect(emit.mock.calls.map(([event]) => event)).toEqual([
      "settlementGet",
      "settlementAdjust",
      "reload",
    ]);
  },
);

it.each([
  ["复核通过", true],
  ["退回修改", false],
] as const)(
  "reviews another preparer's statement (%s) and leaves payment separate",
  async (label, approve) => {
    const { user } = show(
      { ...change, settlementStage: "pending" },
      { ...draft, stage: "pending", revision: 3, canEdit: false },
    );
    await user.click(button("查看结算单"));
    await user.click(await screen.findByRole("button", { name: label }));
    await user.type(screen.getByLabelText("复核意见"), "意见");
    await user.click(button(label));
    await waitFor(() =>
      expect(result("settlementReview")).toEqual({
        id: change.id,
        revision: 3,
        approve,
        note: "意见",
        requestId: expect.any(String),
      }),
    );
    expect(emit.mock.calls.map(([key]) => key)).toEqual([
      "settlementGet",
      "settlementReview",
      "reload",
    ]);
  },
);

it("records a separate partial payment after departure without touching membership", async () => {
  const { user } = show(
    { ...change, status: "applied", wecom: { ...wecom, state: "removed" } },
    {
      ...draft,
      canEdit: false,
      canPay: true,
      stage: "approved",
      revision: 4,
      gross: "120.50",
      net: "120.50",
      due: "120.50",
    },
  );
  await user.click(button("查看结算单"));
  expect(await screen.findByText("待付款")).toBeVisible();
  await user.click(await screen.findByRole("button", { name: "登记实际付款" }));
  changeDate("实际支付日", "2026-07-05");
  await user.type(screen.getByLabelText("金额（元）"), "100.50");
  await user.type(screen.getByLabelText("付款凭证"), "RECEIPT");
  await user.click(button("登记实际付款"));
  await waitFor(() =>
    expect(result("settlementPay")).toEqual({
      id: change.id,
      revision: 4,
      day: "2026-07-05",
      amount: "100.50",
      reference: "RECEIPT",
      requestId: expect.any(String),
    }),
  );
  expect(emit.mock.calls.map(([key]) => key)).toEqual([
    "settlementGet",
    "settlementPay",
    "reload",
  ]);
});
