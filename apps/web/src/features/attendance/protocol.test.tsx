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
import { blankGroup, newRule } from "./rules/model";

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
  (item) => item.id === "attendance" && item.version === "1.2.1",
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
    "/attendance/settings/checkin/:id/revisions",
    "/attendance/settings/checkin/new",
    "/attendance/settings/checkin/:id/edit",
    "/attendance/settings/checkin/:id/view",
    "/attendance/settings/checkin/:id/revisions/:revision",
  ]);
  expect(current.navigation?.map((item) => item.pageId)).toEqual([
    "attendance.self",
    "attendance.workbench",
    "attendance.settings",
  ]);
  expect(JSON.stringify(current)).not.toMatch(
    /attendance\.(request|device|coverage)\.|attendance\.policy\.(list|save|disable)|(hourly|monthly)\.confirm|previewId/,
  );
});

const rulesPath = "/attendance/settings/checkin";
const ruleGrants = [
  "attendance.settings.open",
  "attendance.policy.people",
  "attendance.policy.departments",
  ...["list", "save", "get", "revisions", "references", "members"].map(
    (k) => "attendance.checkinRule." + k,
  ),
];
const selected = { id: 44, name: "Mira · E0044" };
const morningRule = {
  id: 6,
  name: "Morning",
  grouptype: 1,
  revision: 3,
  scopeName: "1 / 0",
  timeSummary: "09:00–17:00",
  updatedAt: "2026-12-01T09:00:00Z",
};
function localRuleData(name: string) {
  if (name === "attendance.checkinRule.list")
    return { ...page, items: [morningRule] };
  if (name === "attendance.checkinRule.revisions")
    return {
      ...page,
      items: [
        { revision: 3, author: "Robin", updatedAt: "2026-12-01T09:00:00Z" },
      ],
    };
  if (
    name === "attendance.policy.people" ||
    name === "attendance.checkinRule.references"
  )
    return { ...page, items: [selected] };
  if (name === "attendance.checkinRule.get") {
    const config = {
      ...newRule(),
      groupname: "Morning",
      checkindate: [blankGroup()],
      range: { userid: [44], party_id: [], tagid: [] },
      wifimac_infos: [{ wifiname: "Office", wifimac: "10:02:03:04:05:06" }],
    };
    return { id: 6, revision: 3, config };
  }
  return { ...page, total: 0, items: [] };
}
it("opens the new rule in settings without inheriting legacy authoring grants", async () => {
  const user = userEvent.setup();
  mount("/attendance/settings?tab=rules&dialog=edit", localRuleData, [
    ...ruleGrants.filter((grant) => grant !== "attendance.checkinRule.save"),
    "attendance.policy.list",
    "attendance.policy.save",
    "attendance.policy.disable",
    "attendance.policy.jobs",
    "attendance.wecom.ruleGroups",
  ]);
  const name = await screen.findByText("Morning");
  expect(screen.getByText("考勤规则")).toBeVisible();
  expect(screen.getByText("固定时间上下班")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByRole("button", { name: "上下班规则" })).toBeNull();
  expect(screen.queryByRole("button", { name: "新增规则" })).toBeNull();
  expect(screen.queryByRole("button", { name: "新建上下班规则" })).toBeNull();
  expect(
    api.read.mock.calls
      .map(([capability]) => capability)
      .filter((capability) => capability.startsWith("attendance.")),
  ).toEqual(["attendance.checkinRule.list"]);
  await user.click(name);
  const view = within(
    await screen.findByRole("dialog", { name: "查看上下班规则" }),
  );
  expect(await view.findByDisplayValue("Morning")).toHaveAttribute("readonly");
  expect(view.queryByRole("button", { name: "保存规则" })).toBeNull();
  await user.click(view.getByRole("button", { name: "关闭" }));
  expect(await screen.findByText("Morning")).toBeVisible();
  expect(screen.getByRole("tab", { name: "规则与日历" })).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

it("applies server search and rule pagination independently of the calendar", async () => {
  const user = userEvent.setup();
  await changeLanguage("en", false);
  mount(
    "/attendance/settings?tab=rules&rulePage=2&rulePageSize=10&page=7&pageSize=50",
    (name: string) =>
      name === "attendance.checkinRule.list"
        ? { ...localRuleData(name), page: 2, pageSize: 10, total: 23 }
        : localRuleData(name),
    [...ruleGrants, "attendance.calendar.entries"],
  );
  const latest = (capability: string) =>
    api.read.mock.calls.filter(([name]) => name === capability).at(-1)?.[1];
  expect(await screen.findByText("Morning")).toBeVisible();
  expect(screen.getByText("Page 2 of 3")).toBeVisible();
  expect(latest("attendance.checkinRule.list")).toMatchObject({
    page: 2,
    pageSize: 10,
  });
  await user.type(screen.getByRole("textbox"), "Morn");
  await waitFor(() =>
    expect(latest("attendance.checkinRule.list")).toMatchObject({
      keyword: "Morn",
      pageSize: 10,
    }),
  );
  expect(screen.getByText("Page 1 of 3")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "View work calendar" }));
  await waitFor(() =>
    expect(latest("attendance.calendar.entries")).toMatchObject({
      page: 7,
      pageSize: 50,
    }),
  );
  expect(latest("attendance.calendar.entries")).not.toHaveProperty("keyword");
});

