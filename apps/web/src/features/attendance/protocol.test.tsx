import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  within,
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
const app = apps.find((item) => item.id === "attendance")!.protocol!;
function mount(path: string, data: unknown, permissions: string[] = []) {
  api.permissions = permissions;
  api.read.mockImplementation(async (name: string) =>
    name === "application.runtime.tableColumns.read"
      ? {
          canManageGlobal: false,
          canGenerate: false,
          canSuggest: false,
          global: { revision: 0, hidden: [], columns: [] },
          personal: { revision: 0, hidden: [], columns: [] },
        }
      : data,
  );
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
}

const day = {
  id: "1",
  date: "2026-12-11",
  employeeNo: "E023",
  displayName: "Robin",
  payType: "monthly",
  holiday: "none",
  issue: "missing_out",
  punches: "08:40:00",
};
const page = { page: 1, pageSize: 20, total: 1 };
const review = {
  ...day,
  employeeId: 23,
  revision: 0,
  basis: "b".repeat(64),
  ready: true,
  minutes: 0,
  holidayMinutes: 0,
  attendance: "none",
  holidayWork: "none",
  reason: "",
};

beforeEach(async () => {
  vi.resetAllMocks();
  api.execute.mockResolvedValue({ status: "succeeded", data: { id: 7 } });
  await changeLanguage("zh-CN", false);
});

it("keeps all missing punches visible when browsing a later page of personal records", async () => {
  mount("/attendance?page=2", {
    ...page,
    page: 2,
    total: 21,
    reminders: [
      { id: "1", date: "2026-12-24", punches: "16:15:00", issue: "missing_in" },
    ],
    items: [{ ...day, id: "21", issue: "not_due", remind: false }],
  });
  expect(await screen.findByText("缺上班卡")).toBeVisible();
  expect(screen.getByText("待核对打卡")).toBeVisible();
  expect(screen.getByText("08:40:00")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "attendance.self.list")?.[1],
  ).toEqual({ filters: [], page: 2, pageSize: 20 });
  expect(screen.queryByText("认定出勤")).not.toBeInTheDocument();
});

it("distinguishes an empty reminder queue from an incomplete day", async () => {
  mount("/attendance", {
    ...page,
    reminders: [],
    items: [{ ...day, issue: "pending", remind: false }],
  });
  expect(await screen.findByText("当前日期范围内没有缺卡待办。")).toBeVisible();
  expect(screen.getByText("待核实")).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

const request = {
  id: "42",
  date: day.date,
  revision: 3,
  kind: "correction",
  period: "pm",
  time: "17:33",
  direction: "out",
  reason: "Check reader log",
  exempt: false,
  route: "Manager",
  stage: "preview",
  previewId: "example-preview",
};

it("asks the employee to confirm the unchanged approval preview before dispatch", async () => {
  const user = userEvent.setup();
  mount("/attendance/requests?dialog=edit&id=42", { items: [request] });
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByDisplayValue("Manager")).toBeDisabled();
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "提交审批" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.request.submit",
    "1.0.0",
    {
      id: "42",
      revision: 3,
      previewId: "example-preview",
    },
  ]);
});

it("queues a refresh against the string request ID without resubmitting", async () => {
  const user = userEvent.setup();
  mount("/attendance/requests", {
    items: [{ ...request, stage: "submitted" }],
  });
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  const refresh = await screen.findByRole("menuitem", { name: "请求刷新审批" });
  expect(
    screen.queryByRole("menuitem", { name: "提交审批" }),
  ).not.toBeInTheDocument();
  await user.click(refresh);
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.request.sync",
    "1.0.0",
    { id: "42", revision: 3 },
  ]);
});

it("submits reviewed minutes with the selected employee, day and evidence revision", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance/hourly?dialog=edit&id=1",
    {
      ...page,
      items: [{ ...review, issue: "hourly_pending", payType: "hourly" }],
    },
    ["attendance.hourly.list", "attendance.hourly.confirm"],
  );
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByText("普通出勤")).not.toBeInTheDocument();
  const total = dialog.getByRole("spinbutton", { name: /总工时/ });
  await user.clear(total);
  await user.type(total, "450");
  await user.type(
    dialog.getByRole("textbox", { name: /说明与依据/ }),
    "Work log",
  );
  await user.click(dialog.getByRole("button", { name: "认定工时" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.hourly.confirm",
    "1.0.0",
    {
      employeeId: 23,
      date: day.date,
      revision: 0,
      basis: review.basis,
      minutes: 450,
      holidayMinutes: 0,
      reason: "Work log",
    },
  ]);
});

