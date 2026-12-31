import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
  act,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider } from "react-router";
import { it, beforeEach, expect, vi } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { RuleDraft, RuleSection } from "./editor";
import { newRule, blankGroup } from "./model";
import { fieldSection, firstIssue, submission, updateRule } from "./draft";
import { midnight, localDate } from "./time-dates";
import { stageMode } from "./time-model";
import { RangePicker } from "./directory";

const mocks = vi.hoisted(() => ({ read: vi.fn() }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: mocks.read,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "test",
    account: { id: 1 },
    permissions: [
      "attendance.checkinRule.save",
      "attendance.policy.people",
      "attendance.policy.departments",
      "attendance.checkinRule.references",
    ],
  }),
}));
beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("zh-CN", false);
  mocks.read.mockResolvedValue({ items: [] });
});

it("submits only active controls and adjusts both reminders without mutating the draft", () => {
  const original = newRule();
  original.groupname = "  A ";
  original.checkindate = [blankGroup()];
  original.remind_before = 1200;
  original.remind_after = -1;
  original.type = 2;
  original.wifimac_infos = [{ wifiname: "A", wifimac: "00:11:22:33:44:55" }];
  original.allow_apply_offworkday = false;
  original.allow_apply_bk_cnt = 7;
  const config = submission(original);
  expect(config.groupname).toBe("A");
  expect(config.checkindate[0].checkintime[0]).toMatchObject({
    remind_work_sec: 31200,
    remind_off_work_sec: -1,
  });
  expect(config.wifimac_infos).toEqual([]);
  expect(config.allow_apply_bk_cnt).toBe(-1);
  expect(original.checkindate[0].checkintime[0].remind_work_sec).toBe(31800);
  expect(original.wifimac_infos).toHaveLength(1);
  expect(original.allow_apply_bk_cnt).toBe(7);
  expect(fieldSection("config.range.party_id")).toBe("range");
  expect(fieldSection("config.wifimac_infos[2].wifimac")).toBe("method");
  expect(fieldSection("config.ot_info_v2.holidayconf")).toBe("overtime");
});
it("keeps the local calendar day when changing the time zone", () => {
  const rule = newRule();
  rule.spe_offdays = [
    {
      type: 0,
      timestamp: midnight("2026-06-01", rule.timezone),
      begtime: 0,
      endtime: 0,
      notes: "A",
      checkintime: [],
    },
  ];
  const update = updateRule(rule, { timezone: "America/New_York" });
  expect(
    localDate(update.timezone, update.spe_offdays[0].timestamp * 1000),
  ).toBe("2026-06-01");
  expect(update.spe_offdays[0].timestamp).not.toBe(
    rule.spe_offdays[0].timestamp,
  );
  expect(update.spe_offdays[0].begtime).toBe(0);
});
it.each([2, 3])(
  "produces a valid draft for mode %s with no hidden fixed shift",
  (mode) => {
    const rule = newRule();
    const config = submission({
      ...rule,
      ...stageMode(rule, mode, i18n.t),
      groupname: "A",
      type: 2,
      range: { userid: [7], party_id: [], tagid: [] },
    });
    expect(firstIssue(config, i18n.t)).toBeUndefined();
    if (mode === 2) {
      expect(config.checkindate).toEqual([]);
      expect(config.schedulelist.map((item) => item.schedule_id)).toEqual([
        0, 1, 2,
      ]);
    } else {
      expect(config.schedulelist).toEqual([]);
      expect(config.standard_work_duration).toBe(-1);
      expect(config.span_day_time).toBe(18000);
      expect(config.checkindate[0].checkintime).toEqual([]);
    }
  },
);
function wrap(children: React.ReactNode) {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        {children}
      </QueryClientProvider>
    </I18nextProvider>,
  );
}
it("discards only after confirmation and starts a blank editor on returning to a retained workspace route", async () => {
  const user = userEvent.setup();
  const base: ComponentRendererProps = {
    props: { mode: "create" },
    events: ["back", "save"],
    emit: vi.fn(),
    readOnly: false,
  };
  const router = createMemoryRouter(
    [
      {
        path: "/",
        element: <WorkspaceHost />,
        children: [
          { path: "list", element: <div /> },
          {
            path: "new",
            element: (
              <RuleDraft {...base}>
                <RuleSection {...base} props={{ section: "time" }} />
              </RuleDraft>
            ),
          },
        ],
      },
    ],
    { initialEntries: ["/list", "/new"] },
  );
  wrap(<RouterProvider router={router} />);
  fireEvent.change(await screen.findByPlaceholderText("请输入规则名称"), {
    target: { value: "Discard me" },
  });
  await act(() => router.navigate(-1));
  const confirm = within(
    await screen.findByRole("dialog", { name: "放弃修改" }),
  );
  await user.click(confirm.getByRole("button", { name: "放弃" }));
  await waitFor(() => expect(router.state.location.pathname).toBe("/list"));
  await act(() => router.navigate("/new"));
  expect(await screen.findByPlaceholderText("请输入规则名称")).toHaveValue("");
  expect(base.emit).not.toHaveBeenCalled();
});
it("keeps employee and department IDs distinct across pages and discards nested changes on cancel", async () => {
  const user = userEvent.setup();
  const change = vi.fn();
  mocks.read.mockImplementation(
    async (name: string, { page, ids }: { page: number; ids: number[] }) => {
      if (name === "attendance.checkinRule.references")
        return { items: ids.map((id) => ({ id, name: "Chosen" + id })) };
      const department = name === "attendance.policy.departments";
      return {
        items: [{ id: page, name: department ? "Office" : "Person" + page }],
        total: department ? 1 : 21,
        page,
        pageSize: 20,
      };
    },
  );
  wrap(
    <RangePicker
      title="打卡人员"
      value={{ userid: [], party_id: [], tagid: [] }}
      onChange={change}
      readOnly={false}
    />,
  );
  await user.click(screen.getByRole("button", { name: "添加打卡人员" }));
  await user.click(await screen.findByText("Person1"));
  await user.click(screen.getByRole("button", { name: "取消" }));
  expect(change).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "添加打卡人员" }));
  await user.click(await screen.findByText("Person1"));
  await user.click(screen.getByRole("button", { name: "下一页" }));
  await user.click(await screen.findByText("Person2"));
  await user.click(screen.getByRole("button", { name: "部门" }));
  await user.click(await screen.findByText("Office"));
  await user.click(screen.getByRole("button", { name: "确定" }));
  expect(change).toHaveBeenCalledWith({
    userid: [1, 2],
    party_id: [1],
    tagid: [],
  });
});
