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
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import { changeLanguage, i18n } from "@/i18n";
import { SelfService, ServiceDesk } from "./self-service";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({
  account: { id: 7 },
  tenantId: "tenant",
  permissions: [] as string[],
  authorizationVersion: 1,
  download: vi.fn(),
}));
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/features/governance/shared", async (original) => ({
  ...(await original<typeof import("@/features/governance/shared")>()),
  downloadContent: session.download,
}));

const profile = {
  mobile: "10086",
  email: "person@example.com",
  address: "西湖区",
  contacts: [
    { name: "周文", phone: "10010", relation: "朋友", priority: "第二" },
  ],
};
const current = {
  linked: true,
  employee: { id: "13", revision: 4, name: "周怡", status: "regular" },
  profile,
  items: [],
};
const ticket = {
  id: "ticket-3",
  revision: 2,
  employeeId: "13",
  employeeNo: "HR-2",
  name: "周怡",
  job: "翻译",
  department: "编辑部",
  createdAt: "2026-12-24T09:00:00Z",
  kind: "certificate",
  status: "pending",
  reason: "在职证明",
};
const emit = vi.fn<RuntimeProps["emit"]>();
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.download.mockReset();
  session.permissions = [];
  session.authorizationVersion = 1;
  emit.mockReset().mockImplementation((event, _, options) => {
    if (event !== "reload") options?.onResult?.({ id: ticket.id, revision: 3 });
  });
});

function show(
  data: unknown,
  desk = false,
  overrides: Partial<RuntimeProps> = {},
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const Area = desk ? ServiceDesk : SelfService;
  const tree = (value: unknown) => (
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <Area
            props={{}}
            data={value}
            emit={emit}
            events={
              desk ? ["decide", "staff", "reload"] : ["request", "reload"]
            }
            readOnly={false}
            {...overrides}
          />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>
  );
  const view = render(tree(data));
  return {
    user: userEvent.setup(),
    update: (next: unknown) => view.rerender(tree(next)),
  };
}
const button = (name: string) => screen.getByRole("button", { name });
const form = async () => within(await screen.findByRole("dialog"));

