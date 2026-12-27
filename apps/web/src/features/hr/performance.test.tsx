import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Routes, Route } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { PerformanceEditor } from "./performance";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({
  permissions: [] as string[],
  read: vi.fn(),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: session.read,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 7, memberships: [] },
    tenantId: "tenant",
    permissions: session.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_: string, fallback: unknown) => fallback,
  }),
}));
const emit = vi.fn<RuntimeProps["emit"]>();
const draft = {
  kind: "performanceTemplate",
  id: "review",
  revision: 1,
  latestRevision: 1,
  status: "draft",
  name: "一线员工",
  scope: "装配车间",
  cycle: "monthly",
  versions: [{ revision: 1, status: "draft" }],
  indicators: [{ versionId: 17, weightBps: 10000 }],
};
function mount(data: unknown) {
  render(
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <PerformanceEditor
            data={data}
            props={{}}
            readOnly={false}
            events={[
              "create",
              "update",
              "activate",
              "options",
              "indicatorOptions",
              "reload",
            ]}
            emit={emit}
          />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  return userEvent.setup();
}
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.performanceTemplate.create",
    "hr.performanceTemplate.update",
    "hr.performanceTemplate.activate",
    "hr.indicator.options",
  ];
  emit.mockReset().mockImplementation(async (event, _, callbacks) => {
    if (event === "options")
      callbacks?.onResult?.({
        items: [{ id: 73, label: "许洋", code: "xuyang" }],
      });
    if (event === "indicatorOptions")
      callbacks?.onResult?.({
        items: [
          { id: 17, label: "合格率", code: "生产部 · v1", weightBps: 3333 },
        ],
      });
    if (event === "create" || event === "activate")
      callbacks?.onResult?.({ id: "review", revision: 2 });
    return true;
  });
});
it("pins the selected indicator version and saves fractional weights in an incomplete draft", async () => {
  const user = mount({ kind: "performanceTemplate", items: [] });
  await user.click(screen.getByRole("button", { name: "新建考核模板" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("名称"), "季度考核");
  await user.type(dialog.getByLabelText("适用范围"), "装配车间");
  await user.click(dialog.getByRole("combobox", { name: /考核周期/ }));
  await user.click(await screen.findByRole("option", { name: "季度" }));
  await user.click(dialog.getByRole("button", { name: "添加指标" }));
  await user.click(dialog.getByRole("combobox", { name: "考核指标" }));
  await user.click(
    await screen.findByRole("option", { name: "合格率 · 生产部 · v1" }),
  );
  expect(await dialog.findByText("还差 66.67%")).toBeVisible();
  const input = dialog.getByLabelText("权重（%）");
  expect(input).toHaveValue("33.33");
  await user.clear(input);
  await user.type(input, "33.333");
  await user.click(dialog.getByRole("button", { name: "保存草稿" }));
  expect(await dialog.findByText(/最多保留两位小数/)).toBeVisible();
  expect(emit.mock.calls.some(([name]) => name === "create")).toBe(false);
  await user.clear(input);
  await user.type(input, "33.33");
  await user.click(dialog.getByRole("button", { name: "保存草稿" }));
  await waitFor(() =>
    expect(emit.mock.calls.some(([name]) => name === "reload")).toBe(true),
  );
  expect(emit.mock.calls.find(([name]) => name === "create")?.[1]).toEqual({
    definition: {
      name: "季度考核",
      scope: "装配车间",
      cycle: "quarterly",
      indicators: [{ versionId: 17, weightBps: 3333 }],
    },
    requestId: expect.any(String),
  });
});
it("activates only the version being confirmed without copying editable fields", async () => {
  session.permissions = ["hr.performanceTemplate.activate"];
  const user = mount(draft);
  expect(screen.queryByRole("button", { name: "修订考核模板" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "启用考核模板" }));
  expect(emit).not.toHaveBeenCalled();
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("button", { name: "启用考核模板" }));
  expect(emit.mock.calls[0]?.[1]).toEqual({
    id: "review",
    revision: 1,
    requestId: expect.any(String),
  });
});
it("hides activation for a 99.99% draft", () => {
  mount({ ...draft, indicators: [{ versionId: 17, weightBps: 9999 }] });
  expect(screen.getByText(/请先将权重合计调整为 100%/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "启用考核模板" })).toBeNull();
});
it("keeps older drafts and their weights read-only", () => {
  mount({ ...draft, latestRevision: 2, status: "historical" });
  expect(screen.queryByRole("button", { name: "启用考核模板" })).toBeNull();
  expect(screen.queryByRole("button", { name: "修订考核模板" })).toBeNull();
});

