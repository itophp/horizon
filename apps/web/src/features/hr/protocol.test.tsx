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
import { it, beforeEach, expect, onTestFinished, vi } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { i18n, changeLanguage } from "@/i18n";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  execute: vi.fn(),
  download: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
vi.mock("@/features/governance/shared", async (original) => ({
  ...(await original<typeof import("@/features/governance/shared")>()),
  downloadContent: api.download,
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
const key = { id: "example-hire", revision: 8 };

const workerPermissions = [
  "list",
  "create",
  "get",
  "update",
  "end",
  "export",
].map((action) => "hr.temporaryWorker." + action);
const worker = {
  id: "8",
  revision: 1,
  employeeNo: "L0001",
  name: "李明",
  startDate: "2025-03-01",
  endDate: "",
  status: "active",
};
it("exports the filtered temporary worker register using the server workbook", async () => {
  const user = userEvent.setup();
  api.permissions = workerPermissions;
  const filters = [{ key: "company", condition: "contains", value: "Plant" }];
  api.read.mockResolvedValue({
    items: [worker],
    page: 1,
    pageSize: 20,
    total: 1,
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { content: "UEs=", count: 1 },
  });
  mount(
    "/hr/temporary-workers?" +
      new URLSearchParams({ "filters.roster": JSON.stringify(filters) }),
  );
  await screen.findByText(worker.employeeNo);
  await user.click(
    await screen.findByRole("button", { name: "导出临时工档案" }),
  );
  await waitFor(() =>
    expect(api.download).toHaveBeenCalledWith(
      "temporary-workers.xlsx",
      new Uint8Array([80, 75]),
      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
    ),
  );
  expect(api.execute.mock.calls[0][0]).toBe("hr.temporaryWorker.export");
  expect(api.execute.mock.calls[0][2]).toEqual({ view: "all", filters });
  await user.click(screen.getByRole("tab", { name: "离职" }));
  await waitFor(() =>
    expect(
      api.read.mock.calls.some(
        ([name, args]) =>
          name === "hr.temporaryWorker.list" && args.view === "departed",
      ),
    ).toBe(true),
  );
});
it("creates a temporary worker without a login or optional fields", async () => {
  const user = userEvent.setup();
  api.permissions = [
    ...workerPermissions,
    "hr.directory.options",
    "hr.job.options",
  ];
  api.read.mockImplementation(async (name: string) =>
    name === "hr.temporaryWorker.list"
      ? { items: [], page: 1, pageSize: 20, total: 0 }
      : { items: [] },
  );
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: "1", revision: 1 },
  });
  mount("/hr/temporary-workers/create");
  await user.type(await screen.findByLabelText(/工号/), "L0034");
  await user.type(screen.getByLabelText(/姓名/), "李明");
  fireEvent.change(screen.getByLabelText(/入职日期/), {
    target: { value: "2025-03-01" },
  });
  await user.click(screen.getByRole("button", { name: /保存|提交|创建/ }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute.mock.calls[0][0]).toBe("hr.temporaryWorker.create");
  expect(api.execute.mock.calls[0][2]).toMatchObject({
    employeeNo: "L0034",
    startDate: "2025-03-01",
    profile: { name: "李明" },
  });
});
it.each(["update", "end"])(
  "saves the temporary worker %s form at the loaded revision",
  async (op) => {
    const user = userEvent.setup();
    api.permissions = [
      ...workerPermissions,
      "hr.directory.options",
      "hr.job.options",
    ];
    api.read.mockImplementation(async (name: string) =>
      name === "hr.temporaryWorker.get"
        ? {
            id: worker.id,
            employeeNo: worker.employeeNo,
            name: worker.name,
            startDate: worker.startDate,
            endDate: worker.endDate,
            revision: 1,
            phone: "0010",
            idNumber: "0099",
          }
        : name === "hr.temporaryWorker.list"
          ? { items: [], page: 1, pageSize: 20, total: 0 }
          : { items: [] },
    );
    api.execute.mockResolvedValue({
      status: "succeeded",
      data: { id: "8", revision: 2 },
    });
    mount("/hr/temporary-workers/" + op + "/8");
    expect(await screen.findByDisplayValue(worker.employeeNo)).toBeDisabled();
    const end = screen.getByLabelText(/用工结束日期/);
    if (op === "end")
      fireEvent.change(end, { target: { value: "2025-04-02" } });
    else {
      await user.clear(screen.getByLabelText(/姓名/));
      await user.type(screen.getByLabelText(/姓名/), "王华");
    }
    await user.click(screen.getByRole("button", { name: /保存|提交/ }));
    await waitFor(() => expect(api.execute).toHaveBeenCalled());
    expect(api.execute.mock.calls[0][0]).toBe("hr.temporaryWorker." + op);
    expect(api.execute.mock.calls[0][2]).toMatchObject({
      id: "8",
      revision: 1,
      ...(op === "end"
        ? { endDate: "2025-04-02" }
        : { profile: { name: "王华", phone: "0010", idNumber: "0099" } }),
    });
  },
);
it("hides temporary worker mutations and downloads from a list-only principal", async () => {
  api.permissions = ["hr.temporaryWorker.list"];
  api.read.mockResolvedValue({
    items: [worker],
    page: 1,
    pageSize: 20,
    total: 1,
  });
  mount("/hr/temporary-workers");
  await screen.findByText(worker.employeeNo);
  for (const label of [
    "录入临时工",
    "导出临时工档案",
    "编辑档案",
    "登记离职",
    "查看档案",
  ]) {
    expect(
      screen.queryByRole("button", { name: label }),
    ).not.toBeInTheDocument();
  }
});
const row = {
  caseNo: key.id,
  name: "张某",
  department: "生产部",
  owner: "经办人甲",
  job: "操作员",
  arrivalDate: "2026-12-12",
  status: "confirmed",
  supplement: "none",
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
  expect(screen.getByPlaceholderText(i18n.t("hr:search"))).toBeVisible();
  expect(await screen.findByText("今日应到")).toBeVisible();
  expect(screen.queryByText("查看档案")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "入职建档与开通" }));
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
it("cancels a draft from the workspace without reading a private dossier and refreshes the list", async () => {
  const user = userEvent.setup();
  api.permissions = ["hr.onboarding.list", "hr.onboarding.cancel"];
  let cancelled = false;
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name !== "hr.onboarding.list") throw new Error(name);
    return {
      ...list,
      items: [
        {
          ...row,
          status: cancelled ? "cancelled" : "draft",
          revision: key.revision,
        },
      ],
      draft: cancelled ? 0 : 1,
    };
  });
  api.execute.mockImplementation(async () => {
    cancelled = true;
    return {
      status: "succeeded",
      data: { ...key, revision: key.revision + 1 },
    };
  });
  mount("/hr");
  const target = await screen.findByRole("row", { name: new RegExp(row.name) });
  await user.click(
    within(target).getByRole("button", {
      name: i18n.t("admin:fields.actions"),
    }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "取消入职" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(row.name)).toBeVisible();
  const reason = dialog.getByRole("textbox", { name: "原因" });
  const submit = dialog.getByRole("button", { name: "取消入职" });
  await user.type(reason, "   ");
  await user.click(submit);
  expect(await dialog.findByRole("alert")).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
  await user.type(reason, "本人放弃入职 ");
  await user.click(submit);
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute.mock.calls[0].slice(0, 4)).toEqual([
    "hr.onboarding.cancel",
    "1.0.0",
    { ...key, reason: "本人放弃入职" },
    expect.any(String),
  ]);
  expect(
    await screen.findByRole("row", { name: /张某.*已取消/ }),
  ).toBeVisible();
  expect(api.read.mock.calls.map(([name]) => name)).not.toContain(
    "hr.onboarding.get",
  );
});

