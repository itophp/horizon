import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { chooseOption } from "@/test/choose-option";
import { readFileSync } from "node:fs";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import {
  $getRoot,
  $getSelection,
  $isRangeSelection,
  getNearestEditorFromDOMNode,
} from "lexical";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { Mail } from "lucide-react";
import {
  createMemoryRouter,
  MemoryRouter,
  Route,
  RouterProvider,
  Routes,
} from "react-router";
import { useState, type ReactElement } from "react";
import { beforeEach, expect, it, onTestFinished, vi } from "vitest";
import { i18n } from "@/i18n";
import { ApiError } from "@/api/client/request";
import { ConsoleMenuLink } from "@/features/identity/console-menu-link";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { DynamicApplicationRoute } from "../route";
import { WorkspaceHost } from "../workspace";
import { EmailHtml } from "@/components/shared/mail/email-html";
import { ProtocolPage } from "./protocol-page";

const api = vi.hoisted(() => {
  // Permission points are capabilities: reading, sending and configuring
  // mail are separate grants of the mail pages.
  const mailRead = [
    "mail.message.list",
    "mail.message.get",
    "mail.delivery.list",
  ];
  const mailSend = [
    "mail.message.send",
    "mail.attachment.upload",
    "file.upload",
    "mail.delivery.retry",
    "mail.delivery.cancel",
  ];
  const mailConfigure = [
    "mail.mailbox.list",
    "mail.mailbox.onboard",
    "mail.mailbox.update",
    "mail.mailbox.credential.replace",
    "mail.mailbox.connection.test",
    "mail.mailbox.enable",
    "mail.mailbox.disable",
  ];
  const mailManager = [...mailRead, ...mailSend, ...mailConfigure];
  return {
    permissions: [...mailManager] as string[],
    accountId: 7,
    unreadCount: 0,
    unreadError: false,
    mailRead,
    mailManager,
    read: vi.fn(),
    execute: vi.fn(),
    upload: vi.fn(async () => ({
      status: 200,
      data: { id: 30, name: "evidence.txt" },
    })),
  };
});
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant-a",
    account: { id: api.accountId },
    permissions: api.permissions,
  }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: async () => mailDefinition,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
  mailAttachmentUpload: api.upload,
}));

const mailDefinition = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).find((app) => app.id === "mail");
if (!mailDefinition?.protocol)
  throw new Error("Missing generated mail protocol");
const application = mailDefinition.protocol;
const mailbox = {
  id: 8,
  name: "Work",
  emailAddress: "ada@example.test",
  defaultSend: true,
  status: "active",
  revision: 1,
  channels: [
    {
      direction: "send",
      protocol: "smtp",
      host: "smtp.old.test",
      port: 465,
      tlsMode: "tls",
      username: "ada@example.test",
      verificationStatus: "ok",
      credential: { version: 1, fingerprint: "1234567890abcdef" },
    },
    {
      direction: "receive",
      protocol: "pop3",
      host: "pop.old.test",
      port: 995,
      tlsMode: "tls",
      username: "ada@example.test",
      verificationStatus: "ok",
      credential: { version: 1, fingerprint: "1234567890abcdef" },
    },
  ],
};
const sender = {
  id: mailbox.id,
  name: mailbox.name,
  emailAddress: mailbox.emailAddress,
  defaultSend: true,
  status: "active",
  shared: false,
  canSend: true,
  canRead: true,
  canDownload: true,
  canReadSent: true,
};
const sharedBox = {
  ...mailbox,
  id: 9,
  name: "People",
  emailAddress: "hr@example.test",
  mode: "both",
  defaultSend: false,
};
const sharedOption = {
  ...sender,
  id: 9,
  name: sharedBox.name,
  emailAddress: sharedBox.emailAddress,
  defaultSend: false,
  shared: true,
  canDownload: false,
};
const delivery = {
  id: 12,
  mailboxId: 8,
  messageId: 20,
  status: "failed",
  attempts: 1,
  createdAt: "2026-11-19T04:00:00Z",
  subject: "Retry me",
  from: "ada@example.test",
};
const message = {
  id: 20,
  mailboxId: 8,
  direction: "inbound",
  folder: "inbox",
  subject: "Hello",
  from: "sender@example.test",
  occurredAt: "2026-11-19T04:00:00Z",
  read: false,
};

beforeEach(() => {
  api.permissions = [...api.mailManager];
  api.accountId = 7;
  api.unreadCount = 0;
  api.unreadError = false;
  api.read.mockReset();
  api.execute.mockReset();
  api.read.mockImplementation(
    async (name: string, input: { page?: number; pageSize?: number }) => {
      if (name === "navigation.menu.read")
        return runtimeNavigationFixture([mailDefinition]);
      if (name === "mail.mailbox.list") return { items: [mailbox] };
      if (name === "mail.mailbox.options")
        return { items: [sender, sharedOption] };
      if (name === "mail.delivery.list") return { items: [delivery] };
      if (name === "mail.message.unread.count") {
        if (api.unreadError) throw new Error("Unread count unavailable");
        return { count: api.unreadCount };
      }
      if (name === "mail.message.list")
        return {
          items: [message],
          total: 1,
          page: input.page ?? 1,
          pageSize: input.pageSize ?? 50,
        };
      if (name === "mail.message.get")
        return {
          ...message,
          bodyHtml: "<p>Mail content</p>",
          bodyText: "Mail content",
          recipients: [
            { kind: "to", address: "ada@example.test", displayName: "Ada" },
          ],
          attachments: [],
        };
      throw new Error("Unexpected provider");
    },
  );
  api.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data: name === "mail.mailbox.onboard" ? { id: 9, status: "active" } : {},
  }));
});