it("submits only the approved profile fields for the signed-in employee, preserving the other contact fields", async () => {
  const { user } = show({
    ...current,
    profile: { ...profile, document: "not-for-self-service" },
  });
  await user.click(button("变更联系资料"));
  const dialog = await form();
  await user.clear(dialog.getByLabelText("通讯地址"));
  await user.type(dialog.getByLabelText("通讯地址"), "新地址");
  await user.click(dialog.getByRole("button", { name: "添加紧急联系人" }));
  const contact = within(dialog.getByRole("group", { name: "紧急联系人 2" }));
  await user.type(contact.getByLabelText("姓名"), "金先生");
  await user.type(contact.getByLabelText("联系电话"), "114");
  await user.click(dialog.getByRole("button", { name: "提交自助申请" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][0]).toBe("request");
  expect(emit.mock.calls[0][1]).toEqual({
    revision: 4,
    kind: "profile",
    requestId: expect.any(String),
    profile: {
      ...profile,
      address: "新地址",
      contacts: [
        ...profile.contacts,
        { name: "金先生", relation: "", phone: "114", priority: "" },
      ],
    },
  });
  expect(emit.mock.calls[0][2]).toMatchObject({ ephemeral: true });
  expect(emit.mock.calls[1][0]).toBe("reload");
  await waitFor(() =>
    expect(screen.getByRole("tab", { name: "我的申请" })).toHaveAttribute(
      "aria-selected",
      "true",
    ),
  );
});

it("makes departures a request for HR and keeps the request key across uncertain responses", async () => {
  emit.mockImplementationOnce((_, __, cb) =>
    cb?.onError?.("unavailable", new ApiError("unavailable", 503)),
  );
  const { user } = show(current);
  await user.click(button("申请离职"));
  const dialog = await form();
  const submit = dialog.getByRole("button", { name: "提交自助申请" });
  await user.click(submit);
  expect(emit).not.toHaveBeenCalled();
  fireEvent.change(dialog.getByLabelText("拟离职日期"), {
    target: { value: "2027-02-01" },
  });
  fireEvent.change(dialog.getByLabelText("最后工作日"), {
    target: { value: "2027-01-29" },
  });
  await user.type(dialog.getByLabelText("离职原因"), "个人原因");
  await user.click(submit);
  expect(await dialog.findByRole("alert")).toBeVisible();
  await user.click(submit);
  await waitFor(() =>
    expect(emit.mock.calls.map(([event]) => event)).toEqual([
      "request",
      "request",
      "reload",
    ]),
  );
  expect(emit.mock.calls[0][1]).toEqual({
    kind: "departure",
    reason: "个人原因",
    effectiveDate: "2027-02-01",
    lastWorkingDay: "2027-01-29",
    revision: 4,
    requestId: expect.any(String),
  });
  expect(emit.mock.calls[1][1]).toEqual(emit.mock.calls[0][1]);
});

it("blocks a stale certificate request, discards the draft on identity change, and hides requests after departure", async () => {
  const { user, update } = show(current);
  await user.click(button("申请证明"));
  const dialog = await form();
  await user.type(dialog.getByLabelText("证明用途"), "公积金");
  update({ ...current, employee: { ...current.employee, revision: 8 } });
  expect(dialog.getByRole("button", { name: "提交自助申请" })).toBeDisabled();
  session.authorizationVersion++;
  update(current);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  update({ ...current, employee: { ...current.employee, status: "departed" } });
  expect(
    screen.queryByRole("button", { name: "申请证明" }),
  ).not.toBeInTheDocument();
  update({ linked: false });
  expect(screen.getByText(/当前账号尚未关联/)).toBeVisible();
  expect(screen.queryByText("周文")).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});

it("downloads only the issued text from an approved certificate request", async () => {
  const { user } = show({
    ...current,
    items: [
      {
        ...ticket,
        status: "approved",
        certificate: "在职证明\n员工 周怡",
        note: "核对日期",
      },
    ],
  });
  await user.click(screen.getByRole("tab", { name: "我的申请" }));
  await user.click(button(i18n.t("admin:fields.actions")));
  await user.click(
    await screen.findByRole("menuitem", { name: "自助申请详情" }),
  );
  const dialog = await form();
  expect(dialog.getByText("核对日期")).toBeVisible();
  await user.click(dialog.getByRole("button", { name: "下载证明文本" }));
  expect(session.download).toHaveBeenCalledWith(
    "人事证明.txt",
    "\ufeff在职证明\n员工 周怡",
    "text/plain;charset=utf-8",
  );
  expect(emit).not.toHaveBeenCalled();
});

it("keeps certificate text and employee context out of the decision until HR explicitly issues it", async () => {
  session.permissions = ["hr.service.get", "hr.service.decide"];
  const { user } = show({ items: [ticket] }, true);
  await user.click(button("核发证明"));
  const dialog = await form();
  const submit = dialog.getByRole("button", { name: "核发证明" });
  await user.type(dialog.getByLabelText("证明正文"), "  ");
  await user.click(submit);
  expect(emit).not.toHaveBeenCalled();
  await user.type(dialog.getByLabelText("证明正文"), "在职证明全文");
  await user.type(dialog.getByLabelText("审核意见（员工可见）"), "核对日期");
  await user.click(submit);
  await waitFor(() =>
    expect(emit.mock.calls.map(([event]) => event)).toEqual([
      "decide",
      "reload",
    ]),
  );
  expect(emit.mock.calls[0][1]).toEqual({
    id: ticket.id,
    revision: 2,
    decision: "approve",
    certificate: "在职证明全文",
    note: "核对日期",
    requestId: expect.any(String),
  });
});

it("lets HR compare submitted contact snapshots and reject a stale application", async () => {
  session.permissions = ["hr.service.get", "hr.service.decide"];
  const { user } = show(
    {
      items: [
        {
          ...ticket,
          kind: "profile",
          stale: true,
          before: profile,
          profile: { ...profile, mobile: "10000" },
        },
      ],
    },
    true,
  );
  expect(screen.getByText("10086")).toBeVisible();
  expect(screen.getByText("10000")).toBeVisible();
  expect(button("通过资料变更")).toBeDisabled();
  await user.click(button("驳回申请"));
  const dialog = await form();
  await user.click(dialog.getByRole("button", { name: "驳回申请" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][1]).toEqual({
    id: ticket.id,
    revision: 2,
    decision: "reject",
    requestId: expect.any(String),
  });
});

it("requires a separate lifecycle permission for forwarding departures, then links to the employee", async () => {
  session.permissions = ["hr.service.get", "hr.service.decide"];
  const departure = {
    ...ticket,
    kind: "departure",
    effectiveDate: "2027-01-10",
  };
  const { user, update } = show({ items: [departure] }, true);
  expect(
    screen.queryByRole("button", { name: "转入离职办理" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "员工详情" }),
  ).not.toBeInTheDocument();
  session.permissions.push("hr.lifecycle.request", "hr.employee.get");
  update({ items: [departure] });
  await user.click(button("转入离职办理"));
  const dialog = await form();
  await user.click(dialog.getByRole("button", { name: "转入离职办理" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][1]).toEqual({
    id: ticket.id,
    revision: 2,
    decision: "approve",
    requestId: expect.any(String),
  });
  update({
    items: [
      { ...departure, status: "forwarded", changeStatus: "draft", revision: 3 },
    ],
  });
  expect(screen.getByText(/已生成离职申请草稿/)).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "驳回申请" }),
  ).not.toBeInTheDocument();
  await user.click(button("员工详情"));
  expect(emit).toHaveBeenCalledWith("staff", { id: "13" });
});

