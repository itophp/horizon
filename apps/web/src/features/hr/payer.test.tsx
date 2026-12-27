import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  render,
  screen,
  within,
  waitFor,
  fireEvent,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Routes, Route } from "react-router";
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
    account: { id: 7, memberships: [] },
    tenantId: "tenant",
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
const app = apps.find((item) => item.id === "hr")!.protocol!;
function mount(path = "/hr/payers/42") {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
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
  return userEvent.setup();
}

beforeEach(async () => {
  vi.resetAllMocks();
  await changeLanguage("zh-CN", false);
  api.permissions = [
    "hr.payer.list",
    "hr.payer.get",
    "hr.payer.authorize",
    "hr.payer.assign",
  ];
  const payer = { id: "42", name: "华东分公司", code: "EAST" };
  const employee = {
    id: "77",
    name: "陈琳",
    employeeNo: "001",
    day: "2026-02-01",
  };
  api.read.mockImplementation(async (name: string) =>
    name === "application.runtime.tableColumns.read"
      ? {
          canManageGlobal: false,
          canGenerate: false,
          canSuggest: false,
          global: { revision: 0, hidden: [], columns: [] },
          personal: { revision: 0, hidden: [], columns: [] },
        }
      : name === "hr.payer.list"
        ? { items: [{ ...payer, operators: 1 }], unassigned: [employee] }
        : {
            ...payer,
            grants: [
              {
                id: 8,
                name: "赵敏",
                code: "zhaomin",
                changedAt: "2026-01-01T01:00:00Z",
              },
            ],
            assignments: [{ ...employee, until: "" }],
          },
  );
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: "4", revision: 2 },
  });
});
it("confirms a specific operator before revocation without needing directory access", async () => {
  const user = mount();
  await user.click(await screen.findByRole("button", { name: "操作" }));
  await user.click(await screen.findByRole("menuitem", { name: "撤销授权" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/赵敏（zhaomin）.*华东分公司/)).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "确认撤销" }));
  await waitFor(() =>
    expect(
      api.read.mock.calls.filter(([name]) => name === "hr.payer.get").length,
    ).toBeGreaterThan(1),
  );
  expect(api.execute.mock.calls[0][0]).toBe("hr.payer.authorize");
  expect(api.execute.mock.calls[0][2]).toEqual({
    payerId: 42,
    accountId: 8,
    granted: false,
  });
  expect(api.execute.mock.calls[0][3]).toEqual(expect.any(String));
});
it("opens an entity from the list and preserves zero-padded employee numbers", async () => {
  const user = mount("/hr/payers");
  expect(await screen.findByText("陈琳")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "操作" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "发薪主体详情" }),
  );
  await user.click(await screen.findByRole("button", { name: "分配员工" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("生效日期"), {
    target: { value: "2026-03-01" },
  });
  fireEvent.change(dialog.getByLabelText("员工工号（每行一个）"), {
    target: { value: "001\r\n  047 \n" },
  });
  await user.click(dialog.getByRole("button", { name: "确认分配" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0][0]).toBe("hr.payer.assign");
  expect(api.execute.mock.calls[0][2]).toEqual({
    payerId: 42,
    day: "2026-03-01",
    employeeNos: ["001", "047"],
  });
});
it("does not show employee history or mutations to the entity reader", async () => {
  api.permissions = ["hr.payer.get"];
  mount();
  expect(await screen.findByText("zhaomin")).toBeVisible();
  expect(screen.queryByText("陈琳")).toBeNull();
  expect(screen.queryByRole("button", { name: "操作" })).toBeNull();
  expect(screen.queryByRole("button", { name: "分配员工" })).toBeNull();
  expect(api.execute).not.toHaveBeenCalled();
});
