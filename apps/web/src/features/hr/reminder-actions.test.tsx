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
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { ExpiryEditor, ReminderActions } from "./reminder-actions";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({ permissions: [] as string[] }));
const gateway = vi.hoisted(() => ({ read: vi.fn(), decide: vi.fn() }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: gateway.read,
}));
vi.mock("@/api/generated/baseline", async (original) => ({
  ...(await original<typeof import("@/api/generated/baseline")>()),
  capabilityDecide: gateway.decide,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 12 },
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
const owner = {
  recipient: 54,
  owner: "顾涛",
  count: 4,
  inbox: "submitted",
  wecom: "available",
};
const list = { today: "2026-12-24", total: 4, recipients: [owner] };
const staff = { id: "501", revision: 7 };
function mount(data: unknown, editor = false, summary = false) {
  const Component = editor ? ExpiryEditor : ReminderActions;
  render(
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <Component
            data={data}
            props={{ summary }}
            readOnly={false}
            events={[
              "open",
              "summary",
              "send",
              "inspect",
              "save",
              "reload",
              "decide",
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
    "hr.reminder.list",
    "hr.reminder.send",
    "notification.send",
    "hr.reminder.getExpiry",
    "hr.reminder.setExpiry",
  ];
  emit.mockReset().mockImplementation(async (event, _, callbacks) => {
    if (event === "summary")
      callbacks?.onResult?.({ total: list.total, today: list.today });
    if (event === "send")
      callbacks?.onResult?.({ id: "receipt", state: "submitted" });
    if (event === "inspect") callbacks?.onResult?.({ ...staff, idExpiry: "" });
    if (event === "save") callbacks?.onResult?.({ ...staff, revision: 8 });
    return true;
  });
});

it("loads a count on the dashboard and navigates without sending a reminder", async () => {
  const user = mount(undefined, false, true);
  await user.click(
    await screen.findByRole("button", { name: "人事提醒（4）" }),
  );
  expect(emit.mock.calls.map(([name]) => name)).toEqual(["summary", "open"]);
});

it("requires a separate confirmation and submits just the case owner, channel and day", async () => {
  const user = mount(list);
  expect(screen.getByRole("button", { name: "发送站内消息" })).toBeDisabled();
  await user.click(screen.getByRole("button", { name: "发送企微消息" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/顾涛/)).toBeVisible();
  expect(emit).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "发送企微消息" }));
  await waitFor(() => expect(emit).toHaveBeenCalledWith("reload"));
  expect(emit.mock.calls[0][1]).toEqual({
    day: list.today,
    channel: "wecom",
    recipient: 54,
    requestId: expect.any(String),
  });
  expect(screen.getByRole("button", { name: "发送企微消息" })).toBeDisabled();
});

it("blocks uncertain outcomes and hides access to the ungranted inbox channel", () => {
  session.permissions = ["hr.reminder.list", "hr.reminder.send"];
  mount({ ...list, recipients: [{ ...owner, wecom: "unknown" }] });
  expect(screen.getByRole("button", { name: "发送企微消息" })).toBeDisabled();
  expect(screen.queryByText("发送站内消息")).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});

it("reads an expiry only on demand and submits a missing date with the employee revision", async () => {
  const user = mount(staff, true);
  expect(emit).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "查看身份证到期日" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText(i18n.t("hr:fields.idExpiry")), {
    target: { value: "2030-08-09" },
  });
  await user.click(dialog.getByRole("button", { name: "补录身份证到期日" }));
  await screen.findByText("身份证到期日已补录");
  expect(emit.mock.calls[1][1]).toEqual({
    ...staff,
    idExpiry: "2030-08-09",
    requestId: expect.any(String),
  });
});

it("does not read expiry data without a dedicated grant", () => {
  session.permissions = ["hr.employee.get"];
  mount(staff, true);
  expect(screen.queryByText("查看身份证到期日")).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
});

it("decides only the server-issued inbox confirmation after the sender reviews it", async () => {
  const user = mount({
    ...list,
    recipients: [{ ...owner, inbox: "awaiting", approvalId: 71 }],
  });
  expect(emit).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "确认发送站内消息" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(1));
  expect(emit.mock.calls[0].slice(0, 2)).toEqual([
    "decide",
    { id: 71, approve: true },
  ]);
});

it("uses the generated Runtime system action to confirm a pending in-app announcement", async () => {
  const apps = JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[];
  const app = apps.find((a) => a.id === "hr")!.protocol!;
  const page = app.pages.find((p) => p.id === "hr.reminders")!;
  const user = userEvent.setup();
  gateway.read.mockResolvedValue({
    ...list,
    recipients: [{ ...owner, inbox: "awaiting", approvalId: 71 }],
    items: [
      {
        id: "1",
        target: "501",
        kind: "document",
        name: "陈琳",
        due: "2027-01-23",
        days: 30,
        document: "id",
        owner: "顾涛",
        employee: true,
        arrival: false,
      },
    ],
  });
  gateway.decide.mockResolvedValue({
    status: 200,
    data: { status: "succeeded", data: { recipientCount: 1 } },
  });
  render(
    <MemoryRouter initialEntries={[page.route]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider
          client={
            new QueryClient({ defaultOptions: { queries: { retry: false } } })
          }
        >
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
  expect(await screen.findByText("陈琳")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "确认发送站内消息" }));
  await waitFor(() =>
    expect(gateway.decide).toHaveBeenCalledWith(71, { approve: true }),
  );
});