it.each([
  ["draft", false],
  ["confirmed", true],
  ["cancelled", true],
] as const)(
  "hides cancellation for status %s with cancel permission %s",
  async (status, allowed) => {
    const user = userEvent.setup();
    api.permissions = ["hr.onboarding.list", "hr.onboarding.get"];
    if (allowed) api.permissions.push("hr.onboarding.cancel");
    api.read.mockResolvedValue({
      ...list,
      items: [{ ...row, revision: key.revision, status }],
    });
    mount("/hr");
    const target = await screen.findByRole("row", {
      name: new RegExp(row.name),
    });
    await user.click(
      within(target).getByRole("button", {
        name: i18n.t("admin:fields.actions"),
      }),
    );
    expect(
      await screen.findByRole("menuitem", { name: "查看档案" }),
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", { name: "取消入职" }),
    ).not.toBeInTheDocument();
  },
);
it("recognizes a resume before creating an onboarding record and shows its supplement QR code", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.onboarding.list",
    "hr.onboarding.create",
    "hr.onboarding.get",
    "hr.directory.options",
    "hr.resume.recognize",
    "hr.document.upload",
    "file.upload",
    "assistant:use",
  ];
  const registration = {
    groups: [
      { key: "personal", fields: ["name", "mobile"] },
      { key: "appointment", fields: ["departmentId", "job"] },
      { key: "education", multiple: true, fields: ["school"] },
      {
        key: "experience",
        multiple: true,
        fields: ["employer", "responsibility"],
      },
      {
        key: "projects",
        multiple: true,
        fields: ["start", "end", "projectName", "role", "description"],
      },
    ],
    materials: ["resume"],
    approvalFields: ["name", "departmentId", "job"],
    arrivalFields: ["mobile"],
  };
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name === "hr.onboarding.list") return { ...list, registration };
    throw new Error(name);
  });
  const candidate = { name: "陈晓岚", mobile: "13800000021" };
  const education = { school: "示例大学" };
  const job = { employer: "示例工厂", responsibility: "编制工艺\n跟进试产" };
  const project = {
    projectName: "产线升级",
    role: "工艺工程师",
    description: "设计工装\n调试设备",
  };
  api.execute.mockImplementation(async (name: string) => {
    if (name === "hr.resume.recognize")
      return {
        status: "succeeded",
        data: {
          items: [
            {
              group: "personal",
              values: { name: candidate.name },
              evidence: candidate.name,
              page: 1,
            },
            {
              group: "education",
              values: education,
              evidence: education.school,
              page: 2,
            },
            {
              group: "experience",
              values: job,
              evidence: job.employer + "\n" + job.responsibility,
              page: 2,
              endPage: 3,
            },
            {
              group: "projects",
              values: project,
              evidence: Object.values(project).join("\n"),
              page: 2,
            },
          ],
          contacts: { mobile: candidate.mobile },
        },
      };
    if (name === "hr.directory.options")
      return {
        status: "succeeded",
        data: { items: [{ id: 18, code: "D18", label: "制造部" }] },
      };
    if (name !== "hr.onboarding.create") throw new Error(name);
    return {
      status: "succeeded",
      data: {
        id: "new-hire",
        revision: 1,
        supplementExpiresAt: "2027-01-02T08:00:00Z",
      },
    };
  });
  mount("/hr");
  await user.click(await screen.findByRole("button", { name: "新建入职" }));
  const dialog = within(await screen.findByRole("dialog"));
  const file = new File(["%PDF-1.4"], "简历.pdf", { type: "application/pdf" });
  const resume = { name: file.name, content: btoa("%PDF-1.4") };
  const actions = () =>
    api.execute.mock.calls.filter(([name]) => name !== "hr.directory.options");
  expect(actions()).toHaveLength(0);
  expect(dialog.getByText(/PDF 每页都会转成图片/)).toBeVisible();
  await user.upload(dialog.getByLabelText("上传简历"), file);
  const nameField = await dialog.findByDisplayValue(candidate.name);
  expect(nameField).toBeVisible();
  expect(dialog.getByDisplayValue(candidate.mobile)).toBeVisible();
  await user.click(dialog.getByRole("button", { name: "查看识别依据" }));
  expect(
    await dialog.findByText(/第 2 页 · AI 识别文字 示例大学/),
  ).toBeVisible();
  expect(dialog.getByText(/第 2–3 页 · AI 识别文字 示例工厂/)).toBeVisible();
  expect(actions().map(([name, , input]) => [name, input])).toEqual([
    ["hr.resume.recognize", resume],
  ]);
  const create = dialog.getByRole("button", { name: "创建入职" });
  expect(create).toBeDisabled();
  await user.clear(nameField);
  await user.type(nameField, "陈晓蓝");
  await user.click(dialog.getByRole("tab", { name: "学历与履历" }));
  expect(dialog.getByLabelText("主要职责")).toHaveValue(job.responsibility);
  expect(dialog.queryByText("工作经历 · 第 2 条")).not.toBeInTheDocument();
  expect(dialog.getByLabelText("项目名称")).toHaveValue(project.projectName);
  expect(dialog.getByLabelText("项目描述")).toHaveValue(project.description);
  await user.clear(dialog.getByLabelText("项目角色"));
  await user.type(dialog.getByLabelText("项目角色"), "负责人");
  await user.click(dialog.getByRole("combobox", { name: "入职部门" }));
  await user.click(await screen.findByRole("option", { name: "制造部 · D18" }));
  expect(actions()).toHaveLength(1);
  expect(create).toBeEnabled();
  await user.click(create);
  const qr = await screen.findByRole("img", { name: "入职资料补充二维码" });
  expect(qr).toBeVisible();
  expect(qr.getAttribute("src")).toMatch(/^data:image\/svg\+xml,/);
  expect(actions()).toHaveLength(2);
  const [action, , input, requestId] = actions()[1];
  expect(action).toBe("hr.onboarding.create");
  expect(input).toEqual({
    profile: {
      name: "陈晓蓝",
      mobile: candidate.mobile,
      departmentId: 18,
      education: [education],
      experience: [job],
      projects: [{ ...project, role: "负责人" }],
    },
    resume,
    supplementToken: expect.stringMatching(/^[0-9a-f]{64}$/),
  });
  expect(requestId).toEqual(expect.any(String));
  for (const call of actions())
    expect(call[5]).toMatchObject({
      applicationId: "hr",
      pageId: "hr.workspace",
    });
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