it("does not enable employee actions on read-only previews or when no events are projected", async () => {
  await changeLanguage("en", false);
  const first = show(current, false, { readOnly: true });
  expect(
    screen.queryByRole("button", { name: "Request departure" }),
  ).not.toBeInTheDocument();
  first.update({ linked: false });
  show(current, false, { events: [] });
  expect(
    screen.queryByRole("button", { name: "Update contact details" }),
  ).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});

it("keeps the certificate request separate from employee contact details", async () => {
  const { user } = show(current);
  await user.click(button("申请证明"));
  const dialog = await form();
  await user.type(dialog.getByLabelText("证明用途"), "办理居住证");
  await user.click(dialog.getByRole("button", { name: "提交自助申请" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(2));
  expect(emit.mock.calls[0][1]).toEqual({
    kind: "certificate",
    reason: "办理居住证",
    revision: 4,
    requestId: expect.any(String),
  });
});

it("keeps a reviewed request read-only and does not expose an unissued certificate", async () => {
  session.permissions = ["hr.service.get"];
  const { update } = show({ items: [ticket] }, true);
  expect(
    screen.queryByRole("button", { name: "核发证明" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "驳回申请" }),
  ).not.toBeInTheDocument();
  session.permissions.push("hr.service.decide");
  update({
    items: [{ ...ticket, status: "rejected", certificate: "尚未签发" }],
  });
  expect(screen.queryByText("尚未签发")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "核发证明" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "驳回申请" }),
  ).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});

it("replaces the submit guidance when a forwarded departure draft becomes invalid", () => {
  session.permissions = [
    "hr.service.get",
    "hr.service.decide",
    "hr.lifecycle.request",
    "hr.employee.get",
  ];
  const draft = {
    ...ticket,
    kind: "departure",
    status: "forwarded",
    changeStatus: "draft",
    changeStale: false,
    effectiveDate: "2027-01-12",
  };
  const { update } = show({ items: [draft] }, true);
  expect(screen.getByText(/已生成离职申请草稿/)).toBeVisible();
  update({ items: [{ ...draft, changeStale: true }] });
  expect(screen.getByText("离职单已失效")).toBeVisible();
  expect(screen.getByRole("alert")).toHaveTextContent("原离职单无法继续办理");
  expect(screen.queryByText(/已生成离职申请草稿/)).not.toBeInTheDocument();
  expect(screen.queryByText("草稿")).not.toBeInTheDocument();
  expect(button("员工详情")).toBeEnabled();
  expect(emit).not.toHaveBeenCalled();
});

it("warns the employee in progress and detail instead of suggesting a stale departure is ready to apply", async () => {
  const { user } = show({
    ...current,
    items: [
      {
        ...ticket,
        kind: "departure",
        status: "forwarded",
        changeStatus: "ready",
        changeStale: true,
        effectiveDate: "2027-01-12",
      },
    ],
  });
  await user.click(screen.getByRole("tab", { name: "我的申请" }));
  expect(await screen.findByText("离职单已失效")).toBeVisible();
  expect(
    screen.queryByText(i18n.t("hr:roster.steps.ready")),
  ).not.toBeInTheDocument();
  await user.click(button(i18n.t("admin:fields.actions")));
  await user.click(
    await screen.findByRole("menuitem", { name: "自助申请详情" }),
  );
  const dialog = await form();
  expect(dialog.getByRole("alert")).toHaveTextContent("原离职单无法继续办理");
  expect(dialog.getByText("2027-01-12")).toBeVisible();
  expect(
    dialog.queryByText(i18n.t("hr:roster.steps.ready")),
  ).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});
