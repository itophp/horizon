import { useState } from "react";
import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { changeLanguage, i18n } from "@/i18n";
import { RuleTime } from "./time";
import { RulePreview } from "./directory";
import { stageMode } from "./time-model";
import { blankGroup, newRule, type CheckinRule } from "./model";
import { localDate } from "./time-dates";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 11 },
    permissions: [],
  }),
}));
const api = vi.hoisted(() => ({
  rosterMembers: vi.fn(),
  references: vi.fn(),
  calendarEntries: vi.fn(),
  listRules: vi.fn(),
  getRule: vi.fn(),
}));
vi.mock("./api", () => api);
beforeEach(async () => {
  await changeLanguage("zh-CN");
  vi.clearAllMocks();
  api.rosterMembers.mockResolvedValue([{ id: 2, name: "A01" }]);
});

function setup(initial = newRule(), readOnly = false, preview = false) {
  const user = userEvent.setup();
  let current = initial;
  function Editor() {
    const [value, setValue] = useState(initial);
    return (
      <RuleTime
        value={value}
        readOnly={readOnly}
        onChange={(patch) => {
          current = { ...value, ...patch };
          setValue(current);
        }}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <RulePreview.Provider value={preview}>
          <Editor />
        </RulePreview.Provider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const click = (name: string) =>
    user.click(screen.getByRole("button", { name }));
  const select = (name: string) =>
    user.click(screen.getByRole("radio", { name }));
  return { user, click, select, current: () => current };
}

it("stages weekly hours, independent flexibility, breaks and grace tiers in the local dialog", async () => {
  const { user, click, select, current } = setup();
  await click("添加");
  await click("双周重复");
  const first = within(screen.getByRole("group", { name: "第一周" }));
  await user.click(first.getByRole("checkbox", { name: "周六" }));
  await click("每周重复");
  await click("双周重复");
  await click("添加");
  await select("允许早到早走、晚到晚走");
  fireEvent.change(screen.getByLabelText("晚到晚走"), {
    target: { value: "20" },
  });
  await user.click(
    screen.getByRole("checkbox", { name: "下班晚走，次日可晚到" }),
  );
  expect(current().checkindate).toHaveLength(0);
  await click("保存");
  const row = current().checkindate[0];
  expect(row.biweekly.odd_workdays).toContain(6);
  expect(row.biweekly.even_workdays).not.toContain(6);
  expect(row.max_allow_arrive_late).toBe(1200);
  expect(row.flex_on_duty_time).toBe(0);
  expect(row.checkintime[0].rest_begin_time).toBe(43200);
  expect(row.late_rule.timerules).toHaveLength(1);
  await click("修改");
  fireEvent.change(screen.getByLabelText("第1段上班时间"), {
    target: { value: "10:20" },
  });
  await click("取消");
  expect(current().checkindate[0].checkintime[0].work_sec).toBe(32400);
});

it("allows entering midnight before selecting next day without corrupting the time windows", async () => {
  const { click, user, current } = setup();
  await click("添加");
  fireEvent.change(screen.getByLabelText("第1段下班时间"), {
    target: { value: "00:00" },
  });
  await user.click(
    screen.getByRole("checkbox", { name: "第1段下班时间为次日" }),
  );
  await click("保存");
  expect(current().checkindate[0].checkintime[0]).toMatchObject({
    off_work_sec: 86400,
    latest_off_work_sec: 100740,
  });
});

it("validates free-mode punch intervals inside the settings dialog", async () => {
  const { click, select, current } = setup();
  await select("自由上下班");
  await click("设置");
  await select("交替打卡一次");
  const interval = screen.getByRole("spinbutton", { name: "打卡间隔时间" });
  fireEvent.change(interval, { target: { value: "6" } });
  await click("保存");
  expect(screen.getByRole("alert")).toHaveTextContent("5 分钟");
  expect(current().offwork_interval_time).toBe(300);
  fireEvent.change(interval, { target: { value: "15" } });
  await click("保存");
  expect(current().checkin_method_type).toBe(1);
  expect(current().offwork_interval_time).toBe(900);
});

it("keeps the active mode only and restores unsaved fixed hours after switching back", async () => {
  const initial = newRule();
  initial.checkindate = [blankGroup()];
  const { select, current, user } = setup(initial);
  await user.click(screen.getByText("自由上下班"));
  expect(current().checkindate[0].checkintime).toEqual([]);
  expect(current().standard_work_duration).toBe(-1);
  expect(screen.queryByText("添加必须打卡日期")).toBeNull();
  fireEvent.change(
    screen.getByLabelText("打卡开始时间", { selector: "input" }),
    { target: { value: "00:00" } },
  );
  await select("固定时间上下班");
  expect(current().checkindate[0].checkintime[0].off_work_sec).toBe(61200);
  await select("自由上下班");
  expect(current().span_day_time).toBe(0);
});

it("holds multiple months including explicit rest and discards a later cancelled change", async () => {
  const initial = newRule();
  initial.range.userid = [2];
  const { select, click, current } = setup(initial);
  await select("按排班上下班");
  await click("编辑排班");
  const month = localDate(initial.timezone).slice(0, 7);
  const first = await screen.findByLabelText("A01 " + month + "-01 班次");
  fireEvent.change(first, { target: { value: "0" } });
  await click("下个月");
  const next = (screen.getByLabelText("选择月份") as HTMLInputElement).value;
  fireEvent.change(screen.getByLabelText("A01 " + next + "-01 班次"), {
    target: { value: "2" },
  });
  expect(current().roster).toHaveLength(0);
  await click("保存");
  expect(current().roster).toEqual([
    { employeeId: 2, date: month + "-01", schedule_id: 0 },
    { employeeId: 2, date: next + "-01", schedule_id: 2 },
  ]);
  await click("编辑排班");
  fireEvent.change(await screen.findByLabelText("A01 " + month + "-01 班次"), {
    target: { value: "" },
  });
  await click("取消");
  expect(current().roster).toHaveLength(2);
});

it("copies only time from the chosen local revision and preview never changes the parent", async () => {
  const original = blankGroup();
  original.checkintime[0].no_need_checkon = true;
  api.listRules.mockResolvedValue({
    items: [{ id: 9, revision: 4, name: "A", grouptype: 1 }],
    total: 1,
  });
  api.getRule.mockResolvedValue({
    config: {
      ...newRule(),
      checkindate: [original],
      groupname: "A",
      range: { userid: [4], party_id: [], tagid: [] },
    },
  });
  const { click, current, user } = setup();
  await click("添加");
  await click("从已有规则复制");
  await user.click(
    await screen.findByRole("button", { name: "A（固定时间上下班）" }),
  );
  await user.click(await screen.findByRole("button", { name: /周一.*09:00/ }));
  expect(current().checkindate).toHaveLength(0);
  await click("保存");
  expect(current().range.userid).toEqual([]);
  expect(current().groupname).toBe("");
  expect(current().checkindate[0].checkintime[0].no_need_checkon).toBe(true);
  expect(api.getRule).toHaveBeenCalledWith(9, 4, expect.any(AbortSignal));
});

it("rejects special dates that match an existing exception, showing the conflict without leaving the dialog", async () => {
  const { click, current } = setup();
  await click("添加无需打卡日期");
  fireEvent.change(screen.getByLabelText("开始日期"), {
    target: { value: "2030-06-15" },
  });
  await click("保存");
  await click("添加必须打卡日期");
  fireEvent.change(screen.getByLabelText("开始日期"), {
    target: { value: "2030-06-15" },
  });
  fireEvent.change(screen.getByRole("textbox", { name: "备注" }), {
    target: { value: "工作日" },
  });
  await click("保存");
  expect(screen.getByRole("alert")).toHaveTextContent("2030-06-15");
  expect(current().spe_offdays).toHaveLength(1);
  expect(current().spe_workdays).toHaveLength(0);
});

it("opens schedule previews without directory, calendar or rule requests", async () => {
  const initial = newRule();
  initial.range.userid = [2];
  const { click } = setup(
    {
      ...initial,
      ...stageMode(initial, 2, i18n.t),
      schedule_managers: [2],
    },
    true,
    true,
  );
  await click("查看排班");
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  for (const request of Object.values(api))
    expect(request).not.toHaveBeenCalled();
});

it("makes history read-only including time editing dialogs", async () => {
  const rule: CheckinRule = { ...newRule(), checkindate: [blankGroup()] };
  const { current, user } = setup(rule, true);
  const area = within(screen.getByRole("group", { name: "打卡时间" }));
  await user.click(area.getByRole("button", { name: "查看" }));
  expect(screen.getByLabelText("第1段上班时间")).toBeDisabled();
  expect(screen.getByLabelText("第1段最早上班打卡")).toBeDisabled();
  expect(screen.getByLabelText("上午开始")).toBeDisabled();
  expect(
    screen.queryByRole("button", { name: "保存" }),
  ).not.toBeInTheDocument();
  await user.click(screen.getAllByRole("button", { name: "关闭" })[0]);
  expect(current()).toEqual(rule);
});