const probationEmployee = {
  id: "27",
  revision: 4,
  name: "李彤",
  department: "产品部",
  job: "产品经理",
  probationDue: "2027-03-01",
  goals: "交付试用样品",
};

it("lets a member submit only the projected probation self-review through the generated page", async () => {
  const user = userEvent.setup();
  api.permissions = [];
  api.read.mockResolvedValue({
    items: [
      { ...probationEmployee, canSelfReview: true, canManagerReview: false },
    ],
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: "27", revision: 5 },
  });
  mount("/hr/reviews");
  await user.click(await screen.findByRole("button", { name: "填写自评" }));
  expect(
    screen.queryByRole("button", { name: "评价下属" }),
  ).not.toBeInTheDocument();
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("评价内容"), "目标已完成");
  await user.click(dialog.getByRole("button", { name: "保存评价" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  const [name, , input, operation, , invocation] = api.execute.mock.calls[0];
  expect(name).toEqual("hr.probation.evaluate");
  expect(input).toEqual({
    id: "27",
    revision: 4,
    role: "self",
    review: "目标已完成",
  });
  expect(operation).toEqual(expect.any(String));
  expect(invocation).toMatchObject({
    applicationId: "hr",
    pageId: "hr.reviews",
  });
  await waitFor(() => expect(api.read.mock.calls.length).toBeGreaterThan(1));
  expect(
    new Set(api.read.mock.calls.map(([capability]) => capability)),
  ).toEqual(new Set(["hr.probation.list"]));
});

const { goals, ...current } = probationEmployee;
const staff = {
  ...current,
  employeeNo: "EMP-27",
  supervisor: "刘菲",
  status: "probation",
  actualDate: "2026-12-10",
  today: "2026-12-26",
  onboardingId: "original-case",
  assignment: { job: probationEmployee.job },
  probation: { goals },
  employment: "全职",
  provision: "complete",
  history: [
    {
      index: 1,
      event: "arrival",
      actor: "人事负责人",
      effectiveDate: "2026-12-10",
      at: "2026-12-10T02:00:00Z",
    },
  ],
  changes: [],
};

it("completes an imported employee with a missing main department through the Runtime action", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.get",
    "hr.employee.import",
    "hr.employee.complete",
    "hr.directory.options",
  ];
  const record = {
    ...staff,
    status: "active",
    actualDate: "",
    onboardingId: "",
    department: "",
    assignment: { job: "技术员", supervisorId: 45, employment: "全职" },
  };
  api.read.mockResolvedValue(record);
  api.execute.mockImplementation(async (name: string) => {
    if (name === "hr.directory.options")
      return {
        status: "succeeded",
        data: { items: [{ id: 18, code: "D18", label: "制造部" }] },
      };
    if (name !== "hr.employee.complete") throw new Error(name);
    return {
      status: "succeeded",
      data: { id: record.id, revision: record.revision + 1 },
    };
  });
  mount("/hr/staff/" + record.id);
  await user.click(await screen.findByRole("button", { name: "补齐员工资料" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("实际入职日"), {
    target: { value: "2024-07-01" },
  });
  await user.click(dialog.getByRole("combobox", { name: "所在部门" }));
  await user.click(await screen.findByRole("option", { name: "制造部 · D18" }));
  await user.click(dialog.getByRole("button", { name: "保存资料" }));
  const writes = () =>
    api.execute.mock.calls.filter(([name]) => name === "hr.employee.complete");
  await waitFor(() => expect(writes()).toHaveLength(1));
  const [, version, input, operation, , invocation] = writes()[0];
  expect(version).toBe("1.0.0");
  expect(input).toEqual({
    id: record.id,
    revision: record.revision,
    actualDate: "2024-07-01",
    assignment: { departmentId: 18 },
  });
  expect(operation).toEqual(expect.any(String));
  expect(invocation).toMatchObject({
    applicationId: "hr",
    pageId: "hr.staffDetail",
  });
});

it("opens a personnel case by employee ID and submits an early confirmation draft without reading the original dossier", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.list",
    "hr.employee.get",
    "hr.lifecycle.request",
  ];
  api.read.mockImplementation(async (name: string) =>
    name === "hr.employee.list"
      ? {
          items: [
            {
              name: staff.name,
              employeeNo: staff.employeeNo,
              department: staff.department,
              job: staff.job,
              status: staff.status,
              actualDate: staff.actualDate,
              id: "case-id",
              employeeId: staff.id,
              kind: "transfer",
              step: "applied",
              effectiveDate: "2026-12-20",
              openTasks: 0,
            },
          ],
          total: 1,
          page: 1,
          pageSize: 20,
        }
      : staff,
  );
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: "new-case", revision: 1 },
  });
  mount("/hr/transfer");
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: i18n.t("hr:roster.review") }),
  );
  await user.click(await screen.findByRole("button", { name: "申请转正" }));
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.employee.get")?.[1],
  ).toEqual({ id: "27" });
  expect(screen.queryByText("原始入职档案")).not.toBeInTheDocument();
  const dialog = within(await screen.findByRole("dialog"));
  const date = dialog.getByLabelText("生效日期");
  expect(date).toHaveValue(staff.probationDue);
  fireEvent.change(date, { target: { value: "2027-02-20" } });
  await user.click(dialog.getByRole("button", { name: "保存申请草稿" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  const [name, , input, operation, , invocation] = api.execute.mock.calls[0];
  expect(name).toBe("hr.lifecycle.request");
  expect(input).toEqual({
    id: "27",
    revision: 4,
    kind: "regularization",
    effectiveDate: "2027-02-20",
  });
  expect(operation).toEqual(expect.any(String));
  expect(invocation).toMatchObject({
    applicationId: "hr",
    pageId: "hr.staffDetail",
  });
  expect(api.read.mock.calls.map(([capability]) => capability)).not.toContain(
    "hr.onboarding.get",
  );
});

it("requires HR to confirm a due departure and downloads only the applied record's printable certificate", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.get",
    "hr.lifecycle.apply",
    "hr.lifecycle.task",
  ];
  const departure = {
    id: "leave-1",
    revision: 7,
    kind: "departure",
    settlementStage: "approved",
    status: "ready",
    effectiveDate: staff.today,
    before: { job: staff.job },
    after: { job: staff.job },
    details: { reason: "内部资料" },
    tasks: { certificate: {} },
    approval: {},
  };
  let applied = false;
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name !== "hr.employee.get") throw new Error(name);
    if (!applied) return { ...staff, changes: [departure] };
    return {
      ...staff,
      status: "departed",
      revision: 5,
      changes: [{ ...departure, status: "applied", revision: 8 }],
    };
  });
  api.execute.mockImplementation(async (name: string) => {
    if (name !== "hr.lifecycle.apply") throw new Error(name);
    applied = true;
    return {
      status: "succeeded",
      data: { id: departure.id, revision: 8 },
    };
  });
  mount("/hr/staff/27");
  await user.click(await screen.findByRole("button", { name: "确认离职" }));
  expect(screen.queryByText("离职证明草稿")).not.toBeInTheDocument();
  expect(api.execute).not.toHaveBeenCalled();
  const confirm = within(await screen.findByRole("dialog"));
  expect(confirm.getByText(/企微成员将保留/)).toBeVisible();
  expect(confirm.getByText(/登录及权限回收由账号管理员/)).toBeVisible();
  expect(confirm.queryByRole("checkbox")).toBeNull();
  await user.click(
    confirm.getByRole("button", { name: "确认离职，企微待处理" }),
  );
  await user.click(await screen.findByRole("button", { name: "离职证明草稿" }));
  const [action, , input, requestId] = api.execute.mock.calls[0];
  expect(action).toBe("hr.lifecycle.apply");
  expect(input).toEqual({ id: departure.id, revision: 7 });
  expect(requestId).toEqual(expect.any(String));
  await user.click(
    await screen.findByRole("button", { name: "下载可打印文本" }),
  );
  expect(api.download).toHaveBeenCalledWith(
    "离职证明草稿.txt",
    "\ufeff离职证明（草稿）\n\n李彤 于 2026-12-10 入职，离职前岗位为产品经理，于 2026-12-26 离职。",
    "text/plain;charset=utf-8",
  );
  expect(api.execute).toHaveBeenCalledTimes(1);
});

