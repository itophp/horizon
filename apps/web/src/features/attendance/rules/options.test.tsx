import { useState, type ComponentType } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { chooseOption } from "@/test/choose-option";
import { newRule, type CheckinRule, type RuleSectionProps } from "./model";
import {
  CorrectionSettings,
  MoreSettings,
  optionsIssue,
  OvertimeSettings,
  PunchMethods,
  validateOptions,
} from "./options";
import { dayError, steps, unitsError } from "./options-validation";

vi.mock("./directory", async (original) => ({
  ...(await original<typeof import("./directory")>()),
  PeoplePicker: () => null,
}));

beforeEach(async () => {
  await changeLanguage("zh-CN", false);
});

function setup(
  S: ComponentType<RuleSectionProps>,
  initial: Partial<CheckinRule> = {},
  props: Partial<Pick<RuleSectionProps, "readOnly" | "timezoneLocked">> = {},
) {
  const user = userEvent.setup();
  const update = vi.fn();
  const start = { ...newRule(), ...initial };
  function Editor() {
    const [value, setValue] = useState(start);
    return (
      <S
        value={value}
        readOnly={false}
        {...props}
        onChange={(patch) => {
          update(patch);
          setValue({ ...value, ...patch });
        }}
      />
    );
  }
  render(<Editor />);
  return {
    user,
    update,
    start,
    button: (name: string) => user.click(screen.getByRole("button", { name })),
    check: (name: string) => user.click(screen.getByRole("checkbox", { name })),
    select: (name: string, option: string) =>
      chooseOption(user, screen.getByRole("combobox", { name }), option),
    number: async (name: string, n: string) => {
      const input = screen.getByRole("spinbutton", { name });
      await user.clear(input);
      await user.type(input, n);
    },
  };
}

describe("local check-in methods", () => {
  it("keeps a cancelled Wi-Fi edit isolated and rejects duplicate access points across formats", async () => {
    const { button, user, update } = setup(PunchMethods);
    await button("添加打卡WiFi");
    await user.type(
      screen.getByRole("textbox", { name: "WiFi名称" }),
      "Office",
    );
    await user.type(
      screen.getByRole("textbox", { name: "WiFi的MAC地址" }),
      "00-11-22-33-44-ab",
    );
    await button("保存");
    expect(await screen.findByText("00:11:22:33:44:AB")).toBeVisible();
    expect(update).toHaveBeenCalledExactlyOnceWith({
      wifimac_infos: [{ wifiname: "Office", wifimac: "00:11:22:33:44:AB" }],
    });
    await button("添加打卡WiFi");
    await user.type(screen.getByRole("textbox", { name: "WiFi名称" }), "West");
    await user.type(
      screen.getByRole("textbox", { name: "WiFi的MAC地址" }),
      "00:11:22:33:44:ab",
    );
    await button("保存");
    expect(await screen.findByRole("alert")).toHaveTextContent("请勿重复添加");
    await button("取消");
    expect(update).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("radio", { name: "考勤机" }));
    expect(screen.queryByText("Office")).not.toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "手机+考勤机" }));
    expect(screen.getByText("Office")).toBeVisible();
  });
  it("changes a saved radius without scaling or replacing its GCJ-02 coordinates", async () => {
    const place = {
      lat: 30200000,
      lng: 113123456,
      loc_title: "East",
      loc_detail: "Office",
      distance: 100,
    };
    const { button, select, update } = setup(PunchMethods, {
      loc_infos: [place],
    });
    await button("修改East");
    await select("打卡范围", "1500 米");
    await button("保存");
    expect(update).toHaveBeenCalledWith({
      loc_infos: [{ ...place, distance: 1500 }],
    });
    expect(place.distance).toBe(100);
  });
});

