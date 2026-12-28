import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { getNearestEditorFromDOMNode, $getRoot } from "lexical";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import { NotificationsPage } from "./notifications";

const api = vi.hoisted(() => ({
  permissions: [] as string[],
  list: vi.fn(),
  options: vi.fn(),
  deliveries: vi.fn(),
  onboard: vi.fn(),
  update: vi.fn(),
  bind: vi.fn(),
  test: vi.fn(),
  disable: vi.fn(),
  credential: vi.fn(),
  enable: vi.fn(),
  send: vi.fn(),
  upload: vi.fn(),
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "a",
    account: { id: 81 },
    authorizationVersion: "v2",
    permissions: api.permissions,
  }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  notificationsInbox: vi.fn(async () => ({ status: 200, data: [] })),
  notificationMailboxList: api.list,
  notificationMailboxOnboard: api.onboard,
  notificationMailboxUpdate: api.update,
  notificationMailboxOptions: api.options,
  notificationMailboxDeliveries: api.deliveries,
  notificationMailboxBind: api.bind,
  notificationMailboxTest: api.test,
  notificationMailboxDisable: api.disable,
  notificationMailboxEnable: api.enable,
  notificationMailboxCredential: api.credential,
  notificationMailboxSend: api.send,
  notificationMailboxUpload: api.upload,
}));
const box = {
  id: 9,
  name: "Company",
  emailAddress: "news@example.test",
  mode: "send",
  bound: false,
  status: "active",
  revision: 4,
  channels: [
    {
      direction: "send",
      protocol: "smtp",
      host: "smtp.example.test",
      port: 465,
      tlsMode: "tls",
      username: "news@example.test",
      verificationStatus: "ok",
    },
  ],
};
beforeEach(async () => {
  await changeLanguage("en");
  vi.clearAllMocks();
  api.permissions = ["notification.mailbox.list"];
  api.list.mockResolvedValue({ data: { items: [box] } });
  api.options.mockResolvedValue({
    data: { items: [{ ...box, shared: true, canSend: true }] },
  });
  api.deliveries.mockResolvedValue({
    data: {
      items: [
        {
          id: 51,
          subject: "Board meeting",
          from: box.emailAddress,
          status: "sent",
          attempts: 1,
          createdAt: "2026-11-22T07:00:00Z",
        },
      ],
    },
  });
  api.onboard.mockResolvedValue({ data: { id: 9, status: "active" } });
  api.update.mockResolvedValue({ data: { id: 9 } });
  api.test.mockResolvedValue({ data: { status: "ok" } });
  api.upload.mockResolvedValue({ data: { id: 40, name: "agenda.txt" } });
});

function open(tab = "settings") {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={["/notifications?tab=" + tab]}>
          <NotificationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}
async function choose(
  user: ReturnType<typeof userEvent.setup>,
  action: string,
) {
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  await user.click(await screen.findByRole("menuitem", { name: action }));
}

it("keeps business mail controls independent from announcement and personal mail grants", async () => {
  api.permissions = [
    "notification.send",
    "mail.message.send",
    "mail.mailbox.list",
    "mail.shared.list",
  ];
  const { unmount } = open("settings");
  expect(
    screen.queryByRole("tab", { name: "Notification settings" }),
  ).toBeNull();
  expect(screen.queryByRole("tab", { name: "Email outbox" })).toBeNull();
  expect(
    screen.queryByRole("link", { name: "Write business email" }),
  ).toBeNull();
  unmount();
  open("write");
  expect(
    screen.getByText("You do not have access to this page."),
  ).toBeVisible();
  expect(api.list).not.toHaveBeenCalled();
  expect(api.options).not.toHaveBeenCalled();
  expect(api.deliveries).not.toHaveBeenCalled();
});