const register = {
  items: [
    {
      name: row.name,
      employeeNo: row.employeeNo,
      department: row.department,
      job: row.job,
      actualDate: row.actualDate,
      id: "27",
      employeeId: "27",
      status: "probation",
      probationDue: "2026-12-31",
      remaining: "5",
    },
  ],
  total: 1,
  page: 1,
  pageSize: 20,
};
const dashboard = {
  ...register,
  current: 1,
  active: 0,
  probation: 1,
  due: 1,
  late: 0,
  pending: 0,
};
it("loads each departure stage on demand and opens the selected case with the original member token", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.get",
    "hr.employee.list",
    "hr.lifecycle.apply",
    "hr.departure.remove",
  ];
  const wecom = {
    target: "a".repeat(64),
    member: "E***7",
    company: "A Corp",
    state: "pending",
    issue: "",
    code: 0,
    at: "",
  };
  const item = {
    ...register.items[0],
    id: "leave-1",
    changeId: "leave-1",
    employeeId: staff.id,
    name: staff.name,
    kind: "departure",
    effectiveDate: staff.today,
    lastWorkingDay: "2026-12-25",
    step: "ready",
    settlementStage: "approved",
    wecomState: "pending",
    openTasks: 1,
  };
  const change = {
    id: item.id,
    revision: 7,
    kind: item.kind,
    effectiveDate: item.effectiveDate,
    settlementStage: item.settlementStage,
    status: item.step,
    before: { job: staff.job },
    after: { job: staff.job },
    details: { lastWorkingDay: item.lastWorkingDay },
    tasks: { wecom: {} },
    approval: {},
    wecom,
  };
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name === "hr.employee.list") return { ...register, items: [item] };
    if (name === "hr.employee.get")
      return { ...staff, focusedChangeId: item.id, changes: [change] };
    throw new Error(name);
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { id: item.id, revision: 8 },
  });
  mount("/hr/departure");
  const views = () =>
    api.read.mock.calls
      .filter(([name]) => name === "hr.employee.list")
      .map(([, payload]) => payload.view);
  expect(await screen.findByRole("tab", { name: "离职申请" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await waitFor(() => expect(views()).toEqual(["departure"]));
  await user.click(screen.getByRole("tab", { name: "离职结算" }));
  await waitFor(() =>
    expect(views()).toEqual(["departure", "departureSettlement"]),
  );
  await user.click(screen.getByRole("tab", { name: "确认离职" }));
  await waitFor(() =>
    expect(views()).toEqual([
      "departure",
      "departureSettlement",
      "departureConfirm",
    ]),
  );
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: i18n.t("hr:roster.review") }),
  );
  await user.click(await screen.findByRole("button", { name: "确认离职" }));
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.employee.get")?.[1],
  ).toEqual({ id: staff.id, changeId: item.id });
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("checkbox"));
  await user.click(
    dialog.getByRole("button", { name: "确认离职并移除企微成员" }),
  );
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  const [action, , input, , , invocation] = api.execute.mock.calls[0];
  expect(action).toBe("hr.lifecycle.apply");
  expect(input).toEqual({
    id: item.id,
    revision: 7,
    wecomTarget: wecom.target,
    mailboxChecked: true,
  });
  expect(invocation).toMatchObject({
    applicationId: "hr",
    pageId: "hr.departureDetail",
  });
});
it("follows a dashboard exception to a departed employee and records a payment without member access", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.list",
    "hr.employee.get",
    "hr.settlement.get",
    "hr.settlement.pay",
  ];
  const change = {
    id: "case-payment",
    revision: 8,
    kind: "departure",
    effectiveDate: staff.today,
    settlementStage: "approved",
    status: "applied",
    before: { job: staff.job },
    after: {},
    details: {},
    tasks: { wecom: {} },
    approval: {},
    wecom: {
      target: "",
      member: "",
      company: "",
      state: "unknown",
      issue: "uncertain",
      code: 0,
      at: "",
    },
  };
  const item = {
    ...register.items[0],
    id: change.id,
    changeId: change.id,
    employeeId: staff.id,
    kind: change.kind,
    step: change.status,
    effectiveDate: change.effectiveDate,
    settlementStage: change.settlementStage,
    wecomState: change.wecom.state,
    openTasks: 1,
  };
  api.read.mockImplementation(async (name: string, payload) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name === "hr.employee.list") {
      if (payload.view === "departureExceptions")
        return { ...register, items: [item] };
      if (
        payload.view === "departureDue" ||
        payload.view === "departureWaiting"
      )
        return { ...register, items: [], total: 0 };
      return dashboard;
    }
    if (name === "hr.employee.get")
      return {
        ...staff,
        status: "departed",
        focusedChangeId: change.id,
        changes: [change],
      };
    throw new Error(name);
  });
  api.execute.mockImplementation(async (name: string) => {
    if (name === "hr.settlement.get")
      return {
        status: "succeeded",
        data: {
          id: change.id,
          revision: 3,
          own: false,
          stage: "approved",
          canEdit: false,
          canPay: true,
          start: "2026-12-10",
          cutoff: "2026-12-25",
          days: "10",
          minutes: "",
          fullDays: "",
          differenceReason: "",
          attendance: "A",
          note: "",
          lines: [
            {
              kind: "earning",
              name: "工资",
              period: "12",
              quantity: "10",
              unitPrice: "150",
              amount: "1500.00",
              source: "A",
            },
          ],
          gross: "1500.00",
          deduction: "0.00",
          net: "1500.00",
          paid: "0.00",
          due: "1500.00",
          basis: "B",
          trial: "1500.00",
          reviewNote: "",
          salaries: [
            {
              payer: "A",
              basis: "daily",
              day: "2026-12-10",
              plan: "A",
              standard: "150.00",
            },
          ],
          history: [],
          payments: [],
          adjustments: [],
        },
      };
    if (name === "hr.settlement.pay")
      return { status: "succeeded", data: { id: change.id, revision: 4 } };
    throw new Error(name);
  });
  mount("/hr/dashboard");
  for (const [label, view] of [
    ["待复核结算", "departureWaiting"],
    ["到期待确认", "departureDue"],
    ["企微移除异常", "departureExceptions"],
  ]) {
    await user.click(await screen.findByRole("tab", { name: label }));
    await waitFor(() =>
      expect(
        api.read.mock.calls
          .filter(([name]) => name === "hr.employee.list")
          .at(-1)?.[1],
      ).toMatchObject({ view }),
    );
  }
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: i18n.t("hr:roster.review") }),
  );
  await user.click(await screen.findByRole("button", { name: "查看结算单" }));
  await user.click(await screen.findByRole("button", { name: "登记实际付款" }));
  fireEvent.change(screen.getByLabelText("实际支付日"), {
    target: { value: staff.today },
  });
  await user.type(screen.getByLabelText("金额（元）"), "1500.00");
  await user.type(screen.getByLabelText("付款凭证"), "B01");
  await user.click(screen.getByRole("button", { name: "登记实际付款" }));
  await waitFor(() =>
    expect(
      api.execute.mock.calls.map(([name, , payload]) => [name, payload]),
    ).toEqual([
      ["hr.settlement.get", { id: change.id }],
      [
        "hr.settlement.pay",
        {
          id: change.id,
          revision: 3,
          amount: "1500.00",
          day: staff.today,
          reference: "B01",
        },
      ],
    ]),
  );
});
it("links the HR dashboard to the register without exposing ungranted import, export or detail actions", async () => {
  const user = userEvent.setup();
  api.permissions = ["hr.employee.list"];
  api.read.mockResolvedValue(dashboard);
  mount("/hr/dashboard");
  expect(await screen.findByText("7 天内到期")).toBeVisible();
  expect(screen.getByText(row.name)).toBeVisible();
  await user.click(screen.getByRole("button", { name: "员工名册" }));
  await waitFor(() =>
    expect(
      api.read.mock.calls
        .filter(([name]) => name === "hr.employee.list")
        .at(-1)?.[1],
    ).toMatchObject({
      view: "staff",
      filters: [],
    }),
  );
  expect(await screen.findByText(row.name)).toBeVisible();
  expect(screen.queryByText("导入已有员工")).not.toBeInTheDocument();
  expect(screen.queryByText("导出基础花名册")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: i18n.t("admin:fields.actions") }),
  ).not.toBeInTheDocument();
});
it("exports the complete filtered register with formula-safe CSV cells and only basic fields", async () => {
  const user = userEvent.setup();
  api.permissions = ["hr.employee.list", "hr.employee.export"];
  api.read.mockResolvedValue(register);
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: {
      items: [
        {
          ...register.items[0],
          name: " =SUM(1,2)",
          department: '车间"一"',
          privateNote: "hidden",
        },
      ],
    },
  });
  const filters = [{ key: "status", condition: "eq", value: "probation" }];
  mount(
    "/hr/staff?" +
      new URLSearchParams({ "filters.roster": JSON.stringify(filters) }),
  );
  await user.click(
    await screen.findByRole("button", { name: "导出基础花名册" }),
  );
  await screen.findByText("已导出 1 条员工记录");
  expect(api.execute.mock.calls[0][0]).toBe("hr.employee.export");
  expect(api.execute.mock.calls[0][2]).toEqual({ filters });
  expect(api.download).toHaveBeenCalledWith(
    "employees.csv",
    '\ufeff"工号","姓名","所在部门","现任岗位","员工状态","实际入职日"\r\n"EMP-1","\' =SUM(1,2)","车间""一""","操作员","试用期","2026-12-12"',
    "text/csv;charset=utf-8",
  );
});
it("imports a reviewed Excel row with scoped department and supervisor choices", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.employee.list",
    "hr.employee.import",
    "hr.directory.options",
    "document.excel.parse",
  ];
  api.read.mockResolvedValue(register);
  const lines = [
    ["工号", "姓名", "实际入职日", "所在部门", "岗位", "直属主管", "用工形式"],
    ["001", "张某", "2026-12-12", "生产部", "操作员", "张经理", "全职"],
  ];
  const workbook = {
    sheets: ["HR"],
    sheet: "HR",
    rows: lines.map((line, r) => ({
      number: r + 1,
      cells: line.map((value, i) => ({
        address: String.fromCharCode(65 + i) + (r + 1),
        value,
        type: "text",
      })),
    })),
  };
  api.execute.mockImplementation(
    async (name: string, _: string, input: { source?: string }) => ({
      status: "succeeded",
      data:
        name === "document.excel.parse"
          ? workbook
          : name === "hr.directory.options"
            ? {
                items: [
                  input.source === "departments"
                    ? { value: 17, label: "生产部" }
                    : { value: 23, label: "张经理" },
                ],
              }
            : { rows: [{ rowId: 1, employeeId: "27" }] },
    }),
  );
  mount("/hr/import");
  expect(await screen.findByRole("link", { name: "下载模板" })).toHaveAttribute(
    "href",
    "/templates/hr-employees.xlsx",
  );
  await user.upload(
    screen.getByLabelText("Excel 工作簿"),
    new File(["test"], "employees.xlsx"),
  );
  await screen.findByRole("heading", { name: "校对草稿" });
  for (const [field, label] of [
    ["所在部门", "生产部"],
    ["直属主管", "张经理"],
  ]) {
    const name = "第 2 行 · " + field;
    await user.click(screen.getByRole("button", { name }));
    const input = screen.getByRole("textbox", { name });
    await user.clear(input);
    await user.type(input, label);
    await user.click(
      within(input.closest("td")!).getByRole("button", { name: "搜索" }),
    );
    await user.click(screen.getByRole("combobox", { name }));
    await user.click(await screen.findByRole("option", { name: label }));
  }
  await user.click(screen.getByRole("button", { name: "导入 1 行" }));
  await waitFor(() =>
    expect(api.execute.mock.calls.at(-1)?.[0]).toBe("hr.employee.import"),
  );
  expect(api.execute.mock.calls.at(-1)?.[2]).toEqual({
    rows: [
      {
        rowId: 1,
        values: expect.objectContaining({
          employeeNo: "001",
          departmentId: 17,
          supervisorId: 23,
          actualDate: "2026-12-12",
        }),
      },
    ],
  });
  await waitFor(() =>
    expect(
      screen.queryByRole("heading", { name: "校对草稿" }),
    ).not.toBeInTheDocument(),
  );
  expect(await screen.findByText(row.name)).toBeVisible();
});