function view(node: ReactElement, path = "/mail") {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={[path]}>{node}</MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}
function open(path: string, readOnly = false) {
  return view(
    <Routes>
      {application.pages.map((page) => (
        <Route
          key={page.id}
          path={page.route}
          element={
            <ProtocolPage
              application={application}
              page={page}
              readOnly={readOnly}
            />
          }
        />
      ))}
    </Routes>,
    path,
  );
}

function mailMenu() {
  const badge = application.navigation?.[0]?.badge;
  const provider = application.providers.find(
    (entry) => entry.id === badge?.provider,
  );
  if (!mailDefinition || !badge || !provider)
    throw new Error("Missing generated mail menu badge");
  return (
    <ConsoleMenuLink
      link={{
        to: "/mail",
        label: "Personal mail",
        icon: Mail,
        menuKey: "mail/mail.inbox",
        badgeSource: {
          applicationId: "mail",
          metadataVersion: mailDefinition.metadataVersion,
          badge,
          provider: {
            id: provider.id,
            capability: provider.capability,
            permission: provider.permission,
            resultPath: provider.resultPath,
            input: provider.input.map(({ target, value }) => {
              if (value.kind !== "literal" || value.literal === undefined)
                throw new Error("Expected a static mail badge input");
              return { target, literal: value.literal };
            }),
          },
        },
      }}
      primary
    />
  );
}

it("shows the count when collapsed and refreshes after the mail read action", async () => {
  api.permissions.push("mail.message.unread.count", "mail.message.flag.update");
  api.unreadCount = 102;
  api.execute.mockImplementation(async (name: string) => {
    if (name === "mail.message.flag.update") api.unreadCount = 98;
    return { status: "succeeded", data: {} };
  });
  const user = userEvent.setup();
  view(
    <>
      <div className="navigation-collapsed">
        <nav className="console-nav">{mailMenu()}</nav>
      </div>
      <Routes>
        <Route path="/mail/*" element={<DynamicApplicationRoute />} />
      </Routes>
    </>,
  );
  expect(await screen.findByText("99+")).toBeVisible();
  expect(
    screen.getByRole("link", { name: "Personal mail" }),
  ).toHaveAccessibleDescription("102 unread emails");
  await user.click(
    await screen.findByRole("button", { name: message.subject }),
  );
  expect(await screen.findByText("98")).toBeVisible();
  // The inbox and the detail each load sender options once. Marking a
  // message as read changes neither set of options.
  expect(
    api.read.mock.calls.filter(([name]) => name === "mail.mailbox.options"),
  ).toHaveLength(2);
  expect(
    screen.getByRole("link", { name: "Personal mail" }),
  ).toHaveAccessibleDescription("98 unread emails");
});

it("hides a failed count and clears the previous count on identity change", async () => {
  api.permissions.push("mail.message.unread.count");
  api.unreadCount = 5;
  function SwitchableMenu() {
    const [, setAccount] = useState(api.accountId);
    return (
      <>
        {mailMenu()}
        <button
          onClick={() => {
            api.accountId = 8;
            api.unreadError = true;
            setAccount(8);
          }}
        >
          Switch account
        </button>
      </>
    );
  }
  view(<SwitchableMenu />);
  expect(await screen.findByText("5")).toBeVisible();
  await userEvent.click(screen.getByRole("button", { name: "Switch account" }));
  expect(screen.queryByText("5")).toBeNull();
  await waitFor(() => expect(api.read).toHaveBeenCalledTimes(2));
  expect(screen.getByRole("link", { name: "Personal mail" })).toHaveAttribute(
    "href",
    "/mail",
  );
});

it("leaves the mail link available without polling an unauthorized badge", () => {
  view(mailMenu());
  const link = screen.getByRole("link", { name: "Personal mail" });
  expect(link).toBeVisible();
  expect(link.querySelector(".console-nav-external")).toBeNull();
  expect(api.read).not.toHaveBeenCalled();
});

it("opens an external menu link in a separate tab with the jump icon", () => {
  view(
    <ConsoleMenuLink
      primary={false}
      link={{
        to: "https://example.com/help",
        external: true,
        label: "Help portal",
        icon: Mail,
        menuKey: "test/help",
      }}
    />,
  );
  const link = screen.getByRole("link", { name: "Help portal" });
  expect(link).toHaveAttribute("href", "https://example.com/help");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(link).toHaveAccessibleDescription("Opens in a new tab");
  expect(link.querySelector(".console-nav-external")).toHaveAttribute(
    "aria-hidden",
    "true",
  );
});

it.each(["javascript:alert(1)", "//example.com", "https://user@example.com"])(
  "does not render an invalid external destination %s",
  (to) => {
    view(
      <ConsoleMenuLink
        primary
        link={{
          to,
          external: true,
          label: "Help portal",
          icon: Mail,
          menuKey: "test/help",
        }}
      />,
    );
    expect(screen.queryByRole("link", { name: "Help portal" })).toBeNull();
  },
);

async function choose(
  user: ReturnType<typeof userEvent.setup>,
  action: string,
) {
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  await user.click(await screen.findByRole("menuitem", { name: action }));
}
function invoked(name: string, payload: Record<string, unknown>) {
  expect(api.execute).toHaveBeenCalledWith(
    name,
    "1.0.0",
    payload,
    expect.any(String),
    expect.any(String),
    undefined,
  );
}

