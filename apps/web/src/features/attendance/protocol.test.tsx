import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  within,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Routes, Route } from "react-router";
import { it, beforeEach, expect, vi } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { i18n, changeLanguage } from "@/i18n";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  execute: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 7, memberships: [] },
    permissions: api.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_: string, fallback: unknown) => fallback,
  }),
}));

const apps = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const current = apps.find(
  (item) => item.id === "attendance" && item.version === "1.1.0",
)!.protocol!;

function mount(
  path: string,
  data: unknown,
  permissions: string[] = [],
  app = current,
) {
  api.permissions = permissions;
  api.read.mockImplementation(async (name: string) =>
    name === "application.runtime.tableColumns.read"
      ? {
          canManageGlobal: false,
          canGenerate: false,
          canSuggest: false,
          global: { revision: 0, hidden: [], columns: [] },
          personal: { revision: 0, hidden: [], columns: [] },
        }
      : typeof data === "function"
        ? data(name)
        : data,
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            {app.pages.map((page) => (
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
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

const day = { date: "2026-12-11" };
const page = { page: 1, pageSize: 20, total: 1 };
const period = { month: "2026-11", latestMonth: "2026-12" };

beforeEach(async () => {
  vi.resetAllMocks();
  api.execute.mockResolvedValue({ status: "succeeded", data: { id: 7 } });
  await changeLanguage("zh-CN", false);
});

const resultDay = {
  id: "10",
  employeeNo: "E023",
  displayName: "Robin",
  department: "Production",
  date: day.date,
  payType: "monthly",
  punches: "08:40 17:20",
  issue: "pending",
  workIntervals: "08:40–12:00, 13:00–17:20",
  actual: "7:40",
  lateDuration: "0:40",
  earlyDuration: "0:10",
  reviewHours: "0:00",
  usedExtra: "0:00",
  offset: "0:00",
  normal: "7:40",
  extra: "0:00",
  leave: "0:30",
  outing: "",
  corrections: "",
  ruleName: "Workshop",
  remind: false,
};
const report = {
  ...period,
  items: [
    {
      id: "7",
      employeeNo: "E023",
      displayName: "Robin",
      department: "Production",
      month: period.month,
      payType: "monthly",
      days: "19.5",
      target: "8:00",
      saturdays: "11:00",
      hours: "166:30",
      normal: "156:00",
      extra: "10:30",
      personal: "4:00",
      offset: "3:30",
      net: "0:30",
      remaining: "0:00",
      leave: "0.5",
      balances: "2026-07-04 – 2027-07-03",
      billable: "7:00",
      confirmation: "pending",
      fullAttendance: "no",
      basis: "a".repeat(64),
      difference: "",
      ruleName: "Day",
    },
  ],
};

it("uses only the current three menus and excludes legacy application and manual review paths", () => {
  expect(current.pages.map((item) => item.route)).toEqual([
    "/attendance",
    "/attendance/workbench",
    "/attendance/settings",
  ]);
  expect(current.navigation?.map((item) => item.pageId)).toEqual(
    current.pages.map((item) => item.id),
  );
  expect(JSON.stringify(current)).not.toMatch(
    /attendance\.(request|device|coverage)\.|(hourly|monthly)\.confirm|previewId/,
  );
});

it("opens personal day evidence without loading applications, monthly data or a missing-punch inbox", async () => {
  const user = userEvent.setup();
  mount("/attendance", { ...page, items: [resultDay] }, [], current);
  expect(await screen.findByText("待同步")).toBeVisible();
  expect(screen.queryByText("待核对打卡")).not.toBeInTheDocument();
  expect(screen.queryByText("我的考勤申请")).not.toBeInTheDocument();
  expect(screen.getByRole("tab", { name: "我的月报" })).toBeVisible();
  expect(
    api.read.mock.calls
      .filter(([name]) => name.startsWith("attendance."))
      .map(([name]) => name),
  ).toEqual(["attendance.day.mine"]);
  await user.click(screen.getByText(resultDay.date));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(resultDay.workIntervals)).toBeVisible();
  expect(dialog.getByText("Workshop")).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

it("shows original and net leave and confirms the displayed report revision", async () => {
  const user = userEvent.setup();
  const { month, latestMonth, items } = report;
  mount(
    "/attendance?tab=report&month=2026-11",
    (name: string) =>
      name === "attendance.report.mine"
        ? { month, latestMonth, items }
        : { ...page, items: [], total: 0 },
    [],
    current,
  );
  expect(await screen.findByText("166:30")).toBeVisible();
  expect(screen.getByText("加班计费时长")).toBeVisible();
  await user.click(screen.getByText("3:30"));
  const detail = within(await screen.findByRole("dialog"));
  expect(detail.getByText("4:00")).toBeVisible();
  expect(detail.getByText("0:30")).toBeVisible();
  await user.keyboard("{Escape}");
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  await user.click(
    screen.getByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "确认月报" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.report.confirm",
    "1.0.0",
    { month, basis: items[0].basis },
  ]);
});

it("limits payroll access to review and keeps payable overtime off hourly results", async () => {
  const { month, latestMonth } = report;
  mount(
    "/attendance/workbench?tab=staff",
    { month, latestMonth, items: [{ ...report.items[0], payType: "hourly" }] },
    ["attendance.workbench.open", "attendance.report.list"],
    current,
  );
  expect(await screen.findByText("166:30")).toBeVisible();
  expect(screen.queryByText("加班计费时长")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("tab", { name: "人员考勤" }),
  ).not.toBeInTheDocument();
  expect(screen.queryByText("月报异议")).not.toBeInTheDocument();
  expect(
    api.read.mock.calls
      .filter(([name]) => name.startsWith("attendance."))
      .map(([name]) => name),
  ).toEqual(["attendance.report.list"]);
});

it("submits the questioned date and report basis without a request workflow", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance?tab=report&month=2026-11",
    (name: string) =>
      name === "attendance.report.mine"
        ? report
        : { ...page, items: [], total: 0 },
    [],
    current,
  );
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "提出异议" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("考勤日期"), {
    target: { value: "2026-11-09" },
  });
  await user.type(
    dialog.getByRole("textbox", { name: /说明与依据/ }),
    "Please check the clock-out time",
  );
  await user.click(dialog.getByRole("button", { name: "提出异议" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.feedback.create",
    "1.0.0",
    {
      date: "2026-11-09",
      reason: "Please check the clock-out time",
      basis: report.items[0].basis,
    },
  ]);
});

it("shortens only effective leave using the displayed employee and evidence", async () => {
  const user = userEvent.setup();
  const leaveBasis = "c".repeat(64);
  mount(
    "/attendance/workbench?tab=staff",
    {
      ...page,
      items: [{ ...resultDay, employeeId: 23, leaveBasis, returnable: true }],
    },
    [
      "attendance.workbench.open",
      "attendance.day.list",
      "attendance.leave.shorten",
    ],
    current,
  );
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "办理销假" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByDisplayValue("Robin")).toBeDisabled();
  fireEvent.change(dialog.getByLabelText("实际返岗时间"), {
    target: { value: "11:30" },
  });
  await user.click(dialog.getByRole("button", { name: "办理销假" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.leave.shorten",
    "1.0.0",
    { employeeId: 23, date: day.date, endTime: "11:30", basis: leaveBasis },
  ]);
});

it("uses HRM read-only collection without exposing settings editing or a file import", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance/settings?tab=rules",
    { items: [], total: 0 },
    [
      "attendance.settings.open",
      "attendance.batch.list",
      "attendance.hrm.sync",
    ],
    current,
  );
  expect(await screen.findByRole("tab", { name: "数据同步" })).toBeVisible();
  expect(
    screen.queryByRole("tab", { name: "规则与日历" }),
  ).not.toBeInTheDocument();
  await user.click(
    await screen.findByRole("button", { name: "读取原 HRM 记录" }),
  );
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByText(/CSV/)).not.toBeInTheDocument();
  for (const label of ["起始日期", "截止日期"]) {
    fireEvent.change(dialog.getByLabelText(label), {
      target: { value: day.date },
    });
  }
  await user.click(dialog.getByRole("button", { name: "读取原 HRM 记录" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.hrm.sync",
    "1.0.0",
    { from: day.date, until: day.date },
  ]);
  expect(
    api.read.mock.calls.some(([name]) => name.startsWith("attendance.policy.")),
  ).toBe(false);
});

it("shows the rules and work calendar independently of sync grants", async () => {
  const user = userEvent.setup();
  await changeLanguage("en", false);
  mount(
    "/attendance/settings",
    (name: string) =>
      name === "attendance.policy.list"
        ? { items: [] }
        : { ...page, items: [], total: 0 },
    [
      "attendance.settings.open",
      "attendance.policy.list",
      "attendance.calendar.entries",
      "attendance.calendar.revise",
    ],
    current,
  );
  expect(
    await screen.findByRole("tab", { name: "Rules and calendar" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Add rule" }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "View work calendar" }));
  expect(
    await screen.findByRole("button", { name: "Add calendar entry" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("tab", { name: "Data sync" }),
  ).not.toBeInTheDocument();
});

it("reads WeCom differences only on demand and hides rule changes from sync readers", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance/settings?tab=sync",
    (name: string) =>
      name === "attendance.wecom.ruleCheck"
        ? {
            date: day.date,
            total: 1,
            items: [
              {
                id: "1",
                employeeNo: "E023",
                target: "Day",
                actual: "Evening",
                status: "different",
                detail: "hours",
              },
            ],
          }
        : { items: [], total: 0 },
    [
      "attendance.settings.open",
      "attendance.batch.list",
      "attendance.wecom.ruleCheck",
    ],
    current,
  );
  const wecom = await screen.findByRole("button", { name: "查看企微同步" });
  expect(
    api.read.mock.calls.some(([name]) => name === "attendance.wecom.ruleCheck"),
  ).toBe(false);
  await user.click(wecom);
  expect(await screen.findByText("工作时段不同")).toBeVisible();
  expect(screen.getByText("存在差异")).toBeVisible();
  expect(screen.queryByText("同步企微规则")).not.toBeInTheDocument();
  expect(api.execute).not.toHaveBeenCalled();
});

it("publishes a later revision of a disabled hourly rule with the original scope", async () => {
  const user = userEvent.setup();
  const inputs = {
    id: "18",
    name: "Workshop hours",
    effectiveDate: "2026-10-01",
    payType: "hourly",
    mode: "fixed",
    standardMinutes: 480,
    windows: "08:00-12:00,13:00-17:00",
    breaks: "12:00-13:00",
    weekend: "double",
    outingDays: 2,
    overtimeStart: "18:00",
    overtimeAfter: 0,
    flexibleUntil: "",
    mandatoryPay: false,
    paidOvertime: false,
    correctionDays: 5,
    correctionLimit: 0,
    extraCorrectionDays: 3,
    extraCorrectionLimit: 1,
    sharedLimit: false,
    freeCount: 0,
    gapMinutes: 3,
    employeeId: 23,
    departmentId: 0,
    jobId: 0,
    wecomGroupId: 0,
  };
  const policy = {
    ...inputs,
    employeeName: "Robin",
    departmentName: "",
    jobName: "",
    scopeName: "Robin (E023)",
    disabled: true,
    revision: 18,
  };
  mount(
    "/attendance/settings?tab=rules",
    (name: string) =>
      name === "attendance.policy.list"
        ? { items: [policy] }
        : { items: [], total: 0 },
    [
      "attendance.settings.open",
      "attendance.policy.list",
      "attendance.policy.disable",
      "attendance.policy.save",
      "attendance.wecom.ruleGroups",
    ],
    current,
  );
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  expect(
    screen.queryByRole("menuitem", { name: "停用规则" }),
  ).not.toBeInTheDocument();
  await user.click(await screen.findByRole("menuitem", { name: "修订规则" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByDisplayValue(policy.scopeName)).toBeDisabled();
  const effectiveDate = "2026-12-01";
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: effectiveDate },
  });
  await user.click(dialog.getByRole("button", { name: "工作与休息时段" }));
  expect(dialog.queryByText("计发加班费")).not.toBeInTheDocument();
  await user.click(dialog.getByRole("button", { name: "修订规则" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.policy.save",
    "1.0.0",
    { ...inputs, effectiveDate },
  ]);
});