const selfServiceColumns = {
  canManageGlobal: false,
  canGenerate: false,
  canSuggest: false,
  global: { revision: 0, hidden: [], columns: [] },
  personal: { revision: 0, hidden: [], columns: [] },
};

it("opens the generated self-service page without HR grants and refreshes the employee's own requests", async () => {
  const user = userEvent.setup();
  api.permissions = [];
  const application = {
    id: "my-certificate",
    revision: 1,
    kind: "certificate",
    status: "pending",
    employeeId: staff.id,
    name: staff.name,
    employeeNo: staff.employeeNo,
    department: staff.department,
    job: staff.job,
    createdAt: "2026-12-26T02:00:00Z",
  };
  const data = {
    linked: true,
    employee: {
      id: staff.id,
      revision: 7,
      name: staff.name,
      employeeNo: staff.employeeNo,
      status: staff.status,
      job: staff.job,
      department: staff.department,
      supervisor: staff.supervisor,
      actualDate: staff.actualDate,
      employment: staff.employment,
      workplace: "",
      employer: "",
      grade: "",
      category: "",
    },
    profile: { mobile: "10086", email: "", address: "", contacts: [] },
    history: [
      {
        id: "start",
        event: "arrival",
        effectiveDate: staff.actualDate,
        job: "原岗位",
        at: "2026-12-10T02:00:00Z",
      },
    ],
  };
  let submitted = false;
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name !== "hr.self.get") throw new Error(name);
    return { ...data, items: submitted ? [application] : [] };
  });
  api.execute.mockImplementation(async (name: string) => {
    if (name === "hr.agreement.mine")
      return { status: "succeeded", data: { items: [], today: staff.today } };
    if (name !== "hr.self.request") throw new Error(name);
    submitted = true;
    return { status: "succeeded", data: { id: application.id, revision: 1 } };
  });
  mount("/hr/self");
  expect(await screen.findByText(staff.name)).toBeVisible();
  expect(screen.getByText("原岗位")).toBeVisible();
  expect(await screen.findByText(i18n.t("hr:agreement.mine"))).toBeVisible();
  await waitFor(() =>
    expect(
      api.execute.mock.calls.find(
        ([name]) => name === "hr.agreement.mine",
      )?.[2],
    ).toEqual({}),
  );
  await user.click(await screen.findByRole("button", { name: "申请证明" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("证明用途"), "在职证明");
  await user.click(dialog.getByRole("button", { name: "提交自助申请" }));
  expect(await screen.findByText("待 HR 审核")).toBeVisible();
  const requests = api.execute.mock.calls.filter(
    ([action]) => action === "hr.self.request",
  );
  expect(requests).toHaveLength(1);
  const [, , input, requestId, , invocation] = requests[0];
  expect(input).toEqual({
    kind: "certificate",
    revision: 7,
    reason: "在职证明",
  });
  expect(requestId).toEqual(expect.any(String));
  expect(invocation).toMatchObject({ applicationId: "hr", pageId: "hr.self" });
  expect(new Set(api.read.mock.calls.map(([name]) => name))).toEqual(
    new Set(["hr.self.get", "application.runtime.tableColumns.read"]),
  );
});

