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
import {
  addArchitectureRows,
  removeRow,
  savePage,
  toggleReference,
} from "./architecture-actions";
import { ArchitecturePanel } from "./architecture-panel";
import { Studio } from "./studio";

const i18n = createInstance();
await i18n.init({ lng: "zh-CN", resources: projectTranslations });
function setupDoc() {
  const basic = {
    version: "1",
    appId: "a",
    storyIds: [],
    pageIds: [],
    objectIds: [],
  };
  const doc: RequirementDocument = {
    ...emptyDocument(),
    apps: [{ id: "a", name: "访客", group: "", version: "1" }],
    flows: ["申请", "接待"].map((id) => ({
      ...basic,
      id,
      featureIds: [],
      name: id,
    })),
    steps: ["申请", "接待"].map((flowId) => ({
      ...basic,
      id: flowId,
      name: flowId,
      role: "",
      flowId,
      fieldIds: [],
      edges: [],
    })),
  };
  return doc;
}
function mount(initial = setupDoc(), readOnly = false) {
  let latest = initial;
  function Panel() {
    const [doc, setDoc] = useState(initial);
    return (
      <ArchitecturePanel
        doc={doc}
        flow={doc.flows[0]}
        step={doc.steps[0]}
        readOnly={readOnly}
        onChange={(doc) => {
          latest = doc;
          setDoc(doc);
        }}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <Panel />
    </I18nextProvider>,
  );
  const user = userEvent.setup();
  const click = (name: string) =>
    user.click(screen.getByRole("button", { name }));
  const input = (name: string) => screen.getByRole("textbox", { name });
  return { user, click, input, doc: () => librarySchema.parse(latest) };
}
const first = { name: "访客详情", description: "名单" };
const second = { name: "审批列表", description: "待审批" };

it("drags and resets the architecture divider without changing draft fields", async () => {
  const { user, input, doc } = mount();
  const divider = screen.getByRole("separator", {
    name: "调整页面架构和信息架构高度",
  });
  const panel = divider.parentElement!;
  const original = doc();
  await user.type(input("快速添加页面"), "访客详情");
  // jsdom does not implement pointer capture or element geometry.
  let captured = -1;
  divider.setPointerCapture = (id) => {
    captured = id;
  };
  divider.hasPointerCapture = (id) => captured === id;
  vi.spyOn(panel, "getBoundingClientRect").mockReturnValue(
    new DOMRect(0, 100, 480, 600),
  );
  Object.defineProperty(divider, "offsetHeight", { value: 14 });
  await user.pointer([
    { target: divider, coords: { x: 220, y: 440 }, keys: "[MouseLeft>]" },
    { target: divider, coords: { x: 220, y: 377 } },
    "[/MouseLeft]",
  ]);
  expect(divider).toHaveAttribute("aria-valuenow", "45");
  expect(panel.style.gridTemplateRows).toMatch(/^45%/);
  await user.keyboard("{ArrowDown}");
  expect(divider).toHaveAttribute("aria-valuenow", "48");
  await user.keyboard("{ArrowUp>10/}");
  expect(divider).toHaveAttribute("aria-valuenow", "34");
  await user.keyboard("{ArrowDown>20/}");
  expect(divider).toHaveAttribute("aria-valuenow", "70");
  await user.dblClick(divider);
  expect(divider).toHaveAttribute("aria-valuenow", "56");
  expect(input("快速添加页面")).toHaveValue("访客详情");
  expect(doc()).toEqual(original);
});

it("keeps both height ratios independent as a reader switches flows", async () => {
  const user = userEvent.setup();
  const doc = setupDoc();
  doc.steps = [];
  const onChange = vi.fn();
  function Workspace() {
    const [flowId, onFlow] = useState(doc.flows[0].id);
    return (
      <Studio
        doc={doc}
        flowId={flowId}
        onFlow={onFlow}
        readOnly
        onChange={onChange}
        undo={vi.fn()}
        redo={vi.fn()}
        canUndo={false}
        canRedo={false}
        openStory={vi.fn()}
        newStory={vi.fn()}
        requirements={vi.fn()}
        toolbar={null}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <Workspace />
    </I18nextProvider>,
  );
  const middle = () =>
    screen.getByRole("separator", { name: "调整表格和流程图高度" });
  const right = () =>
    screen.getByRole("separator", { name: "调整页面架构和信息架构高度" });
  middle().focus();
  await user.keyboard("{ArrowUp}");
  expect(right()).toHaveAttribute("aria-valuenow", "56");
  right().focus();
  await user.keyboard("{ArrowDown}");
  await user.click(screen.getByRole("button", { name: "接待" }));
  expect(screen.getByRole("button", { name: "接待" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  expect(right()).toHaveAttribute("aria-valuenow", "59");
  expect(middle()).toHaveAttribute("aria-valuenow", "61");
  expect(onChange).not.toHaveBeenCalled();
});

it("pastes Markdown, edits cells with Tab, and adds a child button without opening a dialog", async () => {
  const { user, input, click, doc } = mount();
  await user.click(input("快速添加页面"));
  await user.paste('访客详情\t"**姓名**\n来访时间"\r\n审批列表\t待审批');
  expect(doc().pages).toHaveLength(2);
  expect(screen.getByText("姓名").tagName).toBe("STRONG");
  await click("修改名称 · 访客详情");
  await user.keyboard("访客申请{Tab}");
  expect(
    await screen.findByRole("textbox", { name: "修改说明 · 访客申请" }),
  ).toHaveFocus();
  await user.keyboard("新的说明{Enter}");
  expect(doc().pages[0].rule).toBe("新的说明");
  await click("添加下级页面或按钮 · 访客申请");
  expect(screen.queryByRole("dialog")).toBeNull();
  await user.type(input("下级名称"), "取消申请{Enter}");
  expect(await screen.findByText("取消申请")).toBeVisible();
  expect(doc().pages[2]).toMatchObject({
    kind: "button",
    parentId: doc().pages[0].id,
  });
  await user.click(
    screen.getByRole("combobox", { name: "为「申请」选择对应页面" }),
  );
  expect(screen.queryByRole("option", { name: "取消申请" })).toBeNull();
  await user.click(await screen.findByRole("option", { name: "访客申请" }));
  expect(doc().steps[0].pageIds).toEqual([doc().pages[0].id]);
  expect(screen.getByRole("row", { name: /访客申请/ })).toHaveAttribute(
    "data-related",
    "true",
  );
  await click("删除页面 · 访客申请");
  expect(doc().pages[1].parentId).toBe("");
  expect(doc().steps[0].pageIds).toEqual([]);
});

it("keeps a legacy multi-page mapping until the user selects a specific page", async () => {
  const source = setupDoc();
  const initial = addArchitectureRows(source, source.flows[0], "pages", [
    first,
    second,
  ]);
  initial.steps[0].pageIds = initial.pages.map((page) => page.id);
  const { user, input, doc } = mount(initial);
  const select = screen.getByRole("combobox", {
    name: "为「申请」选择对应页面",
  });
  expect(select).toHaveTextContent("访客详情、审批列表");
  await user.type(input("快速添加实体"), "访客{Enter}");
  expect(doc().steps[0].pageIds).toEqual(initial.steps[0].pageIds);
  await user.click(select);
  await user.click(await screen.findByRole("option", { name: "访客详情" }));
  expect(doc().steps[0].pageIds).toEqual([initial.pages[0].id]);
  expect(doc().flows[0].pageIds).toHaveLength(2);
});

it("reuses shared entities, edits fields in place and removes only local links", async () => {
  let initial = setupDoc();
  initial = addArchitectureRows(initial, initial.flows[1], "objects", [
    { name: "访客", description: "基本资料" },
  ]);
  const { user, input, click, doc } = mount(initial);
  await user.type(input("快速添加实体"), "访客{Enter}");
  expect(doc().objects).toHaveLength(1);
  expect(doc().objects[0].description).toBe("基本资料");
  await click("添加信息项 · 访客");
  await user.click(input("快速添加信息项"));
  await user.paste("姓名\t必填\n证件\t可选");
  await click("修改说明 · 姓名");
  await user.keyboard("撤销修改{Escape}");
  expect(doc().fields[0].rule).toBe("必填");
  await click("删除共享信息项 · 证件");
  await click("移出本流程 · 访客");
  expect(doc().flows[0].objectIds).toEqual([]);
  expect(doc().flows[1].objectIds).toEqual([doc().objects[0].id]);
  expect(doc().fields).toHaveLength(1);
  await click("全部实体");
  await click("关联到本流程 · 访客");
  expect(doc().flows[0].objectIds).toEqual(doc().flows[1].objectIds);
});

it("cleans up references from old OA documents and keeps another flow's shared page", () => {
  let doc = setupDoc();
  doc = addArchitectureRows(doc, doc.flows[0], "pages", [first, second]);
  const page = doc.pages[0];
  doc = toggleReference(doc, doc.flows[1], "pages", page.id);
  doc.steps.forEach((row) => (row.pageIds = [page.id]));
  doc = removeRow(doc, doc.flows[0], "pages", page.id);
  expect(doc.steps.map((step) => step.pageIds)).toEqual([[], [page.id]]);
  expect(doc.pages).toHaveLength(2);
  doc = savePage(doc, doc.flows[1], page, {
    ...first,
    button: true,
    parentId: doc.pages[1].id,
  });
  expect(doc.steps[1].pageIds).toEqual([]);
  doc.pages[1].jumps = [{ id: "j", condition: "", to: page.id }];
  doc = removeRow(doc, doc.flows[1], "pages", page.id);
  expect(doc.pages[0].jumps).toEqual([]);
  doc = addArchitectureRows(doc, doc.flows[0], "objects", [first]);
  const objectId = doc.objects[0].id;
  doc = addArchitectureRows(doc, doc.flows[0], "fields", [first], objectId);
  doc.pages[0].fieldIds = doc.steps[0].fieldIds = [doc.fields[0].id];
  doc = removeRow(doc, doc.flows[0], "objects", objectId);
  expect(doc.pages[0].fieldIds).toEqual([]);
  expect(doc.steps[0].fieldIds).toEqual([]);
  expect(doc.fields).toEqual([]);
});

it("allows inspection only in read-only mode", async () => {
  const initial = setupDoc();
  const { click } = mount(
    addArchitectureRows(initial, initial.flows[1], "pages", [first]),
    true,
  );
  await click("全部页面");
  expect(
    within(screen.getByRole("table", { name: "页面架构" })).getByText(
      "访客详情",
    ),
  ).toBeVisible();
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByRole("combobox")).toBeDisabled();
  expect(screen.queryByRole("button", { name: /删除|修改|关联到/ })).toBeNull();
});

it("reuses an existing page and rejects cyclic parent assignments inline", async () => {
  let initial = setupDoc();
  initial = addArchitectureRows(initial, initial.flows[1], "pages", [first]);
  initial = savePage(initial, initial.flows[1], undefined, {
    ...second,
    button: false,
    parentId: initial.pages[0].id,
  });
  const { user, click, doc } = mount(initial);
  await click("全部页面");
  await click("关联到本流程 · 访客详情");
  await click("关联到本流程 · 审批列表");
  await click("返回流程");
  expect(doc().pages).toHaveLength(2);
  await click("调整层级或编辑说明 · 访客详情");
  await user.click(screen.getByRole("combobox", { name: "上级页面" }));
  await user.click(await screen.findByRole("option", { name: "审批列表" }));
  await click("确定");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "上级不能是自己的下级",
  );
  expect(doc().pages[0].parentId).toBe("");
  await click("取消");
  expect(screen.queryByRole("alert")).toBeNull();
});
