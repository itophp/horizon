import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import { projectTranslations } from "../../translations";
import {
  emptyDocument,
  librarySchema,
  type RequirementDocument,
  type Step,
} from "../model";
import { NodeDialog, type Action } from "./node-dialog";

const i18n = createInstance();
await i18n.init({ lng: "zh-CN", resources: projectTranslations });
function draft(): RequirementDocument {
  const step = (id: string, name: string): Step => ({
    id,
    name,
    flowId: "f",
    appId: "a",
    version: "1",
    role: "",
    pageIds: [],
    fieldIds: [],
    storyIds: [],
    edges: [],
  });
  const base = { version: "1", rule: "", source: "", kind: "page" };
  const page = {
    ...base,
    appId: "a",
    parentId: "",
    role: "",
    fieldIds: [],
    jumps: [],
  };
  return {
    ...emptyDocument(),
    flows: [
      {
        id: "f",
        name: "预约",
        version: "1",
        appId: "a",
        featureIds: [],
        storyIds: ["s1"],
        objectIds: ["visitor"],
        pageIds: ["p1", "p2", "op"],
      },
      { id: "f2", name: "门岗", version: "1", featureIds: [] },
    ],
    apps: [
      { id: "a", name: "访客管理", version: "1", group: "" },
      { id: "b", name: "人事管理", version: "1", group: "" },
    ],
    stories: [
      {
        id: "s1",
        name: "预约来访",
        role: "员工",
        description: "保留正文",
        acceptance: "",
        source: "",
        version: "1",
      },
    ],
    objects: [{ id: "visitor", name: "访客", version: "1" }],
    fields: [
      {
        ...base,
        id: "mobile",
        objectId: "visitor",
        refObjectId: "",
        name: "手机号",
      },
    ],
    pages: [
      { ...page, id: "p1", name: "申请" },
      { ...page, id: "p2", name: "详情" },
      { ...page, id: "op", parentId: "p2", name: "提交", kind: "button" },
    ],
    steps: [
      {
        ...step("up", "提交申请"),
        edges: [{ id: "first", to: "mid", condition: "内部发起" }],
      },
      {
        ...step("mid", "确认申请"),
        description: "  说明\n换行  ",
        role: "接待人",
        pageIds: ["p1", "p2"],
        fieldIds: ["mobile"],
        objectIds: ["visitor"],
        edges: [
          { id: "local", to: "end", condition: "通过" },
          { id: "external", to: "other", condition: "转交" },
        ],
      },
      step("end", "完成"),
      { ...step("other", "完成"), flowId: "f2", appId: "b" },
    ],
  };
}

function setup(
  type: Action["type"],
  {
    edgeId,
    side,
    anchor = 1,
    doc = draft(),
  }: Pick<Action, "edgeId" | "side"> & {
    anchor?: number;
    doc?: RequirementDocument;
  } = {},
) {
  const apply = vi.fn<(doc: RequirementDocument, id: string) => void>();
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <NodeDialog
        doc={doc}
        flow={doc.flows[0]}
        action={{ type, step: doc.steps[anchor], edgeId, side }}
        close={vi.fn()}
        apply={apply}
      />
    </I18nextProvider>,
  );
  const click = (name: string) =>
    user.click(screen.getByRole("button", { name }));
  async function choose(name: string, option: string, index = 0) {
    await user.click(screen.getAllByRole("combobox", { name })[index]);
    await user.click(await screen.findByRole("option", { name: option }));
  }
  async function submit(name: string) {
    await click(name);
    await waitFor(() => expect(apply).toHaveBeenCalledOnce());
    const [next, id] = apply.mock.calls[0];
    return { next: librarySchema.parse(next), id };
  }
  return { doc, user, click, choose, submit, apply };
}