it.each([
  ["/mail/deliveries", "Delivery queue"],
  ["/mail/mailboxes", "Mailboxes"],
])("keeps the back link in the page heading at %s", async (path, title) => {
  const user = userEvent.setup();
  vi.stubGlobal("matchMedia", () => ({
    matches: true,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  onTestFinished(() => {
    vi.unstubAllGlobals();
  });
  view(
    <Routes>
      <Route path="/mail/*" element={<DynamicApplicationRoute />} />
    </Routes>,
    path,
  );
  const heading = await screen.findByRole("heading", { name: title });
  const back = screen.getByRole("link", { name: "Back to inbox" });

  const titleGroup = heading.closest(
    '[data-layout-id="mail-management-title"]',
  );
  expect(titleGroup).toContainElement(back);
  expect(titleGroup).toHaveStyle({
    gridColumn: "span 12",
    gridTemplateColumns: "max-content minmax(0, 1fr)",
    gap: "12px",
  });
  const grid = titleGroup?.parentElement;
  expect(grid).toHaveStyle({
    gridTemplateColumns: "repeat(24, minmax(0, 1fr))",
  });
  expect(back.querySelector("svg")).toHaveAttribute("aria-hidden", "true");

  await user.click(back);
  expect(await screen.findByRole("heading", { name: "Inbox" })).toBeVisible();
});

it("shows message headers and opens the detail directly from the subject", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({
    items: [
      message,
      { ...message, id: 21, subject: "Earlier message", read: true },
    ],
    total: 2,
    page: 1,
    pageSize: 50,
  });
  open("/mail");
  expect(await screen.findByRole("heading", { name: "Inbox" })).toBeVisible();
  const inbox = within(await screen.findByRole("region", { name: "Inbox" }));
  const openMessage = inbox.getByRole("button", { name: message.subject });
  expect(within(openMessage).getByText(message.from)).toBeVisible();
  expect(within(openMessage).getByText("Unread")).toBeVisible();
  const readMessage = inbox.getByRole("button", { name: "Earlier message" });
  expect(within(readMessage).getByText("Read")).toBeVisible();
  expect(openMessage).toHaveAttribute("data-unread", "true");
  expect(readMessage).not.toHaveAttribute("data-unread");
  expect(screen.getByRole("link", { name: "Mailboxes" })).toHaveAttribute(
    "href",
    "/mail/mailboxes",
  );
  await user.click(openMessage);
  expect(
    await screen.findByRole("heading", { name: message.subject }),
  ).toBeVisible();
  expect(screen.getByRole("link", { name: "Back to inbox" })).toHaveAttribute(
    "href",
    "/mail",
  );
  expect(screen.queryByRole("link", { name: "Compose" })).toBeNull();
  expect(screen.getByText(message.from)).toBeVisible();
  expect(screen.getByText("Ada <ada@example.test>")).toBeVisible();
  expect(screen.getByText("Date")).toBeVisible();
  expect(await screen.findByTitle("Message body")).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("Mail content"),
  );
  expect(api.read).toHaveBeenCalledWith(
    "mail.message.get",
    { id: 20 },
    expect.anything(),
    "1.0.0",
  );
  await waitFor(() =>
    invoked("mail.message.flag.update", { id: 20, read: true }),
  );
});

it("puts paging beside the recommendation action and updates the range", async () => {
  const user = userEvent.setup();
  api.read
    .mockResolvedValueOnce({ items: [message], total: 2, page: 1, pageSize: 1 })
    .mockResolvedValueOnce({ items: [sender, sharedOption] })
    .mockResolvedValueOnce({
      items: [{ ...message, id: 21 }],
      total: 2,
      page: 2,
      pageSize: 1,
    });
  open("/mail");
  const navigation = await screen.findByRole("navigation", {
    name: "Message pages",
  });
  expect(navigation.parentElement).toContainElement(
    screen.getByRole("button", { name: "Find emails worth reading" }),
  );
  const paging = within(navigation);
  expect(paging.getByText("1–1 of 2")).toBeVisible();
  expect(paging.getByRole("button", { name: "Previous page" })).toBeDisabled();

  await user.click(paging.getByRole("link", { name: "Next page" }));
  expect(await screen.findByText("2–2 of 2")).toBeVisible();
  const lastPage = within(
    screen.getByRole("navigation", { name: "Message pages" }),
  );
  expect(lastPage.getByRole("link", { name: "Previous page" })).toBeEnabled();
  expect(lastPage.getByRole("button", { name: "Next page" })).toBeDisabled();
});

it("provides a detail entry even when the message has no subject or sender", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({
    items: [{ ...message, subject: "", from: "" }],
    total: 1,
    page: 1,
    pageSize: 50,
  });
  open("/mail");
  expect(await screen.findByText("Unknown sender")).toBeVisible();
  await user.click(await screen.findByRole("button", { name: "(no subject)" }));
  expect(await screen.findByTitle("Message body")).toBeVisible();
});

it("opens a message URL through the production Runtime router", async () => {
  view(
    <Routes>
      <Route path="/mail/*" element={<DynamicApplicationRoute />} />
    </Routes>,
    "/mail/20",
  );
  expect(
    await screen.findByRole("heading", { name: message.subject }),
  ).toBeVisible();
  expect(screen.getByTitle("Message body")).toBeVisible();
});

it("recommends recent mail and opens the original message", async () => {
  const user = userEvent.setup();
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    data: {
      items: [
        {
          id: 20,
          subject: "Review requested",
          from: "sender@example.test",
          reason: "Approval is due tomorrow.",
        },
      ],
    },
  });
  open("/mail");

  await user.click(
    await screen.findByRole("button", { name: "Find emails worth reading" }),
  );
  invoked("mail.inbox.recommend", { locale: "en" });
  expect(await screen.findByText("Approval is due tomorrow.")).toBeVisible();
  await user.click(screen.getByRole("link", { name: "Review requested" }));
  await waitFor(() =>
    expect(api.read).toHaveBeenCalledWith(
      "mail.message.get",
      { id: 20 },
      expect.anything(),
      "1.0.0",
    ),
  );
});