it("forwards one employee departure from the generated HR queue without submitting WeCom approval", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.service.list",
    "hr.service.get",
    "hr.service.decide",
    "hr.lifecycle.request",
    "hr.employee.get",
  ];
  const request = {
    id: "departure-case",
    revision: 3,
    kind: "departure",
    status: "pending",
    employeeId: staff.id,
    name: staff.name,
    employeeNo: staff.employeeNo,
    department: staff.department,
    job: staff.job,
    createdAt: "2026-12-25T02:00:00Z",
  };
  const { id: requestId, ...summary } = request;
  let forwarded = false;
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name === "hr.service.list")
      return {
        items: [{ ...summary, requestId }],
        page: 1,
        pageSize: 20,
        total: 1,
        pending: 1,
      };
    if (name === "hr.service.get")
      return {
        items: [
          {
            ...request,
            effectiveDate: "2027-01-10",
            reason: "个人原因",
            ...(forwarded
              ? { status: "forwarded", changeStatus: "draft", revision: 4 }
              : {}),
          },
        ],
      };
    throw new Error(name);
  });
  api.execute.mockImplementation(async () => {
    forwarded = true;
    return { status: "succeeded", data: { id: request.id, revision: 4 } };
  });
  mount("/hr/services");
  await user.click(
    await screen.findByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", {
      name: i18n.t("hr:selfService.detail"),
    }),
  );
  expect(await screen.findByText("个人原因")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.service.get")?.[1],
  ).toEqual({ id: request.id });
  await user.click(screen.getByRole("button", { name: "转入离职办理" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "转入离职办理" }));
  expect(await screen.findByText(/已生成离职申请草稿/)).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
  const [name, , input, operationKey, , invocation] = api.execute.mock.calls[0];
  expect(name).toBe("hr.service.decide");
  expect(input).toEqual({ id: request.id, revision: 3, decision: "approve" });
  expect(operationKey).toEqual(expect.any(String));
  expect(operationKey).not.toBe(requestId);
  expect(invocation).toMatchObject({
    applicationId: "hr",
    pageId: "hr.serviceDetail",
  });
});

it("opens the employee from a filtered contract ledger and keeps original access separate", async () => {
  const user = userEvent.setup();
  api.permissions = [
    "hr.agreement.list",
    "hr.employee.get",
    "hr.agreement.get",
  ];
  const filters = [{ key: "status", condition: "eq", value: "active" }];
  const agreement = {
    id: "signed-version",
    kind: "sign",
    agreementNo: "CN-2026-71",
    employer: "工厂",
    category: "劳动合同",
    startDate: staff.actualDate,
    endDate: "2027-02-28",
    effectiveDate: staff.actualDate,
    signedDate: staff.actualDate,
    status: "active",
  };
  api.read.mockImplementation(async (name: string) => {
    if (name === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (name === "hr.employee.get") return staff;
    if (name !== "hr.agreement.list") throw new Error(name);
    return {
      items: [
        {
          ...agreement,
          employeeId: staff.id,
          employeeStatus: staff.status,
          name: staff.name,
        },
      ],
      page: 1,
      pageSize: 20,
      total: 1,
      active: 1,
      expiring: 1,
      expired: 0,
      pending: 0,
    };
  });
  api.execute.mockImplementation(async (name: string) => {
    if (name !== "hr.agreement.get") throw new Error(name);
    return {
      status: "succeeded",
      data: {
        today: staff.today,
        items: [
          {
            ...agreement,
            revision: 5,
            previousId: "",
            terminatedOn: "",
            note: "",
            stale: false,
            recoverable: false,
            approval: {},
            documents: [{ id: 91, name: "contract-71.pdf" }],
          },
        ],
      },
    };
  });
  mount(
    "/hr/contracts?" +
      new URLSearchParams({ "filters.agreements": JSON.stringify(filters) }),
  );
  expect(await screen.findByText("90 天内到期")).toBeVisible();
  expect(await screen.findByText(agreement.agreementNo)).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.agreement.list")?.[1],
  ).toMatchObject({ filters });
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(
    screen.getByRole("button", { name: i18n.t("admin:fields.actions") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: i18n.t("hr:roster.review") }),
  );
  expect(await screen.findByText("contract-71.pdf")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "hr.employee.get")?.[1],
  ).toEqual({ id: staff.id });
  expect(api.execute).toHaveBeenCalledTimes(1);
  const [action, , input] = api.execute.mock.calls[0];
  expect(action).toBe("hr.agreement.get");
  expect(input).toEqual({ id: staff.id });
  expect(
    screen.queryByRole("button", { name: "下载原件" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "新签合同" }),
  ).not.toBeInTheDocument();
});