it("uses the account directory and preserves zero targets for lower-is-better indicators", async () => {
  session.permissions = [
    "hr.indicator.create",
    "hr.directory.options",
    "identity.accounts.read",
  ];
  const user = mount({ kind: "indicator", items: [] });
  await user.click(screen.getByRole("button", { name: "新增指标" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("combobox", { name: "责任人" }));
  await user.click(
    await screen.findByRole("option", { name: "许洋 · xuyang" }),
  );
  await user.click(dialog.getByRole("combobox", { name: /计分方向/ }));
  await user.click(await screen.findByRole("option", { name: "越低越好" }));
  for (const [label, value] of [
    ["名称", "退货率"],
    ["适用范围", "客户服务"],
    ["取数来源", "售后工单"],
    ["统计窗口", "当月"],
    ["单位", "%"],
    ["目标值", "0"],
    ["建议权重（%）", "40"],
    ["计分方法", "按退货率分档"],
    ["证据要求", "结案记录"],
  ])
    await user.type(dialog.getByLabelText(label), value);
  await user.click(dialog.getByRole("button", { name: "保存指标" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "create")?.[1],
    ).toMatchObject({
      definition: {
        ownerId: 73,
        target: "0",
        direction: "lower",
        weightBps: 4000,
      },
    }),
  );
});

it("switches between the latest draft and the effective version on the generated page", async () => {
  const apps = JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[];
  const application = apps.find((item) => item.id === "hr")!.protocol!;
  const page = application.pages.find(
    (item) => item.id === "hr.performanceTemplatesDetail",
  )!;
  session.permissions.push("hr.performanceTemplate.get");
  session.read.mockImplementation(
    async (name: string, input: { viewRevision?: string }) => {
      if (name === "application.runtime.tableColumns.read")
        return {
          canManageGlobal: false,
          canGenerate: false,
          canSuggest: false,
          global: { revision: 0, hidden: [], columns: [] },
          personal: { revision: 0, hidden: [], columns: [] },
        };
      const active = input.viewRevision === "2";
      return {
        ...draft,
        revision: active ? 2 : 3,
        latestRevision: 3,
        activeRevision: 2,
        status: active ? "active" : "draft",
        versions: [
          { revision: 3, status: "draft" },
          { revision: 2, status: "active" },
        ],
        author: "李明",
        updatedAt: "2026-01-03T01:00:00Z",
        totalWeight: "100%",
        indicators: [
          {
            versionId: active ? 17 : 19,
            weightBps: 10000,
            weight: "100%",
            name: active ? "月度合格率" : "季度合格率",
            revision: active ? 1 : 2,
          },
        ],
      };
    },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={["/hr/performance-templates/review"]}>
          <Routes>
            <Route
              path={page.route}
              element={
                <ProtocolPage
                  application={application}
                  page={page}
                  invocation={{
                    applicationId: application.id,
                    pageId: page.id,
                    metadataVersion: "1",
                    applicationVersion: application.version,
                    definitionDigest: "a".repeat(64),
                    installationRevision: 1,
                    catalogRevision: 1,
                  }}
                />
              }
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const user = userEvent.setup();
  expect(await screen.findByText("季度合格率")).toBeVisible();
  await user.click(screen.getByRole("combobox", { name: "版本" }));
  await user.click(
    await screen.findByRole("option", { name: "第 2 版 · 已启用" }),
  );
  expect(await screen.findByText("月度合格率")).toBeVisible();
  expect(screen.queryByRole("button", { name: "修订考核模板" })).toBeNull();
  expect(
    session.read.mock.calls
      .filter(([action]) => action === "hr.performanceTemplate.get")
      .map(([, input]) => input),
  ).toEqual([{ id: "review" }, { id: "review", viewRevision: "2" }]);
});