it("analyzes the open message and renders its summary and deadlines", async () => {
  const user = userEvent.setup();
  api.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "mail.message.analyze"
        ? {
            summary: "The approval is requested.",
            keyPoints: [],
            actionItems: [{ task: "Approve the draft", deadline: "Friday" }],
            deadlines: ["Friday"],
            truncated: false,
          }
        : {},
  }));
  open("/mail/20");

  await user.click(
    await screen.findByRole("button", { name: "Analyze email" }),
  );
  invoked("mail.message.analyze", { id: 20, locale: "en" });
  expect(await screen.findByText("The approval is requested.")).toBeVisible();
  expect(screen.getByText("Approve the draft")).toBeVisible();
  expect(screen.getByText("Due Friday")).toBeVisible();
});

it("loads and opens the connection dialog from a mailbox Provider with no records", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({ items: [] });
  open("/mail/mailboxes");
  await user.click(
    await screen.findByRole("button", { name: "Connect mailbox" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Connect mailbox" }),
  );
  await user.type(dialog.getByLabelText("Display name"), "Personal");
  await user.type(dialog.getByLabelText("Email address"), "ada@example.test");
  await user.type(
    dialog.getByLabelText("Password or app password"),
    "app-password",
  );
  expect(dialog.getByLabelText("SMTP host")).toHaveValue("smtp.example.test");
  expect(dialog.getByLabelText("POP3S host")).toHaveValue("pop.example.test");
  expect(dialog.getByLabelText("SMTP port")).toHaveValue(587);
  expect(dialog.getByLabelText("POP3 port")).toHaveValue(995);
  expect(dialog.getByLabelText("POP3 encryption")).toHaveAttribute("readonly");
  await user.click(dialog.getByRole("button", { name: "Connect mailbox" }));
  await waitFor(() =>
    invoked("mail.mailbox.onboard", {
      name: "Personal",
      emailAddress: "ada@example.test",
      password: "app-password",
      smtpHost: "smtp.example.test",
      smtpPort: 587,
      smtpTls: "starttls",
      smtpUsername: "ada@example.test",
      receiveProtocol: "pop3",
      receiveTls: "tls",
      receiveHost: "pop.example.test",
      receivePort: 995,
      receiveUsername: "ada@example.test",
    }),
  );
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Mailbox changes saved",
  );
});