it("connects SMTP alone and keeps credentials out of delivery settings", async () => {
  const user = userEvent.setup();
  api.permissions.push("notification.mailbox.onboard");
  open();
  await user.click(
    await screen.findByRole("button", { name: "Connect mailbox" }),
  );
  const form = within(await screen.findByRole("dialog"));
  expect(form.queryByLabelText("POP3S host")).toBeNull();
  await user.type(form.getByLabelText("Display name"), box.name);
  await user.type(form.getByLabelText("Email address"), box.emailAddress);
  await user.type(form.getByLabelText("Password or app password"), "test-only");
  expect(form.getByLabelText("SMTP host")).toHaveValue("smtp.example.test");
  await user.click(form.getByRole("button", { name: "Connect mailbox" }));
  await waitFor(() =>
    expect(api.onboard).toHaveBeenCalledWith({
      mode: "send",
      name: box.name,
      emailAddress: box.emailAddress,
      password: "test-only",
      smtpHost: "smtp.example.test",
      smtpPort: 587,
      smtpTls: "starttls",
      smtpUsername: box.emailAddress,
    }),
  );
  expect(await screen.findByText("Mailbox changes saved.")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("updates only outgoing settings with the original address and revision", async () => {
  api.permissions.push("notification.mailbox.update");
  const user = userEvent.setup();
  open();
  await choose(user, "Edit");
  const form = within(await screen.findByRole("dialog"));
  expect(form.getByLabelText("Email address")).toHaveAttribute("readonly");
  await user.type(form.getByLabelText("Display name"), " News");
  await user.click(form.getByRole("button", { name: "Save mailbox" }));
  await waitFor(() =>
    expect(api.update).toHaveBeenCalledWith({
      id: 9,
      revision: 4,
      name: "Company News",
      emailAddress: box.emailAddress,
      smtpHost: "smtp.example.test",
      smtpPort: 465,
      smtpTls: "tls",
      smtpUsername: box.emailAddress,
    }),
  );
});

it.each([
  ["Use for announcements", false],
  ["Remove binding", true],
])("confirms %s for the notification mailbox", async (label, bound) => {
  api.permissions.push("notification.mailbox.bind");
  api.list.mockResolvedValue({ data: { items: [{ ...box, bound }] } });
  const user = userEvent.setup();
  open();
  await choose(user, label);
  const form = within(await screen.findByRole("dialog"));
  expect(form.getByText(/news@example.test/)).toBeVisible();
  expect(api.bind).not.toHaveBeenCalled();
  await user.click(form.getByRole("button", { name: label }));
  await waitFor(() => expect(api.bind).toHaveBeenCalledWith(9, !bound));
});

it("requires a successful connection test for unverified mailboxes", async () => {
  api.permissions.push(
    "notification.mailbox.connection.test",
    "notification.mailbox.enable",
    "notification.mailbox.bind",
  );
  api.list.mockResolvedValue({
    data: { items: [{ ...box, status: "unverified" }] },
  });
  const user = userEvent.setup();
  open();
  expect(await screen.findByText("Test connections to activate")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Actions" }));
  const test = await screen.findByRole("menuitem", {
    name: "Test connections",
  });
  expect(screen.queryByRole("menuitem", { name: "Enable" })).toBeNull();
  expect(
    screen.queryByRole("menuitem", { name: "Use for announcements" }),
  ).toBeNull();
  await user.click(test);
  expect(
    await screen.findByText("All configured connections passed."),
  ).toBeVisible();
  expect(api.test).toHaveBeenCalledWith(9);
});

it("never uses a personal sender if no announcement mailbox is available", async () => {
  api.permissions = ["notification.mailbox.send", "mail.message.send"];
  api.options.mockResolvedValue({ data: { items: [] } });
  open("write");
  expect(
    await screen.findByText(/No active announcement mailbox/),
  ).toBeVisible();
  expect(screen.queryByRole("button", { name: "Send email" })).toBeNull();
  expect(api.list).not.toHaveBeenCalled();
});

it("sends a business email through the bound sender and opens the author's outbox", async () => {
  api.permissions = [
    "notification.mailbox.send",
    "notification.mailbox.delivery.list",
    "notification.mailbox.attachment.upload",
    "file.upload",
  ];
  const user = userEvent.setup();
  open("inbox");
  await user.click(screen.getByRole("link", { name: "Write business email" }));
  const from = await screen.findByLabelText("From");
  expect(from).toHaveValue(box.emailAddress);
  expect(from).toHaveAttribute("readonly");
  expect(screen.queryByRole("button", { name: "Draft with AI" })).toBeNull();
  await user.type(screen.getByLabelText("To"), "alex@example.test");
  await user.type(screen.getByLabelText("Subject"), "Board meeting");
  const lexical = getNearestEditorFromDOMNode(
    screen.getByRole("textbox", { name: "Message body" }),
  );
  if (!lexical) throw new Error("Missing mounted HTML editor");
  act(() =>
    lexical.update(() => $getRoot().selectEnd().insertText("Tomorrow"), {
      discrete: true,
    }),
  );
  await user.upload(
    screen.getByLabelText("Attachments"),
    new File(["test"], "agenda.txt", { type: "text/plain" }),
  );
  expect(await screen.findByText("agenda.txt")).toBeVisible();
  expect(api.upload).toHaveBeenCalledWith({
    name: "agenda.txt",
    mailboxId: 9,
    content: "dGVzdA==",
  });
  await user.click(screen.getByRole("button", { name: "Send email" }));
  expect(
    await screen.findByText("Your email is queued for delivery."),
  ).toBeVisible();
  expect(api.send).toHaveBeenCalledWith(
    expect.objectContaining({
      mailboxId: 9,
      subject: "Board meeting",
      html: expect.stringContaining("Tomorrow"),
      fileIds: [40],
      clientKey: expect.any(String),
    }),
  );
  await user.click(screen.getByRole("link", { name: "Email outbox" }));
  expect(await screen.findByText("Board meeting")).toBeVisible();
  expect(api.list).not.toHaveBeenCalled();
  expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
});

it("confirms disabling a linked sender without removing the binding", async () => {
  api.permissions.push("notification.mailbox.disable");
  api.list.mockResolvedValue({ data: { items: [{ ...box, bound: true }] } });
  const user = userEvent.setup();
  open();
  await choose(user, "Disable");
  const form = within(await screen.findByRole("dialog"));
  expect(form.getByText(/news@example.test/)).toBeVisible();
  expect(api.disable).not.toHaveBeenCalled();
  await user.click(form.getByRole("button", { name: "Disable" }));
  await waitFor(() => expect(api.disable).toHaveBeenCalledWith(9));
  expect(api.bind).not.toHaveBeenCalled();
});

it("allows enabling an already verified, disabled sender", async () => {
  api.permissions.push("notification.mailbox.enable");
  api.list.mockResolvedValue({
    data: { items: [{ ...box, status: "disabled" }] },
  });
  const user = userEvent.setup();
  open();
  await choose(user, "Enable");
  await waitFor(() => expect(api.enable).toHaveBeenCalledWith(9));
});

it("rotates just the selected outgoing credential", async () => {
  api.permissions.push("notification.mailbox.credential.replace");
  const user = userEvent.setup();
  open();
  await choose(user, "New SMTP password");
  const form = within(await screen.findByRole("dialog"));
  await user.type(form.getByLabelText("New SMTP password"), "new-test-only");
  await user.click(form.getByRole("button", { name: "Save password" }));
  await waitFor(() =>
    expect(api.credential).toHaveBeenCalledWith({
      mailboxId: 9,
      purpose: "smtp",
      password: "new-test-only",
    }),
  );
  expect(screen.queryByRole("dialog")).toBeNull();
});

it.each(["file.upload", "notification.mailbox.attachment.upload"])(
  "withholds the file control when %s is the only upload grant",
  async (grant) => {
    api.permissions = ["notification.mailbox.send", grant];
    open("write");
    expect(await screen.findByLabelText("From")).toHaveValue(box.emailAddress);
    expect(screen.queryByLabelText("Attachments")).toBeNull();
  },
);