it("opens a local rule from settings and saves a single complete draft without contacting WeCom", async () => {
  const user = userEvent.setup();
  mount("/attendance/settings", localRuleData, ruleGrants);
  expect(await screen.findByText("考勤规则")).toBeVisible();
  await user.click(
    await screen.findByRole("button", { name: "新建上下班规则" }),
  );
  const form = within(
    await screen.findByRole("dialog", { name: "新建上下班规则" }),
  );
  await user.click(form.getByRole("button", { name: "保存规则" }));
  expect(form.getByRole("alert")).toHaveTextContent("规则名称");
  fireEvent.change(form.getByLabelText("规则名称", { selector: "input" }), {
    target: { value: "Office" },
  });
  await user.click(form.getByRole("button", { name: "添加打卡人员" }));
  const picker = within(
    await screen.findByRole("dialog", { name: "打卡人员" }),
  );
  await user.click(await picker.findByText(selected.name));
  await user.click(picker.getByRole("button", { name: "确定" }));
  const time = within(form.getByRole("group", { name: "打卡时间" }));
  await user.click(time.getByRole("button", { name: "添加" }));
  const timeDialog = within(
    await screen.findByRole("dialog", { name: "打卡时间" }),
  );
  await user.click(timeDialog.getByRole("button", { name: "保存" }));
  const wifi = within(form.getByRole("group", { name: "打卡WiFi" }));
  await user.click(wifi.getByRole("button"));
  const wifiDialog = within(
    await screen.findByRole("dialog", { name: "添加打卡WiFi" }),
  );
  fireEvent.change(
    wifiDialog.getByLabelText("WiFi名称", { selector: "input" }),
    { target: { value: "Office" } },
  );
  fireEvent.change(
    wifiDialog.getByLabelText("WiFi的MAC地址", { selector: "input" }),
    { target: { value: "10:02:03:04:05:06" } },
  );
  await user.click(wifiDialog.getByRole("button", { name: "保存" }));
  expect(api.execute).not.toHaveBeenCalled();
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: 6, revision: 1 },
  });
  await user.click(form.getByRole("button", { name: "保存规则" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.checkinRule.save",
    "1.0.0",
    {
      config: expect.objectContaining({
        groupname: "Office",
        grouptype: 1,
        range: { userid: [44], party_id: [], tagid: [] },
        checkindate: [
          expect.objectContaining({
            checkintime: [
              expect.objectContaining({
                work_sec: 32400,
                remind_work_sec: 31800,
              }),
            ],
          }),
        ],
        wifimac_infos: [{ wifiname: "Office", wifimac: "10:02:03:04:05:06" }],
        timezone: "Asia/Shanghai",
        ot_info_v2: newRule().ot_info_v2,
      }),
    },
  ]);
  expect(await screen.findByText("考勤规则")).toBeVisible();
  expect(screen.getByRole("tab", { name: "规则与日历" })).toBeVisible();
  expect(
    screen.getByText("上下班规则仅保存在本地，尚未用于考勤计算。"),
  ).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.read.mock.calls.some(([name]) => name.includes("wecom"))).toBe(
    false,
  );
}, 20000);
it("locks a saved time zone and retains the revision and changes when a save fails", async () => {
  const user = userEvent.setup();
  mount(rulesPath + "/6/edit", localRuleData, ruleGrants);
  const form = within(
    await screen.findByRole("dialog", { name: "编辑上下班规则" }),
  );
  const name = await form.findByDisplayValue("Morning");
  fireEvent.change(name, { target: { value: "Revised" } });
  api.execute.mockResolvedValue({ status: "failed", errorCode: "conflict" });
  await user.click(form.getByRole("button", { name: "保存规则" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0][2]).toMatchObject({
    id: 6,
    expectedRevision: 3,
    config: {
      groupname: "Revised",
      timezone: "Asia/Shanghai",
      range: { userid: [44], party_id: [], tagid: [] },
    },
  });
  expect(name).toHaveValue("Revised");
  await user.click(form.getByRole("button", { name: "取消" }));
  const dialog = within(
    await screen.findByRole("dialog", { name: "放弃修改" }),
  );
  await user.click(dialog.getByRole("button", { name: "取消" }));
  expect(name).toHaveValue("Revised");
  await user.click(form.getByRole("button", { name: "取消" }));
  await user.click(await screen.findByRole("button", { name: "放弃" }));
  expect(await screen.findByText("考勤规则")).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
});
it("opens history read-only and returns through the revisions to settings", async () => {
  const user = userEvent.setup();
  mount("/attendance/settings?tab=rules", localRuleData, ruleGrants);
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "修订记录" }));
  expect(await screen.findByText("Robin")).toBeVisible();
  await user.click(
    screen.getByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: "查看上下班规则" }),
  );
  const form = within(
    await screen.findByRole("dialog", { name: "规则历史版本" }),
  );
  expect(await form.findByDisplayValue("Morning")).toHaveAttribute("readonly");
  expect(form.queryByRole("button", { name: "保存规则" })).toBeNull();
  expect(
    api.read.mock.calls.find(
      ([name]) => name === "attendance.checkinRule.get",
    )?.[1],
  ).toMatchObject({ id: 6, revision: 3 });
  await user.click(form.getByRole("button", { name: "关闭" }));
  expect(await screen.findByText("Robin")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "返回考勤规则" }));
  expect(await screen.findByText("Morning")).toBeVisible();
  expect(screen.getByRole("tab", { name: "规则与日历" })).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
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
    api.read.mock.calls.some(([name]) =>
      /^attendance\.(policy|checkinRule)\./.test(name),
    ),
  ).toBe(false);
});