it("validates ports and submits custom settings when connecting a mailbox", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({ items: [] });
  open("/mail/mailboxes");
  await user.click(
    await screen.findByRole("button", { name: "Connect mailbox" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Connect mailbox" }),
  );
  const email = dialog.getByLabelText("Email address");
  const smtpPort = dialog.getByLabelText("SMTP port");
  const popPort = dialog.getByLabelText("POP3 port");
  const popUsername = dialog.getByLabelText("POP3 username");
  const encryption = dialog.getByLabelText("SMTP encryption");
  const connect = dialog.getByRole("button", { name: "Connect mailbox" });

  await user.type(dialog.getByLabelText("Display name"), "Personal");
  await user.type(email, "ada@example.test");
  await user.type(
    dialog.getByLabelText("Password or app password"),
    "app-password",
  );
  await user.clear(popUsername);
  await user.type(popUsername, "incoming-user");
  await user.clear(email);
  await user.type(email, "mail@example.test");
  expect(popUsername).toHaveValue("incoming-user");
  expect(dialog.getByLabelText("SMTP username")).toHaveValue(
    "mail@example.test",
  );

  await chooseOption(user, encryption, "TLS (SSL)");
  expect(smtpPort).toHaveValue(465);
  await user.clear(smtpPort);
  await user.type(smtpPort, "2465");
  await user.clear(popPort);
  await user.type(popPort, "65536");
  await user.click(connect);
  expect(await dialog.findByRole("alert")).toHaveTextContent(
    "Enter a whole-number port from 1 to 65535.",
  );
  expect(api.execute).not.toHaveBeenCalled();

  await user.clear(popPort);
  await user.type(popPort, "1995");
  await user.click(connect);
  await waitFor(() =>
    invoked(
      "mail.mailbox.onboard",
      expect.objectContaining({
        emailAddress: "mail@example.test",
        smtpTls: "tls",
        smtpPort: 2465,
        smtpUsername: "mail@example.test",
        receiveProtocol: "pop3",
        receivePort: 1995,
        receiveUsername: "incoming-user",
      }),
    ),
  );
});

it("connects an IMAP mailbox and submits the selected encryption mode and port", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({ items: [] });
  open("/mail/mailboxes");
  await user.click(
    await screen.findByRole("button", { name: "Connect mailbox" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Connect mailbox" }),
  );
  await user.type(dialog.getByLabelText("Display name"), "Personal");
  await user.type(dialog.getByLabelText("Email address"), "ada@example.test");
  await user.type(
    dialog.getByLabelText("Password or app password"),
    "app-password",
  );
  await chooseOption(
    user,
    dialog.getByLabelText("Incoming mail protocol"),
    "IMAP",
  );
  expect(dialog.getByLabelText("IMAP host")).toHaveValue("imap.example.test");
  const port = dialog.getByLabelText("IMAP port");
  expect(port).toHaveValue(993);
  await chooseOption(
    user,
    dialog.getByLabelText("IMAP encryption"),
    "STARTTLS",
  );
  expect(port).toHaveValue(143);
  await user.clear(port);
  await user.type(port, "1143");
  await user.click(dialog.getByRole("button", { name: "Connect mailbox" }));
  await waitFor(() =>
    invoked(
      "mail.mailbox.onboard",
      expect.objectContaining({
        receiveProtocol: "imap",
        receiveHost: "imap.example.test",
        receivePort: 1143,
        receiveTls: "starttls",
        receiveUsername: "ada@example.test",
      }),
    ),
  );
});

it("loads and edits saved connection options and submits credential changes separately", async () => {
  const user = userEvent.setup();
  open("/mail/mailboxes");
  await choose(user, "Edit");
  const smtp = screen.getByLabelText("SMTP host");
  const smtpPort = screen.getByLabelText("SMTP port");
  const smtpUsername = screen.getByLabelText("SMTP username");
  const smtpEncryption = screen.getByLabelText("SMTP encryption");
  expect(smtpPort).toHaveValue(465);
  expect(smtpUsername).toHaveValue("ada@example.test");
  expect(smtpEncryption).toHaveTextContent("TLS (SSL)");
  expect(screen.getByLabelText("POP3 port")).toHaveValue(995);
  await user.clear(smtp);
  await user.type(smtp, "smtp.new.test");
  await user.clear(smtpPort);
  await user.type(smtpPort, "2587");
  await user.clear(smtpUsername);
  await user.type(smtpUsername, "outgoing-user");
  await chooseOption(user, smtpEncryption, "STARTTLS");
  await user.click(screen.getByRole("button", { name: "Save mailbox" }));
  await waitFor(() =>
    invoked(
      "mail.mailbox.update",
      expect.objectContaining({
        id: 8,
        revision: 1,
        smtpHost: "smtp.new.test",
        smtpPort: 2587,
        smtpUsername: "outgoing-user",
        smtpTls: "starttls",
        receivePort: 995,
      }),
    ),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await choose(user, "New SMTP password");
  await user.type(
    screen.getByLabelText("New SMTP password", { selector: "input" }),
    "new-secret",
  );
  await user.click(screen.getByRole("button", { name: "Save password" }));
  await waitFor(() =>
    invoked("mail.mailbox.credential.replace", {
      mailboxId: 8,
      purpose: "smtp",
      password: "new-secret",
    }),
  );
});

it("loads an existing IMAP mailbox and targets its receiving credential", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValue({
    items: [
      {
        ...mailbox,
        channels: [
          mailbox.channels[0],
          {
            ...mailbox.channels[1],
            protocol: "imap",
            port: 1143,
            tlsMode: "starttls",
          },
        ],
      },
    ],
  });
  open("/mail/mailboxes");
  await choose(user, "Edit");
  expect(screen.getByLabelText("Incoming mail protocol")).toHaveTextContent(
    "IMAP",
  );
  expect(screen.getByLabelText("IMAP encryption")).toHaveTextContent(
    "STARTTLS",
  );
  expect(screen.getByLabelText("IMAP port")).toHaveValue(1143);
  await user.click(screen.getByRole("button", { name: "Cancel" }));
  await choose(user, "New incoming mail password");
  await user.type(
    screen.getByLabelText("New incoming mail password", { selector: "input" }),
    "new-secret",
  );
  await user.click(screen.getByRole("button", { name: "Save password" }));
  await waitFor(() =>
    invoked("mail.mailbox.credential.replace", {
      mailboxId: 8,
      purpose: "imap",
      password: "new-secret",
    }),
  );
});

it("uses Runtime actions for retries and confirms delivery cancellation", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValueOnce({
    items: [{ ...delivery, status: "queued" }],
  });
  open("/mail/deliveries");
  await choose(user, "Cancel delivery");
  expect(api.execute).not.toHaveBeenCalled();
  const dialog = within(
    await screen.findByRole("dialog", { name: "Cancel delivery" }),
  );
  await user.click(dialog.getByRole("button", { name: "Cancel delivery" }));
  await waitFor(() => invoked("mail.delivery.cancel", { id: 12 }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await choose(user, "Retry");
  await waitFor(() => invoked("mail.delivery.retry", { id: 12 }));
});

it("hides delivery mutations for an account with only read permission", async () => {
  api.permissions = [...api.mailRead];
  open("/mail/deliveries");
  expect(await screen.findByText(delivery.subject)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
  expect(screen.queryByRole("link", { name: "Compose" })).toBeNull();
});

it("displays a retryable Runtime Provider error", async () => {
  api.read.mockRejectedValueOnce(new ApiError("unavailable", 503));
  const user = userEvent.setup();
  open("/mail/mailboxes");
  await user.click(
    within(await screen.findByRole("alert")).getByRole("button", {
      name: "Try again",
    }),
  );
  expect(await screen.findByText(mailbox.emailAddress)).toBeVisible();
});

function enterMessageBody() {
  const editor = screen.getByRole("textbox", { name: "Message body" });
  const lexical = getNearestEditorFromDOMNode(editor);
  if (!lexical) throw new Error("Missing mounted HTML editor");
  act(() =>
    lexical.update(
      () => {
        $getRoot().selectEnd();
        const selection = $getSelection();
        if (!$isRangeSelection(selection))
          throw new Error("Missing editor selection");
        selection.insertText("Good morning");
      },
      { discrete: true },
    ),
  );
}

it.each([sender, sharedOption])(
  "refreshes cached sent and delivery lists after sending from $emailAddress",
  async (box) => {
    const user = userEvent.setup();
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const suffix = box.shared ? "?mailboxId=" + box.id : "";
    const router = createMemoryRouter(
      [
        {
          element: <WorkspaceHost />,
          children: [{ path: "*", element: <DynamicApplicationRoute /> }],
        },
      ],
      { initialEntries: ["/mail/sent" + suffix] },
    );
    onTestFinished(() => {
      router.dispose();
      client.clear();
    });
    const baseRead = api.read.getMockImplementation()!;
    const reads = (name: string) =>
      api.read.mock.calls.filter(([target]) => name === target).length;
    api.read.mockImplementation(
      (name: string, input: Record<string, unknown>, ...rest: unknown[]) => {
        const sent = api.execute.mock.calls.some(
          ([target]) => target === "mail.message.send",
        );
        if (name === "mail.message.list" && input.folder === "sent") {
          return {
            items: [
              {
                ...message,
                mailboxId: box.id,
                folder: "sent",
                direction: "outbound",
                subject: sent ? "New test message" : "Old test message",
              },
            ],
            total: 1,
            page: 1,
            pageSize: 50,
          };
        }
        if (name === "mail.delivery.list")
          return {
            items: [
              {
                ...delivery,
                mailboxId: box.id,
                subject: sent ? "New delivery" : "Old delivery",
              },
            ],
          };
        return baseRead(name, input, ...rest);
      },
    );
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </I18nextProvider>,
    );
    await screen.findByText("Old test message");
    const go = (path: string) =>
      act(async () => {
        await router.navigate(path + suffix);
      });
    await go("/mail/deliveries");
    await screen.findByText("Old delivery");
    await go("/mail/compose");
    expect(
      await screen.findByRole("combobox", { name: "From" }),
    ).toHaveTextContent(box.emailAddress);
    await user.type(screen.getByLabelText("To"), "alex@example.test");
    await user.type(screen.getByLabelText("Subject"), "New test message");
    enterMessageBody();
    const mailboxReads = reads("mail.mailbox.options");
    await user.click(screen.getByRole("button", { name: "Send email" }));
    expect(
      await screen.findByRole("button", { name: "New test message" }),
    ).toBeVisible();
    expect(router.state.location.pathname + router.state.location.search).toBe(
      "/mail/sent" + suffix,
    );
    expect(reads("mail.message.list")).toBe(2);
    expect(reads("mail.delivery.list")).toBe(1);
    await go("/mail/deliveries");
    expect(await screen.findByText("New delivery")).toBeVisible();
    expect(reads("mail.delivery.list")).toBe(2);
    expect(reads("mail.mailbox.options")).toBe(mailboxReads);
  },
);

it("uploads a private attachment and submits its ID through the Runtime action", async () => {
  const rangeGeometry = Object.getOwnPropertyDescriptor(
    Range.prototype,
    "getBoundingClientRect",
  );
  Object.defineProperty(Range.prototype, "getBoundingClientRect", {
    configurable: true,
    value: () => new DOMRect(),
  });
  onTestFinished(() => {
    if (rangeGeometry) {
      Object.defineProperty(
        Range.prototype,
        "getBoundingClientRect",
        rangeGeometry,
      );
    } else {
      Reflect.deleteProperty(Range.prototype, "getBoundingClientRect");
    }
  });
  const user = userEvent.setup();
  open("/mail/compose");
  const sender = await screen.findByRole("combobox", { name: "From" });
  await waitFor(() => expect(sender).toHaveTextContent(mailbox.emailAddress));
  await user.type(screen.getByLabelText("To"), "recipient@example.test");
  await user.type(screen.getByLabelText("Subject"), "With attachment");
  const editor = screen.getByRole("textbox", { name: "Message body" });
  await user.click(editor);
  const lexical = getNearestEditorFromDOMNode(editor);
  if (!lexical) throw new Error("Missing mounted HTML editor");
  act(() => lexical.update(() => $getRoot().selectEnd(), { discrete: true }));
  const bold = screen.getByRole("button", { name: "Bold" });
  await user.click(bold);
  expect(bold).toHaveAttribute("aria-pressed", "true");
  // jsdom does not implement the browser editing action behind beforeinput.
  act(() =>
    lexical.update(
      () => {
        const selection = $getSelection();
        if (!$isRangeSelection(selection))
          throw new Error("Missing editor selection");
        selection.insertText("Body");
      },
      { discrete: true },
    ),
  );
  expect(editor).toHaveTextContent("Body");
  await user.upload(
    screen.getByLabelText("Attachments"),
    new File(["evidence"], "evidence.txt", { type: "text/plain" }),
  );
  expect(await screen.findByText("evidence.txt")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Send email" }));
  expect(api.upload).toHaveBeenCalledWith(
    expect.objectContaining({
      name: "evidence.txt",
      mailboxId: mailbox.id,
      content: "ZXZpZGVuY2U=",
    }),
  );
  await waitFor(() =>
    invoked(
      "mail.message.send",
      expect.objectContaining({
        mailboxId: 8,
        fileIds: [30],
        html: expect.stringMatching(/<strong[^>]*>Body<\/strong>/),
      }),
    ),
  );
  expect(await screen.findByRole("heading", { name: "Sent" })).toBeVisible();
});

it("uses the AI form to fill the subject and rich-text draft for manual sending", async () => {
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    data: {
      suggestions: [
        { field: "to", value: "recipient@example.test" },
        { field: "cc", value: "reviewer@example.test, lead@example.test" },
        { field: "subject", value: "Schedule a review" },
        { field: "body", value: "Can we review the draft?\nThanks!" },
      ],
    },
  });
  const user = userEvent.setup();
  open("/mail/compose");
  await user.click(
    await screen.findByRole("button", { name: "Draft with AI" }),
  );
  await user.type(
    screen.getByRole("textbox", {
      name: "Describe the email and include any To or CC addresses",
    }),
    "Ask recipient@example.test for a draft review and CC reviewer@example.test, lead@example.test",
  );
  await user.click(screen.getByRole("button", { name: "Generate with AI" }));
  invoked("mail.message.suggest-draft", {
    sourceText:
      "Ask recipient@example.test for a draft review and CC reviewer@example.test, lead@example.test",
    includeSubject: true,
    includeTo: true,
    includeCc: true,
    locale: "en",
  });
  await waitFor(() =>
    expect(screen.getByLabelText("Subject")).toHaveValue("Schedule a review"),
  );
  expect(
    screen.getByRole("textbox", { name: "Message body" }),
  ).toHaveTextContent("Can we review the draft?");
  expect(api.execute).toHaveBeenCalledTimes(1);

  expect(screen.getByLabelText("To")).toHaveValue("recipient@example.test");
  expect(screen.getByLabelText("Cc")).toHaveValue(
    "reviewer@example.test, lead@example.test",
  );
  expect(
    api.read.mock.calls.filter(([name]) => name === "mail.mailbox.options"),
  ).toHaveLength(1);
  await user.click(screen.getByRole("button", { name: "Send email" }));
  await waitFor(() =>
    invoked(
      "mail.message.send",
      expect.objectContaining({
        subject: "Schedule a review",
        to: [{ address: "recipient@example.test" }],
        cc: [
          { address: "reviewer@example.test" },
          { address: "lead@example.test" },
        ],
        html: expect.stringMatching(
          /<p[^>]*>.*Can we review the draft\?.*<\/p><p[^>]*>.*Thanks!.*<\/p>/,
        ),
      }),
    ),
  );
});

it("replaces the displayed email with translated HTML while keeping image controls", async () => {
  api.execute.mockImplementation(async (name: string) => ({
    status: "succeeded",
    data:
      name === "mail.message.translate"
        ? {
            subject: "Translated subject",
            body: "Translated body",
            bodyHtml:
              '<table style="color:#333"><tbody><tr><td>Translated body<img src="https://example.test/hero.png"></td></tr></tbody></table>',
            truncated: false,
          }
        : {},
  }));
  const user = userEvent.setup();
  open("/mail/20");
  expect(await screen.findByRole("heading", { name: "Hello" })).toBeVisible();

  await user.click(screen.getByRole("button", { name: "Translate with AI" }));
  invoked("mail.message.translate", { id: 20, locale: "en" });
  expect(
    await screen.findByRole("heading", { name: "Translated subject" }),
  ).toBeVisible();
  const translatedFrame = screen.getByTitle("Message body");
  expect(translatedFrame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining(
      '<td>Translated body<img src="https://example.test/hero.png">',
    ),
  );
  expect(translatedFrame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("img-src 'none'"),
  );
  await user.click(
    screen.getByRole("button", { name: "Load external images" }),
  );
  expect(translatedFrame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("img-src https:"),
  );

  await user.click(screen.getByRole("button", { name: "Show original" }));
  expect(screen.getByRole("heading", { name: "Hello" })).toBeVisible();
  expect(screen.getByTitle("Message body")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Show translation" }));
  expect(
    screen.getByRole("heading", { name: "Translated subject" }),
  ).toBeVisible();
  expect(
    api.execute.mock.calls.filter(
      ([name]) => name === "mail.message.translate",
    ),
  ).toHaveLength(1);
});

it("switches the independent reader between HTML and plain text", async () => {
  const user = userEvent.setup();
  open("/mail/20");
  expect(await screen.findByTitle("Message body")).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("default-src 'none'"),
  );
  await user.click(screen.getByRole("button", { name: "Show plain text" }));
  expect(screen.getByText("Mail content")).toBeVisible();
  expect(screen.queryByTitle("Message body")).toBeNull();
  await user.click(
    screen.getByRole("button", { name: "Show formatted message" }),
  );
  expect(screen.getByTitle("Message body")).toBeVisible();
});

it("keeps HTML in a sandboxed frame and falls back to plain text", () => {
  view(<EmailHtml html="<p>Safe</p>" text="Safe" />);
  const frame = screen.getByTitle("Message body");
  expect(frame).toHaveAttribute(
    "sandbox",
    "allow-same-origin allow-popups allow-popups-to-escape-sandbox",
  );
  expect(frame.getAttribute("srcdoc")).toContain("<p>Safe</p>");
  view(<EmailHtml text="Plain fallback" />);
  expect(screen.getByText("Plain fallback")).toBeVisible();
});

it("allows external images in the message frame only after a click", async () => {
  const user = userEvent.setup();
  view(
    <EmailHtml
      html={
        '<table><tr><td style="background-color:#3264ff"><img src="https://example.test/banner.png" alt="Banner"></td></tr></table>'
      }
      text="October"
    />,
  );
  const frame = screen.getByTitle("Message body");
  expect(frame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("img-src 'none'"),
  );
  expect(frame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("background-color:#3264ff"),
  );
  await user.click(
    screen.getByRole("button", { name: "Load external images" }),
  );
  expect(frame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("img-src https:"),
  );
  await user.click(
    screen.getByRole("button", { name: "Hide external images" }),
  );
  expect(frame).toHaveAttribute(
    "srcdoc",
    expect.stringContaining("img-src 'none'"),
  );
});

it.each([
  ['background="https://example.test/hero.png"'],
  ['style="background-image: url(&#34;https://example.test/hero.png&#34;)"'],
  [
    'style="background: #fff url(&#39;https://example.test/hero.png&#39;) center/cover no-repeat"',
  ],
])(
  "offers the image toggle for a background-only email with %s",
  async (attribute) => {
    const user = userEvent.setup();
    view(
      <EmailHtml
        html={`<table><tr><td ${attribute}>October</td></tr></table>`}
        text="October"
      />,
    );
    const frame = screen.getByTitle("Message body");
    expect(frame).toHaveAttribute("srcdoc", expect.stringContaining(attribute));
    expect(frame).toHaveAttribute(
      "srcdoc",
      expect.stringContaining("img-src 'none'"),
    );
    await user.click(
      screen.getByRole("button", { name: "Load external images" }),
    );
    expect(frame).toHaveAttribute(
      "srcdoc",
      expect.stringContaining("img-src https:"),
    );
    await user.click(
      screen.getByRole("button", { name: "Hide external images" }),
    );
    expect(frame).toHaveAttribute(
      "srcdoc",
      expect.stringContaining("img-src 'none'"),
    );
  },
);

it("scopes mail and compose to the selected business mailbox without granting configuration", async () => {
  const user = userEvent.setup();
  api.permissions = [...api.mailRead, "mail.message.send"];
  open("/mail");
  expect(await screen.findByRole("link", { name: "Compose" })).toBeVisible();
  expect(screen.queryByRole("link", { name: "Business mailboxes" })).toBeNull();
  const picker = await screen.findByRole("combobox", {
    name: "Switch mailbox",
  });
  await chooseOption(user, picker, /Business · People/);
  await waitFor(() =>
    expect(api.read).toHaveBeenCalledWith(
      "mail.message.list",
      expect.objectContaining({ folder: "inbox", mailboxId: 9 }),
      expect.anything(),
      "1.0.0",
    ),
  );
  expect(
    screen.queryByRole("button", { name: "Find emails worth reading" }),
  ).toBeNull();
  expect(screen.getByRole("link", { name: "Delivery queue" })).toHaveAttribute(
    "href",
    "/mail/deliveries?mailboxId=9",
  );
  await user.click(screen.getByRole("link", { name: "Compose" }));
  expect(
    await screen.findByRole("combobox", { name: "From" }),
  ).toHaveTextContent("hr@example.test");
  expect(screen.queryByRole("button", { name: "Draft with AI" })).toBeNull();
  expect(api.read.mock.calls.map(([name]) => name)).not.toContain(
    "mail.mailbox.list",
  );
});

it("keeps a shared reply on its original sender and withholds AI and unauthorized attachment actions", async () => {
  const user = userEvent.setup();
  api.permissions = [
    ...api.mailRead,
    "mail.message.send",
    "mail.attachment.read",
  ];
  const sharedMessage = {
    ...message,
    mailboxId: 9,
    read: true,
    shared: true,
    canSend: true,
    canDownload: false,
    bodyText: "Application",
    recipients: [
      { kind: "to", address: sharedBox.emailAddress, displayName: "HR" },
    ],
    attachments: [
      {
        id: 12,
        fileId: 55,
        filename: "resume.pdf",
        mime: "application/pdf",
        size: 28,
        disposition: "attachment",
      },
    ],
  };
  api.read.mockImplementation(async (name: string) => {
    if (name === "mail.message.get") return sharedMessage;
    if (name === "mail.mailbox.options")
      return { items: [sender, sharedOption] };
    throw new Error("Unexpected Provider");
  });
  open("/mail/20");
  expect(await screen.findByText("resume.pdf")).toBeVisible();
  expect(screen.queryByRole("button", { name: "resume.pdf" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Analyze email" })).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Translate with AI" }),
  ).toBeNull();
  await user.click(screen.getByRole("button", { name: "Reply" }));
  const field = await screen.findByRole("combobox", { name: "From" });
  expect(field).toHaveTextContent("hr@example.test");
  expect(field).toBeDisabled();
  expect(
    api.read.mock.calls.filter(([name]) => name === "mail.message.get"),
  ).toHaveLength(2);
  expect(screen.getByLabelText("To")).toHaveValue(message.from);
  expect(screen.queryByRole("button", { name: "Draft with AI" })).toBeNull();
});

it("does not substitute the personal default for a revoked business sender", async () => {
  api.permissions = ["mail.message.send"];
  api.read.mockResolvedValueOnce({ items: [sender] });
  open("/mail/compose?mailboxId=9");
  expect(
    await screen.findByRole("combobox", { name: "From" }),
  ).toHaveTextContent("Mailbox unavailable");
  expect(screen.getByRole("button", { name: "Send email" })).toBeDisabled();
  expect(screen.queryByRole("button", { name: "Draft with AI" })).toBeNull();
});

it("queues a business email for senders without read or configuration permissions", async () => {
  const user = userEvent.setup();
  api.permissions = ["mail.message.send"];
  open("/mail/compose?mailboxId=9");
  await user.type(await screen.findByLabelText("To"), "alex@example.test");
  await user.type(screen.getByLabelText("Subject"), "Welcome");
  enterMessageBody();
  await user.click(screen.getByRole("button", { name: "Send email" }));
  expect(
    await screen.findByText("Your email is queued for delivery."),
  ).toBeVisible();
  invoked(
    "mail.message.send",
    expect.objectContaining({ mailboxId: 9, subject: "Welcome" }),
  );
  expect(api.read.mock.calls.map(([name]) => name)).not.toContain(
    "mail.message.list",
  );
  await user.click(screen.getByRole("button", { name: "Compose" }));
  expect(await screen.findByLabelText("To")).toHaveValue("");
});

it("keeps personal mail and standalone compose without business administration", async () => {
  api.permissions = ["mail.message.send"];
  expect(application.navigation?.map((item) => item.pageId)).toEqual([
    "mail.inbox",
    "mail.compose-page",
  ]);
  expect(application.pages.some((page) => page.route === "/mail/shared")).toBe(
    false,
  );
  expect(
    application.pages.find((page) => page.id === "mail.compose-page")
      ?.permission,
  ).toBe("mail.message.send");
  view(
    <Routes>
      <Route path="/mail/*" element={<DynamicApplicationRoute />} />
    </Routes>,
    "/mail/compose",
  );
  expect(await screen.findByRole("heading", { name: "Compose" })).toBeVisible();
  expect(screen.queryByRole("link", { name: "Back to inbox" })).toBeNull();
  expect(api.read.mock.calls.map(([name]) => name)).not.toContain(
    "mail.message.list",
  );
});