describe("overtime", () => {
  it("validates a hidden tab, then preserves three independent bases, tiered deductions and time-off percentage", async () => {
    const { user, button, select, number, check, update, start } =
      setup(OvertimeSettings);
    await button("设置加班规则");
    await user.click(screen.getByRole("tab", { name: "休息日" }));
    await user.click(screen.getByRole("radio", { name: "按打卡时长计算" }));
    await number("最短加班时长", "250");
    await user.click(screen.getByRole("tab", { name: "节假日" }));
    await user.click(
      screen.getByRole("radio", { name: "按加班审批与打卡时长的交集计算" }),
    );
    await button("保存");
    expect(screen.getByRole("alert")).toHaveTextContent("必须小于");
    expect(update).not.toHaveBeenCalled();
    await number("最短加班时长", "45");
    await select("扣除休息时间", "按加班时长扣除");
    await button("添加时长条件");
    await number("第 1 档加班时长", "90");
    await number("第 1 档扣除时长", "15");
    await check("允许加班时长记为调休或加班费");
    await number("调休折算比例", "1.5");
    await button("保存");
    expect(update).toHaveBeenCalledExactlyOnceWith({
      ot_info_v2: expect.objectContaining({
        workdayconf: start.ot_info_v2.workdayconf,
        restdayconf: expect.objectContaining({
          type: 1,
          vacation: { sync_vacation: true, trans_ratio: 150 },
          checkin: expect.objectContaining({
            ot_time_min: 2700,
            restinfo: {
              type: 2,
              fix_time_rule_list: [],
              cal_ottime_rule: { items: [{ ot_time: 5400, rest_time: 900 }] },
            },
          }),
        }),
        holidayconf: expect.objectContaining({ type: 0 }),
      }),
    });
    expect(start.ot_info_v2.restdayconf.type).toBe(2);
    expect(screen.getByText("按打卡时长计算")).toBeVisible();
  }, 15000);
  it("keeps half-day rounding independent of credit hours and cancels temporary edits", async () => {
    const { button, select, update, number } = setup(OvertimeSettings);
    await button("设置加班时长");
    await select("保留小数位数", "保留整数");
    await button("取消");
    expect(update).not.toHaveBeenCalled();
    await button("设置加班时长");
    expect(
      screen.getByRole("combobox", { name: "保留小数位数" }),
    ).toHaveTextContent("保留至1位小数");
    await select("加班单位", "天");
    await select("取整方式", "向上取整");
    await select("取整步长", "0.5天");
    await number("每天折合小时数", "8.2");
    await button("保存");
    expect(update).toHaveBeenCalledWith({
      ot_info_v2: expect.objectContaining({
        time_unit_config: expect.objectContaining({
          ot_time_unit: 3,
          rounding_method: 2,
          step_size: 43200,
          perday_duration_secs: 29520,
        }),
      }),
    });
    expect(screen.getByText("1天 = 8.2小时")).toBeVisible();
  }, 10000);
  it("opens the stored values for inspection without offering a save action", async () => {
    const { button } = setup(OvertimeSettings, {}, { readOnly: true });
    await button("查看加班规则");
    const dialog = within(screen.getByRole("dialog"));
    expect(dialog.queryByRole("button", { name: "保存" })).toBeNull();
    expect(dialog.getByRole("checkbox", { name: "允许加班" })).toHaveAttribute(
      "aria-disabled",
      "true",
    );
  });
  it("guards overlapping breaks and the rounding matrix", () => {
    const rule = newRule();
    const { workdayconf: day, time_unit_config: unit } = rule.ot_info_v2;
    day.apply.restinfo = {
      type: 1,
      fix_time_rule_list: [
        { fix_time_begin_sec: 82800, fix_time_end_sec: 87300 },
        { fix_time_begin_sec: 86400, fix_time_end_sec: 88200 },
      ],
      cal_ottime_rule: { items: [] },
    };
    expect(dayError(day, i18n.t)).toContain("重叠");
    day.apply.restinfo.fix_time_rule_list[1].fix_time_begin_sec = 87300;
    expect(dayError(day, i18n.t)).toBe("");
    expect(steps({ ...unit, rounding_method: 2 })).toEqual([1800, 3600]);
    expect(steps({ ...unit, rounding_method: 3 })).toEqual([
      1800, 3600, 7200, 10800, 14400,
    ]);
    expect(unitsError({ ...unit, rounding_precision: 0 }, i18n.t)).toBe("");
    expect(
      unitsError({ ...unit, perday_duration_secs: 28900 }, i18n.t),
    ).toContain("0.1");
  });
});

describe("corrections and more settings", () => {
  it("keeps the approval switch, four exception bits and normal records separate", async () => {
    const { check, select, update } = setup(CorrectionSettings);
    await check("正常");
    expect(update).toHaveBeenLastCalledWith({ allow_normal_correction: false });
    await check("迟到");
    expect(update).toHaveBeenLastCalledWith({ buka_restriction: 2 });
    await select("补卡提醒", "当月15日");
    expect(update).toHaveBeenLastCalledWith({
      buka_remind: {
        open_remind: true,
        buka_remind_month: 0,
        buka_remind_day: 15,
      },
    });
    await check("补卡申请");
    expect(screen.queryByText("正常")).toBeNull();
    expect(screen.getByRole("checkbox", { name: "审批打卡" })).toBeChecked();
    await check("补卡申请");
    expect(screen.getByRole("checkbox", { name: "正常" })).not.toBeChecked();
  });
  it("hides leave and phone reminders in free mode, locks the zone, and inverts camera-only notes", async () => {
    const { check, update } = setup(
      MoreSettings,
      { grouptype: 3 },
      { timezoneLocked: true },
    );
    expect(screen.getByRole("combobox", { name: "时区" })).toBeDisabled();
    expect(screen.queryByText("手机打卡提醒")).toBeNull();
    await check("备注图片只能拍照");
    expect(update).toHaveBeenLastCalledWith({ note_can_use_local_pic: false });
    await check("每次打卡均需人脸识别");
    await check("开启活体检测");
    await check("每次打卡均需人脸识别");
    expect(update).toHaveBeenLastCalledWith({
      use_face_detect: false,
      open_face_live_detect: false,
    });
    setup(CorrectionSettings, { grouptype: 3 });
    expect(screen.queryByText("请假时打卡")).toBeNull();
  });
  it("reports the first invalid section and preserves unlimited and explicit zero", async () => {
    const rule = newRule();
    expect(optionsIssue(rule, i18n.t)?.section).toBe("method");
    rule.type = 2;
    expect(validateOptions(rule, i18n.t)).toBe("");
    rule.buka_limit_next_month = 0;
    expect(optionsIssue(rule, i18n.t)?.section).toBe("correction");
    rule.buka_limit_next_month = 28;
    rule.allow_apply_bk_cnt = 99;
    rule.allow_apply_bk_day_limit = 180;
    rule.open_face_live_detect = true;
    expect(optionsIssue(rule, i18n.t)?.section).toBe("more");
    await changeLanguage("en", false);
    expect(validateOptions(rule, i18n.t)).toContain("face recognition");
  });
});