it("saves a single story checkbox as an array of IDs without replacing old page, field or text data", async () => {
  const { doc, user, click, submit } = setup("edit");
  await click("涉及的故事与实体");
  await user.click(screen.getByRole("checkbox", { name: "预约来访" }));
  expect(screen.getByRole("checkbox", { name: "访客" })).toBeChecked();
  await click("涉及的故事与实体");
  const { next, id } = await submit("确定");
  expect(id).toBe("mid");
  expect(next.steps[1]).toEqual({ ...doc.steps[1], storyIds: ["s1"] });
  expect(next.stories).toEqual(doc.stories);
  expect(next.flows).toEqual(doc.flows);
});

it("changes a page, app and branch target by ID and removes only the selected entity's field links", async () => {
  const { user, click, choose, submit } = setup("edit");
  await choose("应用", "人事管理");
  await user.click(screen.getByRole("combobox", { name: "对应页面" }));
  expect(screen.queryByRole("option", { name: "提交" })).toBeNull();
  await user.click(await screen.findByRole("option", { name: "详情" }));
  await click("添加分支");
  expect(screen.getByRole("button", { name: "确定" })).toBeDisabled();
  await choose("选择目标", "门岗 / 完成", 2);
  await user.type(
    screen.getAllByRole("textbox", { name: "连线条件（可选）" })[2],
    "来访",
  );
  await user.click(screen.getAllByRole("button", { name: "移除连线" })[1]);
  await click("涉及的故事与实体");
  await user.click(screen.getByRole("checkbox", { name: "访客" }));
  const { next } = await submit("确定");
  expect(next.steps[1]).toMatchObject({
    appId: "b",
    pageIds: ["p2"],
    fieldIds: [],
    objectIds: [],
    edges: [
      { id: "local", to: "end", condition: "通过" },
      { to: "other", condition: "来访" },
    ],
  });
  expect(next.fields[0].id).toBe("mobile");
});

it("inserts into the selected cross-flow edge while preserving the source condition", async () => {
  const { user, submit } = setup("insert", { edgeId: "external" });
  expect(screen.getByRole("textbox", { name: "节点名称" })).toHaveFocus();
  await user.type(
    screen.getByRole("textbox", { name: "节点名称" }),
    "通知门岗",
  );
  const { next, id } = await submit("插入节点");
  expect(next.steps[1].edges).toEqual([
    { id: "local", to: "end", condition: "通过" },
    { id: "external", to: id, condition: "转交" },
  ]);
  expect(next.steps[2]).toMatchObject({
    id,
    flowId: "f",
    name: "通知门岗",
    edges: [{ to: "other", condition: "" }],
  });
});

it("focuses the condition of the selected edge when editing branches", async () => {
  const { user, submit } = setup("edit", { edgeId: "external" });
  const target = screen.getByDisplayValue("转交");
  await waitFor(() => expect(target).toHaveFocus());
  await user.keyboard("门岗");
  const { next } = await submit("确定");
  expect(next.steps[1].edges.map((e) => e.condition)).toEqual([
    "通过",
    "转交门岗",
  ]);
});

it.each(["top", "left", "bottom", "right"] as const)(
  "places a %s sibling beside the selected node in both the sheet and its upstream branches",
  async (side) => {
    const doc = draft();
    const upstream = doc.steps[0];
    upstream.edges.unshift({ id: "bypass", to: "end", condition: "无需确认" });
    upstream.edges.push(
      { id: "another", to: "mid", condition: "再次确认" },
      { id: "handoff", to: "other", condition: "移交" },
    );
    const { user, submit } = setup("add", { side, doc });
    expect(
      screen.getByRole("combobox", { name: "插入位置" }),
    ).toHaveTextContent("同级分支 · 从「提交申请」分出");
    await user.type(screen.getByRole("textbox", { name: "节点名称" }), "审核");
    await user.type(
      screen.getByRole("textbox", { name: "连线条件（可选）" }),
      "其他",
    );
    const { next, id } = await submit("添加节点");
    const before = side === "left" || side === "top";
    expect(next.steps.slice(1, 3).map((s) => s.id)).toEqual(
      before ? [id, "mid"] : ["mid", id],
    );
    expect(next.steps.find((s) => s.id === id)?.edges).toEqual([]);
    const expected = upstream.edges.slice();
    expected.splice(before ? 1 : 3, 0, {
      id: expect.any(String),
      to: id,
      condition: "其他",
    });
    expect(next.steps[0].edges).toEqual(expected);
    expect(next.steps.find((s) => s.id === "mid")).toEqual(doc.steps[1]);
  },
);

