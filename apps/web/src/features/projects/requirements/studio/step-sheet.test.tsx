import { useState } from "react";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { projectTranslations } from "../../translations";
import {
  emptyDocument,
  librarySchema,
  type RequirementDocument,
} from "../model";
import { StepSheet } from "./step-sheet";

const i18n = createInstance();
await i18n.init({ lng: "zh-CN", resources: projectTranslations });

function setup(readOnly = false) {
  const initial: RequirementDocument = {
    ...emptyDocument(),
    apps: [
      { id: "vis", name: "访客服务", group: "", version: "1" },
      { id: "hr", name: "招聘管理", group: "", version: "1" },
    ],
    flows: [
      { id: "f", name: "预约", version: "1", appId: "vis", featureIds: [] },
    ],
    steps: ["提交预约", "审批申请"].map((name, i) => ({
      id: "s" + i,
      name,
      flowId: "f",
      role: "员工",
      appId: "vis",
      version: "1",
      description: "原说明",
      edges: [],
      pageIds: [],
      fieldIds: [],
      storyIds: [],
    })),
  };
  const changes: RequirementDocument[] = [];
  const edit = vi.fn();
  function Sheet() {
    const [doc, setDoc] = useState(initial);
    const [selectedId, select] = useState("");
    return (
      <StepSheet
        doc={doc}
        flow={doc.flows[0]}
        steps={doc.steps}
        selectedId={selectedId}
        readOnly={readOnly}
        onChange={(next) => {
          changes.push(next);
          setDoc(next);
        }}
        onSelect={select}
        onEdit={edit}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <Sheet />
    </I18nextProvider>,
  );
  const grid = within(screen.getByRole("grid"));
  return {
    user: userEvent.setup(),
    doc: () => librarySchema.parse(changes.at(-1) ?? initial),
    changes,
    edit,
    cell: (name: string) => grid.getByRole("gridcell", { name }),
    editor: (name: string) => grid.getByRole("textbox", { name }),
    app: (name: string) => grid.getByRole("combobox", { name }),
    quick: () => screen.getByRole("textbox", { name: "添加节点" }),
  };
}

it("edits across columns and rows with Tab and keeps selection synchronized", async () => {
  const { user, doc, changes, cell, editor, app, quick } = setup();
  await user.click(cell("s0, 节点名称"));
  await user.keyboard("{F2}发起申请{Tab}");
  expect(editor("业务说明")).toHaveFocus();
  await user.keyboard("第一行{Shift>}{Enter}{/Shift}第二行{Tab}");
  expect(editor("角色")).toHaveFocus();
  await user.keyboard("接待人{Tab}");
  const select = app("发起申请的应用");
  expect(select).toHaveFocus();
  await user.selectOptions(select, "hr");
  expect(doc().steps[0]).toMatchObject({
    name: "发起申请",
    description: "第一行\n第二行",
    role: "接待人",
    appId: "hr",
  });
  await user.tab({ shift: true });
  expect(editor("角色")).toHaveFocus();
  await user.keyboard("取消的角色{Escape}");
  expect(cell("s0, 角色")).toHaveFocus();
  expect(changes).toHaveLength(4);
  await user.click(select);
  await user.tab();
  expect(editor("节点名称")).toHaveFocus();
  expect(cell("s1, 节点名称").closest('[role="row"]')).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await user.keyboard("主管审批{Enter}");
  expect(doc().steps[1].name).toBe("主管审批");
  await user.click(app("主管审批的应用"));
  await user.tab();
  expect(quick()).toHaveFocus();
});

it("commits double-click edits on blur and keeps the original name on an empty edit", async () => {
  const { user, changes, cell, editor, edit } = setup();
  await user.dblClick(cell("s1, 节点名称"));
  await user.clear(editor("节点名称"));
  await user.keyboard("{Enter}");
  expect(screen.getByRole("alert")).toHaveTextContent("名称不能为空");
  expect(changes).toHaveLength(0);
  await user.dblClick(cell("s1, 业务说明"));
  await user.keyboard("查看主管意见");
  await user.click(cell("s0, 节点名称"));
  expect(changes).toHaveLength(1);
  await user.click(
    screen.getByRole("button", { name: "编辑节点「审批申请」" }),
  );
  expect(edit).toHaveBeenCalledWith(
    expect.objectContaining({ id: "s1", description: "查看主管意见" }),
  );
});

it("appends multiline Excel rows atomically and connects the new steps", async () => {
  const { user, quick, doc, changes } = setup();
  await user.click(quick());
  await user.paste(
    '登记\t"姓名\r\n手机号码"\r\n面试邀约\t安排时间\tHR\t招聘管理\r\n',
  );
  const { steps } = doc();
  expect(steps).toHaveLength(4);
  expect(steps[2]).toMatchObject({
    name: "登记",
    description: "姓名\n手机号码",
    appId: "vis",
  });
  expect(steps[3]).toMatchObject({ name: "面试邀约", role: "HR", appId: "hr" });
  expect(steps[1].edges[0].to).toBe(steps[2].id);
  expect(steps[2].edges[0].to).toBe(steps[3].id);
  expect(quick()).toHaveFocus();
  await user.paste("开始\t确认\n结束\t核对\t主管\t不存在");
  expect(screen.getByRole("alert")).toHaveTextContent("未找到应用「不存在」");
  await user.paste("结束\t核对\t主管\t访客服务\t多余");
  expect(screen.getByRole("alert")).toHaveTextContent("请只粘贴");
  expect(changes).toHaveLength(1);
});

it("adds from the quick row, resets the module, and keeps focus ready for the next step", async () => {
  const { user, quick, doc } = setup();
  await user.type(quick(), "发起邀约");
  await user.tab();
  await user.keyboard("时间{Shift>}{Enter}{/Shift}地点{Tab}人事");
  const module = screen.getByRole("combobox", { name: "应用" });
  await user.selectOptions(module, "hr");
  await user.click(screen.getByRole("button", { name: "添加节点" }));
  expect(doc().steps[2]).toMatchObject({
    name: "发起邀约",
    description: "时间\n地点",
    role: "人事",
    appId: "hr",
  });
  expect(quick()).toHaveFocus();
  expect(quick()).toHaveValue("");
  expect(screen.getByRole("combobox", { name: "应用" })).toHaveValue("vis");
  await user.keyboard("结束{Enter}");
  expect(doc().steps[3]).toMatchObject({
    name: "结束",
    description: "",
    role: "",
    appId: "vis",
  });
});

it("allows selection but exposes no edit or add action when read-only", async () => {
  const { user, cell, changes, edit, app } = setup(true);
  await user.dblClick(cell("s1, 业务说明"));
  await user.keyboard("{F2}{Enter}");
  expect(cell("s1, 业务说明").closest('[role="row"]')).toHaveAttribute(
    "aria-selected",
    "true",
  );
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.queryByRole("button")).toBeNull();
  expect(app("审批申请的应用")).toBeDisabled();
  expect(changes).toHaveLength(0);
  expect(edit).not.toHaveBeenCalled();
});
