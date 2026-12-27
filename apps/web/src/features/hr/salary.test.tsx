import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Routes, Route } from "react-router";
import { readFileSync } from "node:fs";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";

const session = vi.hoisted(() => ({
  permissions: [] as string[],
  read: vi.fn(),
  execute: vi.fn(),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: session.read,
  runtimeExecute: session.execute,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 15, memberships: [] },
    permissions: session.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_: string, fallback: unknown) => fallback,
  }),
}));

const person = {
  id: "7",
  name: "测试成员",
  employeeNo: "EMP-007",
  payer: "研发",
  payerId: 4,
  today: "2026-05-01",
  since: "2026-03-01",
  until: "",
  tasks: [{ day: "2026-03-01", source: "start", kind: "arrival" }],
  history: [],
};
const plan = {
  id: 11,
  label: "技术月薪",
  code: "T1",
  basis: "monthly",
  incentive: "none",
  version: 3,
  items: [{ name: "交通", code: "TR", source: "profile" }],
};
const app = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).find((a) => a.id === "hr")!.protocol!;
function mount(data: unknown, kind = "monthly") {
  session.read.mockImplementation(async (name: string) =>
    name === "hr.salary.get" ? data : { columns: [] },
  );
  session.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "hr.salary.context"
        ? {
            payType: kind,
            payTypeId: 2,
            departmentId: 8,
            job: "工程师",
            previousId: 0,
          }
        : name === "hr.payPlan.options"
          ? { items: [plan] }
          : { id: "9", revision: 1 },
  }));
  render(
    <MemoryRouter initialEntries={["/hr/salaries/7"]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <Routes>
            {app.pages
              .filter((page) => page.route.startsWith("/hr/salaries"))
              .map((page) => (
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
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );

  return userEvent.setup();
}
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.salary.get",
    "hr.salary.context",
    "hr.salary.request",
    "hr.salary.apply",
    "hr.salary.review",
    "hr.payPlan.options",
  ];
  session.read.mockReset();
  session.execute.mockReset();
});
it("submits a dated salary and only the profile items from the selected plan", async () => {
  const user = mount(person);
  await user.click(await screen.findByRole("button", { name: "办理核薪" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("button", { name: "核对当日薪制" }));
  await user.click(
    await dialog.findByRole("combobox", { name: "适用薪资方案" }),
  );
  await user.click(
    await screen.findByRole("option", { name: "技术月薪 · T1" }),
  );
  fireEvent.change(await dialog.findByLabelText("月标准（元）"), {
    target: { value: "7230.01" },
  });
  fireEvent.change(dialog.getByLabelText("交通（元）"), {
    target: { value: "0" },
  });
  await user.click(dialog.getByRole("button", { name: "提交复核" }));
  await waitFor(() =>
    expect(
      session.execute.mock.calls.some(([name]) => name === "hr.salary.request"),
    ).toBe(true),
  );
  const call = session.execute.mock.calls.find(
    ([name]) => name === "hr.salary.request",
  )!;
  expect(JSON.stringify(call)).toContain('"standard":"7230.01"');
  expect(JSON.stringify(call)).toContain(
    '"fixed":[{"code":"TR","amount":"0"}]',
  );
  expect(JSON.stringify(call)).toContain('"payTypeId":2');
  expect(JSON.stringify(call)).toContain('"source":"start"');
});
it("keeps an unverified pay basis out of the plan and salary form", async () => {
  const user = mount(person, "pending");
  await user.click(await screen.findByRole("button", { name: "办理核薪" }));
  await user.click(await screen.findByRole("button", { name: "核对当日薪制" }));
  expect(await screen.findByText(/当天薪制待核/)).toBeVisible();
  expect(screen.queryByRole("combobox")).toBeNull();
  expect(session.execute).toHaveBeenCalledTimes(1);
});
const record = {
  id: "5",
  revision: 1,
  stage: "pending",
  source: "start",
  day: person.since,
  kind: "initial",
  plan: "技术月薪",
  planVersion: 3,
  basis: "monthly",
  incentive: "none",
  snapshot: {
    departmentId: 8,
    standard: "7230.01",
    fixed: [],
    reason: "",
    job: "工程师",
    previousId: 0,
  },
  own: true,
};
it("withholds approval from the maker", async () => {
  mount({ ...person, history: [record] });
  expect(await screen.findByText("制单人不能复核本单。")).toBeVisible();
  expect(screen.queryByRole("button", { name: "复核通过" })).toBeNull();
  expect(screen.queryByRole("button", { name: "确认生效" })).toBeNull();
});

it("allows a different operator to review the exact pending version", async () => {
  const user = mount({ ...person, history: [{ ...record, own: false }] });
  await user.click(await screen.findByRole("button", { name: "复核通过" }));
  const modal = within(await screen.findByRole("dialog"));
  expect(modal.getByText("7230.01")).toBeVisible();
  await user.click(modal.getByRole("button", { name: "复核通过" }));
  await waitFor(() =>
    expect(
      session.execute.mock.calls.some(([name]) => name === "hr.salary.review"),
    ).toBe(true),
  );
  const call = session.execute.mock.calls.find(
    ([name]) => name === "hr.salary.review",
  )!;
  expect(JSON.stringify(call)).toContain('"approve":true');
  expect(JSON.stringify(call)).toContain('"revision":1');
  expect(JSON.stringify(call)).not.toContain("7230.01");
});
it("shows the pending date without a premature activation button", async () => {
  mount({
    ...person,
    history: [{ ...record, day: "2026-05-02", stage: "approved", revision: 2 }],
  });
  expect(await screen.findByText("到达生效日后方可确认。")).toBeVisible();
  expect(screen.queryByRole("button", { name: "确认生效" })).toBeNull();
});
