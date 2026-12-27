import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { PayTypeActions, PayTypeEditor } from "./paytype";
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
  id: "14",
  name: "刘宁",
  employeeNo: "HR16",
  department: "运营部",
  job: "调度员",
  day: "2026-04-10",
  postingDate: "2026-03-10",
  postingRevision: 2,
  baseId: 8,
  defaultId: 7,
  payType: "monthly",
  source: "personal",
  transfer: "none",
  previousType: "",
  jobDefault: "hourly",
  effectiveDate: "2026-04-02",
};
const move = {
  changeId: "move-2",
  job: "分拣员",
  effectiveDate: "2026-04-16",
  priorId: 8,
  baseId: 0,
  defaultId: 9,
  choice: "",
  previousType: "monthly",
  jobDefault: "monthly",
};
const emit = vi.fn<RuntimeProps["emit"]>();
const events = [
  "decide",
  "assign",
  "jobOptions",
  "setDefault",
  "date",
  "reload",
];

function mount(data: unknown, defaults = false) {
  const client = new QueryClient();
  const Area = defaults ? PayTypeActions : PayTypeEditor;
  const view = (value: unknown) => (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <Area
            emit={emit}
            events={events}
            readOnly={false}
            data={value}
            props={{}}
          />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  const mounted = render(view(data));
  return {
    user: userEvent.setup(),
    update: (value: unknown) => mounted.rerender(view(value)),
  };
}
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.payType.get",
    "hr.payType.assign",
    "hr.payType.decide",
    "hr.payType.setDefault",
    "hr.job.options",
  ];
  emit.mockReset().mockImplementation((name, _, options) => {
    if (name === "jobOptions")
      options?.onResult?.({
        items: [{ id: 45, code: "OP", label: "调度员", active: true }],
      });
    else if (name !== "reload") options?.onResult?.({ id: 24 });
  });
});

it("requires a choice when the original and new pay types coincide", async () => {
  const { user } = mount({ person, moves: [move] });
  await user.click(screen.getByRole("button", { name: "选择调岗薪制" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getAllByRole("radio")).toHaveLength(2);
  expect(dialog.queryByRole("radio", { checked: true })).toBeNull();
  const save = dialog.getByRole("button", { name: "确认登记" });
  await user.click(save);
  expect(emit).not.toHaveBeenCalled();
  await user.click(dialog.getByText("沿用原个人指定（月薪）"));
  await user.click(save);
  await waitFor(() => expect(emit).toHaveBeenCalledWith("reload"));
  expect(emit.mock.calls[0].slice(0, 2)).toEqual([
    "decide",
    {
      id: person.id,
      changeId: move.changeId,
      priorId: 8,
      defaultId: 9,
      baseId: 0,
      choice: "retain",
      requestId: expect.any(String),
    },
  ]);
});

it("distinguishes personal pay from a new job default and blocks a stale assignment", async () => {
  const { user, update } = mount({ person, moves: [] });
  expect(screen.getByText("月薪")).toBeVisible();
  expect(screen.getByText("时薪")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "调整个人薪制" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByText("采用岗位默认（时薪）"));
  update({ person: { ...person, defaultId: 20 }, moves: [] });
  expect(dialog.getByRole("button", { name: "确认登记" })).toBeDisabled();
  expect(emit).not.toHaveBeenCalled();
});

it("keeps personal changes and transfer decisions independently authorized", () => {
  session.permissions = ["hr.payType.get", "hr.payType.assign"];
  mount({ person, moves: [move] });
  expect(screen.queryByRole("button", { name: "选择调岗薪制" })).toBeNull();
  expect(screen.getByRole("button", { name: "调整个人薪制" })).toBeEnabled();
});

it("saves the effective job default version, ignoring a later version", async () => {
  const day = "2026-04-10";
  const { user } = mount(
    {
      day,
      items: [
        { id: 9, jobId: 45, payType: "monthly", effectiveDate: "2026-05-01" },
        { id: 8, jobId: 45, payType: "hourly", effectiveDate: "2026-03-01" },
      ],
    },
    true,
  );
  await user.click(screen.getByRole("button", { name: "登记岗位默认薪制" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("combobox", { name: "岗位" }));
  await user.click(await screen.findByRole("option", { name: "调度员 · OP" }));
  expect(await dialog.findByText(/2026-03-01/)).toBeVisible();
  await user.click(dialog.getByText("月薪"));
  await user.click(dialog.getByRole("button", { name: "确认登记" }));
  await waitFor(() => expect(emit).toHaveBeenCalledWith("reload"));
  expect(
    emit.mock.calls.find(([event]) => event === "setDefault")?.[1],
  ).toEqual({
    jobId: 45,
    payType: "monthly",
    effectiveDate: day,
    baseId: 8,
    requestId: expect.any(String),
  });
});

it("opens the same historical day from the Runtime employee list", async () => {
  const apps = JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[];
  const app = apps.find((item) => item.id === "hr")!.protocol!;
  const user = userEvent.setup();
  session.permissions = [
    "hr.payType.list",
    "hr.payType.get",
    "hr.payType.assign",
  ];
  session.read.mockImplementation(async (name: string) =>
    name === "hr.payType.list"
      ? {
          day: person.day,
          items: [person],
          monthly: 1,
          hourly: 0,
          pending: 0,
          page: 1,
          pageSize: 20,
          total: 1,
        }
      : { person, history: [], moves: [] },
  );
  render(
    <MemoryRouter initialEntries={["/hr/pay-types?day=" + person.day]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <Routes>
            {app.pages
              .filter(
                (page) =>
                  page.id === "hr.payTypes" || page.id === "hr.payTypeDetail",
              )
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
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "员工薪制" }));
  expect(
    await screen.findByRole("button", { name: "调整个人薪制" }),
  ).toBeEnabled();
  expect(
    session.read.mock.calls.find(([name]) => name === "hr.payType.get")?.[1],
  ).toEqual({ id: person.id, day: person.day });
});
