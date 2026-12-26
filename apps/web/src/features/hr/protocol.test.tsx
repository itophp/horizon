import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  render,
  screen,
  within,
  fireEvent,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Routes, Route } from "react-router";
import { it, beforeEach, expect, vi } from "vitest";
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
const app = apps.find((item) => item.id === "hr")!.protocol!;
function mount(path: string) {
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
                      applicationVersion: "1.0.0",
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
const key = { id: "example-hire", revision: 8 };
const row = {
  caseNo: key.id,
  name: "张某",
  department: "生产部",
  owner: "经办人甲",
  job: "操作员",
  arrivalDate: "2026-12-12",
  status: "confirmed",
  provision: "pending",
  employeeNo: "EMP-1",
  actualDate: "2026-12-12",
  issue: "pending",
};
const list = {
  items: [row],
  all: 1,
  ready: 0,
  approval: 0,
  overdue: 0,
  draft: 0,
  employees: 1,
  exceptions: 1,
  today: 0,
  total: 1,
};
const profile = {
  name: row.name,
  employeeNo: "EMP-1",
  mobile: "13800000000",
  job: row.job,
};
const employee = {
  id: 2,
  accountId: 0,
  employeeNo: "EMP-1",
  state: "pending",
  issue: "",
  actualDate: row.actualDate,
  activation: 0,
  externalDepartment: 6,
};
beforeEach(async () => {
  vi.resetAllMocks();
  api.permissions = [
    "hr.onboarding.list",
    "hr.provisioning.run",
    "hr.provisioning.get",
  ];
  await changeLanguage("zh-CN", false);
});
it("renders the generated HR workspace and opens a scoped account task without a dossier grant", async () => {
  const user = userEvent.setup();
  api.read.mockImplementation(async (name: string) =>
    name === "hr.onboarding.list"
      ? list
      : { ...key, department: row.department, profile, employee },
  );
  mount("/hr");
  expect(await screen.findByText(row.name)).toBeVisible();
  expect(screen.getByText("今日应到")).toBeVisible();
  expect(screen.queryByText("查看档案")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "员工花名册" }));
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  const open = await screen.findByRole("menuitem", { name: "办理账号开通" });
  expect(
    screen.queryByRole("menuitem", { name: "查看档案" }),
  ).not.toBeInTheDocument();
  await user.click(open);
  expect(await screen.findByText(profile.mobile)).toBeVisible();
  expect(api.read.mock.calls.map((args) => args[0])).not.toContain(
    "hr.onboarding.get",
  );
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.provisioning.get")?.[1],
  ).toEqual({ id: key.id });
  expect(api.execute).not.toHaveBeenCalled();
});
it("maps confirmation and committed revision into distinct Runtime calls", async () => {
  const user = userEvent.setup();
  api.permissions.push("hr.onboarding.get", "hr.onboarding.confirm");
  api.read.mockImplementation(async (name: string) =>
    name === "hr.onboarding.list"
      ? {
          ...list,
          ready: 1,
          items: [
            {
              ...row,
              status: "ready",
              provision: "none",
              employeeNo: "",
              actualDate: "",
              issue: "",
            },
          ],
        }
      : {
          ...key,
          department: row.department,
          profile,
          employee: { ...employee, state: "none", id: 0, actualDate: "" },
          supervisor: "负责人乙",
          status: "ready",
          stage: "submitted",
          history: [],
          assignments: [],
          appointments: [],
          documents: [],
          duplicate: false,
          issues: [],
          registration: {
            groups: [],
            materials: [],
            approvalFields: ["name"],
            arrivalFields: ["mobile", "employeeNo"],
          },
          approval: {
            externalNo: "00123",
            businessStatus: "approved",
            syncStatus: "synced",
            reason: "",
            instanceId: "request-id",
            nodes: [{ name: "用人部门负责人", names: ["负责人乙"] }],
            values: { job: "操作员" },
          },
        },
  );
  api.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "hr.onboarding.confirm"
        ? { id: key.id, revision: 9 }
        : { id: key.id, revision: 12, state: "complete", issue: "" },
  }));
  mount("/hr/ready");
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "查看档案" }));
  await waitFor(() =>
    expect(
      api.read.mock.calls.find(([name]) => name === "hr.onboarding.get")?.[1],
    ).toEqual({ id: key.id }),
  );
  await user.click(await screen.findByRole("button", { name: "确认入职" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("实际入职日"), {
    target: { value: "2026-12-12" },
  });
  await user.click(dialog.getByRole("button", { name: "确认入职" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(2));
  const [confirm, provision] = api.execute.mock.calls;
  expect(confirm[0]).toBe("hr.onboarding.confirm");
  expect(confirm[2]).toEqual({ ...key, actualDate: "2026-12-12" });
  expect(provision[0]).toBe("hr.provisioning.run");
  expect(provision[2]).toEqual({ id: key.id, revision: 9 });
  expect(confirm[3]).not.toEqual(provision[3]);
  expect(confirm[5]).toMatchObject({
    applicationId: "hr",
    pageId: "hr.dossier",
  });
});