it("keeps minute fields and coverage controls off a salaried view with only review access", async () => {
  mount("/attendance/monthly", { ...page, items: [review] }, [
    "attendance.monthly.list",
  ]);
  expect(await screen.findByText(day.displayName)).toBeVisible();
  expect(screen.getByText("普通出勤")).toBeVisible();
  expect(screen.queryByText(/总工时/)).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "确认来源到齐" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: i18n.t("admin:fields.actions") }),
  ).not.toBeInTheDocument();
});

const period = {
  month: "2026-11",
  latestMonth: "2026-12",
  state: "calculated",
  version: 7,
};
const row = {
  id: "1",
  payType: "monthly",
  displayName: day.displayName,
  employeeNo: day.employeeNo,
  department: "Production",
  state: "calculated",
  days: "19.5",
  saturdays: "2",
  target: "2",
  delta: "0",
  holidayWork: "0.5",
  hours: "",
  holidayHours: "",
  pending: 0,
};

it("separates monthly credits from hourly time and closes only the displayed calculation", async () => {
  const user = userEvent.setup();
  mount(
    "/attendance/period?month=2026-11",
    {
      ...period,
      items: [
        row,
        {
          ...row,
          id: "2",
          payType: "hourly",
          hours: "7:30",
          holidayHours: "0:00",
        },
      ],
    },
    ["attendance.period.list", "attendance.period.close"],
  );
  const hours = await screen.findByText("7:30");
  const monthly = screen.getByText("19.5");
  expect(hours.closest("table")).not.toBe(monthly.closest("table"));
  expect(
    within(hours.closest("table")!).queryByText("周六标准（天）"),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "核算本月" }),
  ).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "确认封账" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "确认封账" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.period.close",
    "1.0.0",
    { month: period.month, version: 7 },
  ]);
});

it("hides the close action for stale results and resolves English labels", async () => {
  await changeLanguage("en", false);
  mount(
    "/attendance/period?month=2026-11",
    { ...period, state: "stale", items: [] },
    [
      "attendance.period.list",
      "attendance.period.calculate",
      "attendance.period.close",
    ],
  );
  expect(await screen.findByText("Recalculation required")).toBeVisible();
  expect(screen.getByRole("button", { name: "Calculate month" })).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: "Close month" }),
  ).not.toBeInTheDocument();
});

it("keeps conflicting imports out of the confirmation path", async () => {
  mount(
    "/attendance/batches/9",
    {
      id: 9,
      source: "device",
      from: day.date,
      until: day.date,
      devices: "K1",
      createdAt: day.date,
      status: "preview",
      total: 1,
      matched: 0,
      duplicates: 0,
      conflicts: 1,
      errors: 0,
      items: [
        {
          line: 2,
          employeeNo: day.employeeNo,
          deviceId: "K1",
          personNo: "P2",
          punchedAt: day.date + " 08:40:00",
          direction: "in",
          sourceType: "",
          sourceNo: "S1",
          status: "conflict",
          issue: "changed",
        },
      ],
    },
    ["attendance.batch.get", "attendance.device.commit"],
  );
  expect(await screen.findByText("同一流水号的内容已变更")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "确认导入" }),
  ).not.toBeInTheDocument();
});

it("previews multiline device data without committing it or fetching WeCom batches", async () => {
  const user = userEvent.setup();
  mount("/attendance/device", { items: [], total: 0 }, [
    "attendance.batch.list",
    "attendance.device.preview",
  ]);
  await user.click(await screen.findByRole("button", { name: "预览导入" }));
  const dialog = within(await screen.findByRole("dialog"));
  const csv =
    "employeeNo,deviceId,personNo,punchedAt,direction,sourceNo\nE023,K1,4,2026-12-11 08:40:00,in,S1";
  fireEvent.change(dialog.getByLabelText("起始日期"), {
    target: { value: day.date },
  });
  fireEvent.change(dialog.getByLabelText("截止日期"), {
    target: { value: day.date },
  });
  await user.type(dialog.getByRole("textbox", { name: "设备编号" }), "K1");
  fireEvent.change(dialog.getByRole("textbox", { name: /CSV 内容/ }), {
    target: { value: csv },
  });
  await user.click(dialog.getByRole("button", { name: "预览导入" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "attendance.device.preview",
    "1.0.0",
    { from: day.date, until: day.date, devices: "K1", csv },
  ]);
  expect(
    api.read.mock.calls.find(([name]) => name === "attendance.batch.list")?.[1],
  ).toEqual({ source: "device" });
});