it("does not request employee contracts with only a personnel detail grant", async () => {
  api.permissions = ["hr.employee.get"];
  api.read.mockResolvedValue(staff);
  mount("/hr/staff/" + staff.id);
  expect(await screen.findByText(staff.name)).toBeVisible();
  expect(screen.queryByText("合同台账")).not.toBeInTheDocument();
  expect(api.execute).not.toHaveBeenCalled();
});

function setViewportWidth(width: number) {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: width >= Number(query.match(/\d+/)?.[0]),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  onTestFinished(() => {
    vi.unstubAllGlobals();
  });
}

function expectMetricStrip(label: string, counts: number[], columns: number) {
  const heading = screen.getByRole("heading", { name: label });
  const card = heading.closest<HTMLElement>('[data-slot="card"]')!;
  expect(card).toHaveClass("metric-strip");
  const labels = within(card).getAllByRole("heading");
  expect(labels).toHaveLength(counts.length);
  const grid = card.firstElementChild!;
  expect(grid).toHaveStyle({
    gridTemplateColumns: "repeat(24, minmax(0, 1fr))",
  });
  expect(grid.children).toHaveLength(counts.length);
  for (const item of grid.children) {
    expect(item).toHaveStyle({
      gridColumn: `span ${24 / columns}`,
    });
  }
  expect(
    within(card)
      .getAllByText(/^\d+$/)
      .map((value) => value.textContent),
  ).toEqual(counts.map(String));
}

for (const { path, permission, group, data, views, counts } of [
  {
    path: "/hr",
    permission: "hr.onboarding.list",
    group: "views",
    data: list,
    views: ["today", "overdue", "draft", "approval", "ready", "exceptions"],
    counts: [0, 0, 0, 0, 0, 1],
  },
  {
    path: "/hr/dashboard",
    permission: "hr.employee.list",
    group: "roster",
    data: dashboard,
    views: ["current", "active", "probation", "due", "late", "pending"],
    counts: [1, 0, 1, 1, 0, 0],
  },
]) {
  it.each([
    ...views.map((view) => ({ view, width: 1440, columns: 6 })),
    { view: views[0], width: 1024, columns: 3 },
    { view: views[0], width: 390, columns: 2 },
  ])(
    `opens the $view list from the metrics on ${path} at $width px`,
    async ({ view, width, columns }) => {
      setViewportWidth(width);
      const user = userEvent.setup();
      api.permissions = [permission];
      api.read.mockImplementation(async (name: string) =>
        name === "application.runtime.tableColumns.read"
          ? selfServiceColumns
          : data,
      );
      mount(path);
      const name = i18n.t(`hr:${group}.${view}`);
      const heading = await screen.findByRole("heading", { name });
      expectMetricStrip(name, counts, columns);
      const tile = heading.closest<HTMLElement>('[data-layout-id^="tile-"]')!;
      expect(tile).toHaveStyle({ gridTemplateColumns: "minmax(0, 1fr) 32px" });
      const open = within(tile).getByRole("button", { name: "查看名单" });
      expect(open.querySelector("svg")).toBeVisible();
      expect(within(open).getByText("查看名单")).toHaveClass("sr-only");
      await user.click(open);
      await waitFor(() =>
        expect(
          api.read.mock.calls
            .filter(([action]) => action === permission)
            .at(-1)?.[1],
        ).toMatchObject({ view }),
      );
    },
  );
}

it.each([
  [390, 2],
  [1024, 4],
  [1440, 8],
])(
  "displays all eight zero reminder counts at %i px in %i columns",
  async (width, columns) => {
    setViewportWidth(width);
    api.permissions = ["hr.reminder.list"];
    api.read.mockImplementation(async (name: string) => {
      if (name === "application.runtime.tableColumns.read")
        return selfServiceColumns;
      if (name !== "hr.reminder.list") throw new Error(name);
      return {
        today: "2026-12-27",
        items: [],
        recipients: [],
        total: 0,
        arrival: 0,
        probation: 0,
        agreement: 0,
        birthday: 0,
        anniversary: 0,
        document: 0,
        departure: 0,
        transfer: 0,
      };
    });
    mount("/hr/reminders");
    expect(await screen.findByText("异动生效")).toBeVisible();
    expectMetricStrip("入职报到", [0, 0, 0, 0, 0, 0, 0, 0], columns);
  },
);

it("loads the monthly HR report by query month and refreshes all summary panels together", async () => {
  setViewportWidth(1440);
  api.permissions = ["hr.report.monthly"];
  api.read.mockImplementation(
    async (name: string, input: { month: string }) => {
      if (name === "application.runtime.tableColumns.read")
        return selfServiceColumns;
      if (name !== "hr.report.monthly") throw new Error(name);
      const february = input.month === "2024-02";
      const bucket = { id: 1, count: 1, share: 100, code: "" };
      return {
        month: input.month,
        latestMonth: "2024-02",
        start: input.month + "-01",
        cutoff: february ? "2024-02-29" : "2024-01-31",
        opening: 0,
        hires: february ? 1 : 0,
        regularizations: 0,
        transfers: 0,
        departures: 0,
        closing: february ? 1 : 0,
        average: february ? 0.5 : 0,
        ...(february ? { turnover: 0 } : {}),
        departments: february
          ? [{ ...bucket, label: "生产部", code: "PROD" }]
          : [],
        jobs: february ? [{ ...bucket, label: "操作员", code: "OP" }] : [],
        grades: february ? [{ ...bucket, label: "" }] : [],
        tenure: february ? [{ ...bucket, label: "0" }] : [],
      };
    },
  );
  mount("/hr/reports?month=2024-02");
  expect(await screen.findByText("生产部")).toBeVisible();
  expectMetricStrip("期初人数", [0, 1, 0, 0, 0, 1], 6);
  expect(screen.getByText("操作员")).toBeVisible();
  expect(screen.getByText("未匹配")).toBeVisible();
  expect(screen.getByText("期末司龄分布")).toBeVisible();
  expect(screen.getByText("离职率（%）")).toBeVisible();
  const month = screen.getByLabelText("统计月份");
  expect(month).toHaveValue("2024-02");
  expect(month).toHaveAttribute("max", "2024-02");
  fireEvent.change(month, { target: { value: "2024-03" } });
  expect(screen.getByText("请选择本月或以前的月份")).toBeVisible();
  fireEvent.blur(month);
  expect(month).toHaveValue("2024-02");
  fireEvent.change(month, { target: { value: "2024-01" } });
  expect(await screen.findByText("平均人数为零，无法计算")).toBeVisible();
  expectMetricStrip("期初人数", [0, 0, 0, 0, 0, 0], 6);
  expect(screen.queryByText("生产部")).not.toBeInTheDocument();
  expect(
    api.read.mock.calls
      .filter(([name]) => name.startsWith("hr."))
      .map(([name, input]) => [name, input]),
  ).toEqual([
    ["hr.report.monthly", { month: "2024-02" }],
    ["hr.report.monthly", { month: "2024-01" }],
  ]);
  expect(api.execute).not.toHaveBeenCalled();
});