it("adds an independent start beside a node without a local predecessor", async () => {
  const doc = draft();
  doc.steps[3].edges.push({ id: "inbound", to: "up", condition: "" });
  const { user, submit } = setup("add", { anchor: 0, side: "top", doc });
  expect(screen.getByRole("combobox", { name: "插入位置" })).toHaveTextContent(
    "独立起点",
  );
  expect(
    screen.queryByRole("textbox", { name: "连线条件（可选）" }),
  ).toBeNull();
  await user.type(
    screen.getByRole("textbox", { name: "节点名称" }),
    "门岗登记",
  );
  const { next, id } = await submit("添加节点");
  expect(next.steps[0]).toMatchObject({ id, edges: [] });
  expect(next.steps.slice(1)).toEqual(doc.steps);
});

it("attaches a sibling to the chosen local predecessor of a merge", async () => {
  const doc = draft();
  doc.steps[2].edges = [{ id: "return", to: "mid", condition: "再确认" }];
  const { user, choose, submit } = setup("add", { side: "top", doc });
  await choose("插入位置", "同级分支 · 从「完成」分出");
  await user.type(screen.getByRole("textbox", { name: "节点名称" }), "驳回");
  const { next, id } = await submit("添加节点");
  expect(next.steps[0]).toEqual(doc.steps[0]);
  expect(next.steps[3].edges).toMatchObject([
    { to: id },
    ...doc.steps[2].edges,
  ]);
});

it("can switch a side action to a successor even for a step with no edges", async () => {
  const doc = draft();
  doc.steps[0].edges = [];
  const { user, choose, submit } = setup("add", {
    side: "left",
    anchor: 0,
    doc,
  });
  await choose("插入位置", "从「提交申请」新增后续节点");
  await user.type(screen.getByRole("textbox", { name: "节点名称" }), "审核");
  const { next, id } = await submit("添加节点");
  expect(next.steps[0].edges).toMatchObject([{ to: id }]);
  expect(next.steps[1]).toMatchObject({ id, edges: [] });
});

it("switches from sibling placement to a serial insert without changing the chosen condition", async () => {
  const { user, choose, submit } = setup("add", { anchor: 0, side: "left" });
  await choose("插入位置", "插入到「确认申请」之前 · 内部发起");
  await user.type(screen.getByRole("textbox", { name: "节点名称" }), "登记");
  const { next, id } = await submit("添加节点");
  expect(next.steps[0].edges).toEqual([
    { id: "first", to: id, condition: "内部发起" },
  ]);
  expect(next.steps[1]).toMatchObject({ id, edges: [{ to: "mid" }] });
});

it("can create a sibling route at the chosen upstream step", async () => {
  const { user, choose, submit, doc } = setup("add");
  await user.type(screen.getByRole("textbox", { name: "节点名称" }), "通知");
  await choose("插入位置", "同级分支 · 从「提交申请」分出");
  await user.type(
    screen.getByRole("textbox", { name: "连线条件（可选）" }),
    "外部发起",
  );
  const { next, id } = await submit("添加节点");
  expect(next.steps[0].edges[1]).toMatchObject({
    to: id,
    condition: "外部发起",
  });
  expect(next.steps[1]).toEqual(doc.steps[1]);
});

it("requires a reconnect decision before deleting a branch with multiple destinations", async () => {
  const { choose, submit, doc } = setup("delete");
  expect(screen.getByRole("button", { name: "删除节点" })).toBeDisabled();
  await choose("删除后将上游连接到", "门岗 / 完成 · 转交");
  const { next } = await submit("删除节点");
  expect(next.steps.some((s) => s.id === "mid")).toBe(false);
  expect(next.steps[0].edges).toEqual([
    { id: "first", to: "other", condition: "内部发起" },
  ]);
  expect(next.pages).toEqual(doc.pages);
  expect(next.objects).toEqual(doc.objects);
});
