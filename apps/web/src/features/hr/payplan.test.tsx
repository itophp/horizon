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
import { MemoryRouter, Routes, Route } from "react-router";
import { readFileSync } from "node:fs";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { PayPlanEditor } from "./payplan";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({
  permissions: [] as string[],
  read: vi.fn(),
  execute: vi.fn(),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: session.read,
  runtimeExecute: session.execute,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 15, memberships: [] },
    permissions: session.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_: string, fallback: unknown) => fallback,
  }),
}));
const trial = {
  token: "digest",
  sample: {
    rate: "7200",
    quantity: "23",
    fullDays: "23",
    lines: [{ rate: "8", quantity: "22.5" }],
  },
  amounts: ["180.00"],
  base: "7200.00",
  gross: "7380.00",
  deduction: "0.00",
  net: "7380.00",
  employer: "0.00",
};
const plan = {
  id: "7",
  revision: 1,
  version: 3,
  code: "A",
  name: "销售部薪资",
  payer: "销售公司",
  payerId: 12,
  basis: "monthly",
  rounding: "halfUp",
  cost: "销售部",
  incentive: "included",
  effectiveDate: "2025-01-01",
  stage: "pending",
  own: false,
  due: true,
  latest: true,
  items: [
    {
      code: "MEAL",
      name: "餐补",
      kind: "allowance",
      source: "attendance",
      unit: "day",
      visible: true,
    },
  ],
  trial,
};

const emit = vi.fn<RuntimeProps["emit"]>();
const events = [
  "payerOptions",
  "preview",
  "request",
  "open",
  "decide",
  "apply",
  "reload",
];

function mount(data: unknown) {
  const client = new QueryClient();
  const view = (value: unknown) => (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <PayPlanEditor
            data={value}
            props={{}}
            readOnly={false}
            emit={emit}
            events={events}
          />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  const mounted = render(view(data));
  return {
    user: userEvent.setup(),
    update: (value: unknown) => mounted.rerender(view(value)),
  };
}

beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.payer.options",
    "hr.payPlan.get",
    "hr.payPlan.preview",
    "hr.payPlan.request",
    "hr.payPlan.review",
    "hr.payPlan.apply",
  ];
  emit.mockReset().mockImplementation((event, _, options) => {
    if (event === "preview") options?.onResult?.(trial);
    else if (event === "payerOptions")
      options?.onResult?.({
        items: [{ id: 12, code: "SALES", label: "销售公司", active: true }],
      });
    else if (["request", "apply", "decide"].includes(event))
      options?.onResult?.({ id: "8", revision: 1 });
  });
});

it("preserves scope and rates for a revision, and requires a new sample after editing", async () => {
  const { user } = mount(plan);
  await user.click(screen.getByRole("button", { name: "新建版本" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByLabelText("方案编码")).toHaveAttribute("readonly");
  expect(dialog.getByLabelText("发薪主体")).toHaveValue(plan.payer);
  expect(dialog.getByRole("checkbox", { name: "工资条展示" })).toBeChecked();
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: "2025-02-01" },
  });
  await user.click(dialog.getByRole("button", { name: "试算" }));
  expect(await dialog.findByText("餐补 · 8 × 22.5")).toBeVisible();
  const definition = {
    payerId: 12,
    baseVersion: 3,
    code: plan.code,
    name: plan.name,
    cost: plan.cost,
    effectiveDate: "2025-02-01",
    basis: plan.basis,
    incentive: plan.incentive,
    rounding: plan.rounding,
    items: plan.items,
    sample: trial.sample,
  };
  expect(emit.mock.calls[0].slice(0, 2)).toEqual(["preview", { definition }]);
  await user.click(dialog.getByRole("button", { name: "修改方案" }));
  expect(dialog.queryByRole("button", { name: "提交复核" })).toBeNull();
  await user.click(dialog.getByRole("button", { name: "试算" }));
  await user.click(await dialog.findByRole("button", { name: "提交复核" }));
  await waitFor(() => expect(emit).toHaveBeenCalledWith("open", { id: "8" }));
  expect(emit.mock.calls[2].slice(0, 2)).toEqual([
    "request",
    { definition, token: "digest", requestId: expect.any(String) },
  ]);
});