it("shows the rules and work calendar independently of sync grants", async () => {
  const user = userEvent.setup();
  await changeLanguage("en", false);
  mount(
    "/attendance/settings",
    localRuleData,
    [
      "attendance.settings.open",
      "attendance.checkinRule.list",
      "attendance.calendar.entries",
      "attendance.calendar.revise",
    ],
    current,
  );
  expect(
    await screen.findByRole("tab", { name: "Rules and calendar" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "New check-in rule" }),
  ).not.toBeInTheDocument();
  expect(await screen.findByText("Morning")).toBeVisible();
  expect(
    api.read.mock.calls.some(
      ([name]) => name === "attendance.calendar.entries",
    ),
  ).toBe(false);
  await user.click(screen.getByRole("button", { name: "View work calendar" }));
  expect(
    await screen.findByRole("button", { name: "Add calendar entry" }),
  ).toBeVisible();
  expect(screen.queryByText("Morning")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Back to rules" }));
  expect(await screen.findByText("Morning")).toBeVisible();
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

it("revises a rule from the only settings list and reloads it with the original scope", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance/settings?tab=rules",
    (name: string) => {
      if (
        name === "attendance.checkinRule.list" &&
        api.execute.mock.calls.length
      ) {
        return {
          ...page,
          items: [{ ...morningRule, name: "Revised", revision: 4 }],
        };
      }
      return localRuleData(name);
    },
    [
      ...ruleGrants,
      "attendance.policy.list",
      "attendance.policy.disable",
      "attendance.policy.save",
      "attendance.batch.list",
    ],
  );
  expect(await screen.findByText("Morning")).toBeVisible();
  expect(screen.getByRole("tab", { name: "数据同步" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "新增规则" })).toBeNull();
  await user.click(
    screen.getByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  expect(screen.queryByRole("menuitem", { name: "停用规则" })).toBeNull();
  expect(screen.queryByRole("menuitem", { name: "修订规则" })).toBeNull();
  await user.click(
    await screen.findByRole("menuitem", { name: "编辑上下班规则" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "编辑上下班规则" }),
  );
  fireEvent.change(await dialog.findByDisplayValue("Morning"), {
    target: { value: "Revised" },
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: 6, revision: 4 },
  });
  await user.click(dialog.getByRole("button", { name: "保存规则" }));
  expect(await screen.findByText("Revised")).toBeVisible();
  expect(screen.getByRole("tab", { name: "规则与日历" })).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.checkinRule.save",
    "1.0.0",
    {
      id: 6,
      expectedRevision: 3,
      config: expect.objectContaining({
        groupname: "Revised",
        range: { userid: [44], party_id: [], tagid: [] },
      }),
    },
  ]);
  expect(
    api.read.mock.calls.some(([name]) => name === "attendance.policy.list"),
  ).toBe(false);
});
