import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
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
const app = apps.find((a) => a.id === "hr")!.protocol!;
const page = app.pages.find((p) => p.id === "hr.capacity")!;
function mount() {
  render(
    <MemoryRouter initialEntries={["/hr/capacity?month=2026-04"]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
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
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  return userEvent.setup();
}
beforeEach(async () => {
  vi.resetAllMocks();
  await changeLanguage("zh-CN", false);
  api.permissions = [
    "hr.capacity.list",
    "hr.capacity.adjust",
    "hr.job.options",
    "hr.directory.options",
    "identity.departments.read",
  ];
  const row = {
    id: 1,
    departmentId: 11,
    jobId: 25,
    department: "生产部 · A",
    job: "操作员 · J1",
    since: "2026-04",
    baseId: 70,
    headcount: 2,
    occupied: 1,
    vacancies: 1,
    excess: 0,
    status: "vacant",
    arrivals: 0,
    incoming: 0,
    outgoing: 0,
  };
  api.read.mockResolvedValue({
    month: "2026-04",
    cutoff: "2026-04-30",
    headcount: 2,
    occupied: 1,
    vacancies: 1,
    excess: 0,
    unplanned: 0,
    unmatched: 0,
    items: [row],
    history: [
      {
        id: 70,
        department: row.department,
        job: row.job,
        headcount: 2,
        author: "人事专员",
        createdAt: "2026-04-01T01:00:00Z",
      },
    ],
  });
  api.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "hr.capacity.adjust"
        ? { id: 71 }
        : {
            items: [
              name === "hr.directory.options"
                ? { id: 11, label: "生产部", code: "A" }
                : { id: 25, label: "操作员", code: "J1", active: true },
            ],
          },
  }));
});

it("compares the selected plan and submits zero headcount with the displayed version through Runtime", async () => {
  const user = mount();
  await user.click(await screen.findByRole("button", { name: "调整编制" }));
  const reads = () =>
    api.read.mock.calls.filter(([name]) => name === "hr.capacity.list");
  expect(reads()[0].slice(0, 2)).toEqual([
    "hr.capacity.list",
    { month: "2026-04" },
  ]);
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/2026-04/)).toBeVisible();
  for (const [name, label] of [
    ["所在部门", "生产部 · A"],
    ["岗位", "操作员 · J1"],
  ]) {
    await user.click(dialog.getByRole("combobox", { name }));
    await user.click(await screen.findByRole("option", { name: label }));
  }
  expect(await dialog.findByText(/现有编制为 2 人/)).toBeVisible();
  expect(
    api.execute.mock.calls.find(([event]) => event === "hr.job.options")?.[2],
  ).toEqual({ search: "", ids: [] });
  const field = dialog.getByRole("spinbutton", { name: "调整后编制人数" });
  const save = dialog.getByRole("button", { name: "保存编制" });
  await user.type(field, "-1");
  await user.click(save);
  expect(await dialog.findByText("请输入零或正整数。")).toBeVisible();
  expect(
    api.execute.mock.calls.some(([name]) => name === "hr.capacity.adjust"),
  ).toBe(false);
  await user.clear(field);
  await user.type(field, "0");
  await user.click(save);
  await waitFor(() => expect(reads().length).toBeGreaterThan(1));
  const writes = api.execute.mock.calls.filter(
    ([name]) => name === "hr.capacity.adjust",
  );
  expect(writes).toHaveLength(1);
  expect(writes[0][2]).toEqual({
    month: "2026-04",
    jobId: 25,
    departmentId: 11,
    headcount: 0,
    baseId: 70,
  });
  expect(writes[0][3]).toEqual(expect.any(String));
  expect(writes[0][5]).toMatchObject({
    pageId: "hr.capacity",
    applicationId: "hr",
  });
});

it("does not accept grade lookup access in place of job lookup access", async () => {
  api.permissions = api.permissions.filter((p) => p !== "hr.job.options");
  api.permissions.push("hr.grade.options");
  mount();
  expect(await screen.findByText("人事专员")).toBeVisible();
  expect(screen.queryByRole("button", { name: "调整编制" })).toBeNull();
  expect(api.execute).not.toHaveBeenCalled();
});

it("keeps a list-only viewer on the plan and adjustment history", async () => {
  api.permissions = ["hr.capacity.list"];
  mount();
  expect(await screen.findByText("人事专员")).toBeVisible();
  expect(screen.getByText("缺编")).toBeVisible();
  expect(screen.getByText(/2026-04-30/)).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "调整编制" }),
  ).not.toBeInTheDocument();
  expect(api.execute).not.toHaveBeenCalled();
});