it("separates reviewers and restricts activation by decision and effective date", async () => {
  const { user, update } = mount({ ...plan, own: true });
  expect(screen.queryByRole("button", { name: "复核" })).toBeNull();
  update(plan);
  await user.click(screen.getByRole("button", { name: "复核" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("button", { name: "复核" }));
  expect(emit).not.toHaveBeenCalled();
  await user.selectOptions(dialog.getByLabelText("复核结果"), "approve");
  await user.click(dialog.getByRole("button", { name: "复核" }));
  await waitFor(() => expect(emit).toHaveBeenCalledWith("reload"));
  expect(emit.mock.calls[0][1]).toEqual({
    id: "7",
    revision: 1,
    note: "",
    approve: true,
    requestId: expect.any(String),
  });
  update({ ...plan, revision: 2, stage: "approved", due: false });
  expect(screen.queryByRole("button", { name: "确认生效" })).toBeNull();
  update({ ...plan, revision: 2, stage: "approved" });
  await user.click(screen.getByRole("button", { name: "确认生效" }));
  const apply = within(await screen.findByRole("dialog"));
  await user.click(apply.getByRole("button", { name: "确认生效" }));
  await waitFor(() => expect(emit.mock.calls[2][0]).toBe("apply"));
});

it("removes monthly incentive and denominator for a daily basis", async () => {
  const { user } = mount(plan);
  await user.click(screen.getByRole("button", { name: "新建版本" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.selectOptions(dialog.getByLabelText("基础工资口径"), "daily");
  expect(dialog.queryByText("月标内浮动")).toBeNull();
  expect(dialog.queryByLabelText("全月应计日")).toBeNull();
  expect(dialog.getByLabelText("绩效挂薪")).toHaveValue("");
  await user.click(dialog.getByRole("button", { name: "添加工资项" }));
  expect(dialog.getAllByLabelText("项目名称")).toHaveLength(2);
});

it("does not offer edits without the independent request permission", () => {
  session.permissions = [
    "hr.payPlan.get",
    "hr.payPlan.preview",
    "hr.payer.options",
  ];
  mount(plan);
  expect(screen.queryByRole("button", { name: "新建版本" })).toBeNull();
  expect(screen.queryByRole("button", { name: "复核" })).toBeNull();
  expect(emit).not.toHaveBeenCalled();
});

it("binds the payer, sample and new plan to their runtime actions and opens the submitted version", async () => {
  const apps = JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[];
  const app = apps.find((a) => a.id === "hr")!.protocol!;
  const user = userEvent.setup();
  session.permissions.push("hr.payPlan.list");
  const result = {
    ...trial,
    amounts: [],
    sample: { ...trial.sample, lines: [] },
    gross: "7200.00",
    net: "7200.00",
  };
  session.read.mockImplementation(async (name: string) =>
    name === "hr.payPlan.list"
      ? {
          items: [],
          page: 1,
          pageSize: 20,
          total: 0,
          pending: 0,
          approved: 0,
          effective: 0,
        }
      : name === "hr.payPlan.get"
        ? {
            ...plan,
            items: [],
            trial: result,
            version: 1,
            own: true,
            author: "薪酬专员",
            createdAt: "2025-01-01T00:00:00Z",
          }
        : { columns: [] },
  );
  session.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "hr.payer.options"
        ? {
            items: [{ id: 12, code: "SALES", label: "销售公司", active: true }],
          }
        : name === "hr.payPlan.preview"
          ? result
          : { id: "7", revision: 1 },
  }));
  render(
    <MemoryRouter initialEntries={["/hr/pay-plans"]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <Routes>
            {app.pages
              .filter((page) => page.route.startsWith("/hr/pay-plans"))
              .map((page) => (
                <Route
                  key={page.id}
                  path={page.route}
                  element={
                    <ProtocolPage
                      application={app}
                      page={page}
                      invocation={{
                        applicationId: app.id,
                        pageId: page.id,
                        metadataVersion: "1",
                        applicationVersion: app.version,
                        definitionDigest: "a".repeat(64),
                        installationRevision: 1,
                        catalogRevision: 1,
                      }}
                    />
                  }
                />
              ))}
          </Routes>
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  await user.click(await screen.findByRole("button", { name: "新建方案" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("combobox", { name: "发薪主体" }));
  await user.click(
    await screen.findByRole("option", { name: "销售公司 · SALES" }),
  );
  for (const [label, value] of [
    ["方案编码", plan.code],
    ["方案名称", plan.name],
    ["成本归属", plan.cost],
    ["生效日期", plan.effectiveDate],
  ]) {
    fireEvent.change(dialog.getByLabelText(label), { target: { value } });
  }
  for (const [label, value] of [
    ["基础工资口径", plan.basis],
    ["绩效挂薪", plan.incentive],
    ["逐项舍入到分", plan.rounding],
  ])
    await user.selectOptions(dialog.getByLabelText(label), value);
  for (const [label, value] of [
    ["月标准（元）", "7200"],
    ["有效天数", "23"],
    ["全月应计日", "23"],
  ])
    fireEvent.change(dialog.getByLabelText(label), { target: { value } });
  await user.click(dialog.getByRole("button", { name: "试算" }));
  await user.click(await dialog.findByRole("button", { name: "提交复核" }));
  expect(await screen.findByText("等待另一位授权人复核")).toBeVisible();
  const request = session.execute.mock.calls.find(
    ([name]) => name === "hr.payPlan.request",
  )!;
  expect(request[2]).toMatchObject({
    token: "digest",
    definition: {
      payerId: 12,
      baseVersion: 0,
      items: [],
      sample: result.sample,
    },
  });
  expect(request[3]).toEqual(expect.any(String));
  expect(request[5]).toMatchObject({
    pageId: "hr.payPlans",
    applicationId: "hr",
  });
  expect(
    session.read.mock.calls
      .find(([name]) => name === "hr.payPlan.get")
      ?.slice(0, 2),
  ).toEqual(["hr.payPlan.get", { id: "7" }]);
});