const catalogCases = [
  { kind: "job", other: "grade", name: "质检员", code: "QA" },
  { kind: "grade", other: "job", name: "中级", code: "G2" },
];

function catalogFixture(
  { kind, name, code }: (typeof catalogCases)[number],
  exists = true,
) {
  const prefix = "hr." + kind + ".";
  let record = {
    id: "41",
    revision: exists ? 1 : 0,
    kind,
    name,
    code,
    active: true,
    status: "active",
    updatedAt: "2026-12-01T10:12:00Z",
  };
  api.read.mockImplementation(async (action: string) => {
    if (action === "application.runtime.tableColumns.read")
      return selfServiceColumns;
    if (action === prefix + "get") return record;
    if (action !== prefix + "list") throw new Error(action);
    const items = record.revision ? [record] : [];
    return {
      kind,
      items,
      active: items.length,
      disabled: 0,
      total: items.length,
      page: 1,
      pageSize: 20,
    };
  });
  api.execute.mockImplementation(
    async (action: string, _: string, input: Partial<typeof record>) => {
      if (!action.startsWith(prefix)) throw new Error(action);
      record = {
        ...record,
        ...input,
        revision: record.revision + 1,
        status: input.active === false ? "disabled" : "active",
      };
      return {
        status: "succeeded",
        data: { id: record.id, revision: record.revision },
      };
    },
  );
  return prefix;
}

it.each(catalogCases)(
  "keeps $kind filters in the table and the create action in the desktop header",
  async (item) => {
    setViewportWidth(1440);
    const prefix = catalogFixture(item);
    api.permissions = [
      prefix + "list",
      prefix + "create",
      "hr.employee.list",
      "hr." + item.other + ".list",
    ];
    mount("/hr/" + item.kind + "s");
    const create = await screen.findByRole("button", {
      name: i18n.t("hr:catalog.create." + item.kind),
    });
    const search = screen.getByRole("textbox", { name: "编码或名称" });
    expect(search.closest(".table-toolbar")).toBeInTheDocument();
    expect(create.closest('[data-layout-id="actions"]')).toBeInTheDocument();
    expectMetricStrip("总数", [1, 1, 0], 3);
  },
);

it.each(catalogCases)(
  "creates a $kind, opens its scoped detail and uses fresh revisions for edits and activation",
  async (item) => {
    const user = userEvent.setup();
    const prefix = catalogFixture(item, false);
    const { kind, name, code } = item;
    api.permissions = ["list", "get", "create", "update", "setActive"].map(
      (action) => prefix + action,
    );
    const filters = [{ key: "status", condition: "eq", value: "active" }];
    mount(
      "/hr/" +
        kind +
        "s?" +
        new URLSearchParams({
          page: "1",
          pageSize: "20",
          "filters.catalog": JSON.stringify(filters),
        }),
    );
    const openDialog = async (label: string) => {
      await user.click(await screen.findByRole("button", { name: label }));
      return within(await screen.findByRole("dialog", { name: label }));
    };
    const create = await openDialog(i18n.t("hr:catalog.create." + kind));
    await user.type(create.getByLabelText("编码"), code);
    await user.type(create.getByLabelText("名称"), name);
    await user.click(create.getByRole("button", { name: "保存" }));
    expect(await screen.findByText(name)).toBeVisible();
    expect(
      api.read.mock.calls.find(([action]) => action === prefix + "list")?.[1],
    ).toEqual({ page: 1, pageSize: 20, filters });
    await user.click(
      screen.getByRole("button", { name: i18n.t("admin:fields.actions") }),
    );
    await user.click(
      await screen.findByRole("menuitem", {
        name: i18n.t("hr:catalog.detail"),
      }),
    );
    const edit = await openDialog(i18n.t("hr:catalog.update." + kind));
    expect(
      api.read.mock.calls.find(([action]) => action === prefix + "get")?.[1],
    ).toEqual({ id: "41" });
    expect(edit.getByLabelText("编码")).toHaveValue(code);
    expect(edit.getByLabelText("名称")).toHaveValue(name);
    await user.type(edit.getByLabelText("名称"), "甲");
    await user.click(edit.getByRole("button", { name: "保存" }));
    expect(
      await screen.findByRole("heading", { name: name + "甲" }),
    ).toBeVisible();
    for (const label of ["停用", "启用"]) {
      const confirm = await openDialog(label);
      await user.click(confirm.getByRole("button", { name: label }));
    }
    expect(await screen.findByRole("button", { name: "停用" })).toBeVisible();
    expect(
      api.execute.mock.calls.map(([action, , input]) => [action, input]),
    ).toEqual([
      [prefix + "create", { code, name }],
      [prefix + "update", { id: "41", revision: 1, code, name: name + "甲" }],
      [prefix + "setActive", { id: "41", revision: 2, active: false }],
      [prefix + "setActive", { id: "41", revision: 3, active: true }],
    ]);
    const operations = api.execute.mock.calls.map((call) => call[3]);
    for (const key of operations) expect(key).toEqual(expect.any(String));
    expect(new Set(operations).size).toBe(4);
  },
);

it.each(catalogCases)(
  "does not let $other grants open or create a $kind from a list-only session",
  async (item) => {
    const prefix = catalogFixture(item);
    api.permissions = [
      prefix + "list",
      "hr." + item.other + ".get",
      "hr." + item.other + ".create",
    ];
    mount("/hr/" + item.kind + "s");
    expect(await screen.findByText(item.name)).toBeVisible();
    expect(
      screen.queryByRole("button", { name: /新增岗位|新增职级/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: i18n.t("admin:fields.actions") }),
    ).not.toBeInTheDocument();
    expect(api.execute).not.toHaveBeenCalled();
  },
);

it.each(catalogCases)(
  "keeps the $kind detail read-only when only $other writes are granted",
  async (item) => {
    const prefix = catalogFixture(item);
    api.permissions = [
      prefix + "get",
      "hr." + item.other + ".update",
      "hr." + item.other + ".setActive",
    ];
    mount("/hr/" + item.kind + "s/41");
    expect(
      await screen.findByRole("heading", { name: item.name }),
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: /编辑岗位|编辑职级|启用|停用/ }),
    ).not.toBeInTheDocument();
    expect(api.execute).not.toHaveBeenCalled();
  },
);
