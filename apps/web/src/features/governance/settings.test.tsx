import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { chooseOption } from "@/test/choose-option";
import { readFileSync } from "node:fs";
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import { I18nextProvider } from "react-i18next";
import { ThemeProvider, useTheme } from "@/app/providers/theme";
import { RuntimeProvider } from "./runtime";
import { i18n, changeLanguage } from "@/i18n";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { ProtocolPage } from "@/features/application-runtime/protocol";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";

const applications = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).filter(
  (app) => app.id === "system-settings" || app.id === "personal-preferences",
);

const priority = {
  id: 41,
  code: "priority",
  nameEn: "Priority",
  nameZh: "优先级",
  category: "general",
  kind: "flat",
  status: "active",
  revision: 1,
  target: { kind: "workspace", id: 0 },
};
const target = { kind: "workspace", id: 0 };
const detail = {
  document: { definition: priority, items: [] },
  drafts: [],
  history: [],
  references: 0,
  overrideRevision: 0,
  overrides: [],
};
const workspace = {
  target,
  revision: 0,
  definitions: [{ key: "branding.name" }, { key: "display.timezone" }],
  entries: [
    {
      key: "branding.name",
      value: '"Horizon"',
      source: "default",
      overridden: false,
      configured: true,
    },
  ],
  drafts: [],
  history: [],
};
const mocks = vi.hoisted(() => ({
  permissions: ["settings.workspace.read", "settings.draft.create"],
  read: vi.fn(),
  savedTheme: "light",
  execute: vi.fn(),
  importPreview: vi.fn(),
  importDraft: vi.fn<
    (id: number, values: unknown) => Promise<{ status: number }>
  >(async () => ({ status: 200 })),
  workspace: vi.fn(),
}));
const effective = () => ({
  revision: mocks.savedTheme,
  entries: [
    {
      key: "display.theme",
      value: JSON.stringify(mocks.savedTheme),
      source: mocks.savedTheme === "dark" ? "account:1" : "workspace:0",
      overridden: mocks.savedTheme === "dark",
      configured: true,
    },
  ],
});
vi.mock("@/features/identity/auth", () => {
  const useSession = () => ({
    tenantId: "t",

    account: { id: 1 },
    permissions: mocks.permissions,
  });
  return { useSession, useAuth: () => ({ profile: useSession() }) };
});
vi.mock("@/features/identity/shared", async (original) => {
  const actual = await original<typeof import("@/features/identity/shared")>();
  return {
    ...actual,
    useAdminData: () => ({
      data: { organizations: [], departments: [], catalog: [] },
    }),
  };
});
vi.mock("@/lib/capabilities", async (original) => {
  const actual = await original<typeof import("@/lib/capabilities")>();
  return {
    ...actual,
    runtimeApplication: async (id: string) =>
      applications.find((app) => app.id === id),
    runtimeRead: mocks.read,
    runtimeExecute: mocks.execute,
    settingsEffective: async () => ({ status: 200, data: effective() }),
  };
});
beforeEach(async () => {
  await changeLanguage("en", false);
  vi.clearAllMocks();
  mocks.permissions = ["settings.workspace.read", "settings.draft.create"];
  mocks.savedTheme = "light";
  mocks.workspace.mockResolvedValue(workspace);
  mocks.execute.mockImplementation(async (name, _version, input) => {
    if (name === "settings.preferences.update")
      mocks.savedTheme =
        input.changes[0]?.operation === "set" ? "dark" : "light";
    if (name === "dictionary.import.preview") {
      const result = await mocks.importPreview(input.id, {
        format: input.format,
        content: input.content,
      });
      return { status: "succeeded", data: result.data };
    }
    if (name === "dictionary.import.draft") {
      const { id, ...values } = input;
      await mocks.importDraft(id, values);
    }
    if (name === "settings.password.verify")
      return { status: "succeeded", data: { proof: "private-proof" } };
    return { status: "succeeded" };
  });
  localStorage.clear();
  mocks.read.mockImplementation(async (name: string) => {
    if (name === "navigation.menu.read")
      return runtimeNavigationFixture(applications);
    if (name === "settings.effective.read") return effective();
    if (name === "settings.workspace.read") return mocks.workspace();
    if (name === "settings.schedule.list") return [];
    if (name === "dictionary.detail.read") return detail;
    if (name === "dictionary.list.read")
      return {
        target: { kind: "workspace", id: 0 },
        definitions: [priority],
      };
    throw new Error("Unexpected read: " + name);
  });
});

function ThemeIndicator() {
  const { theme } = useTheme();
  return <output aria-label="Applied theme">{theme}</output>;
}

function show(path = "/settings", preview = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const settings = applications.find(
    (app) => app.id === "system-settings",
  )!.protocol!;
  return render(
    <I18nextProvider i18n={i18n}>
      <MemoryRouter initialEntries={[path]}>
        <QueryClientProvider client={client}>
          {preview ? (
            <ProtocolPage
              application={settings}
              page={settings.pages[0]}
              readOnly
            />
          ) : path === "/preferences" ? (
            <ThemeProvider>
              <RuntimeProvider>
                <DynamicApplicationRoute />
                <ThemeIndicator />
              </RuntimeProvider>
            </ThemeProvider>
          ) : (
            <DynamicApplicationRoute />
          )}
        </QueryClientProvider>
      </MemoryRouter>
    </I18nextProvider>,
  );
}

function showMenuSettings(write: boolean) {
  mocks.permissions = ["settings.workspace.read", "navigation.menu.read"];
  if (write) mocks.permissions.push("navigation.menu.order");
  const menus = ["Projects", "Mail"].map((en, i) => ({
    key: en + "/list",
    applicationId: en,
    applicationLabelKey: "governance:settings",
    labelKey: "governance:settings",
    route: "/" + en,
    icon: "boxes",
    sort: 1,
    label: { key: "", en, zhCN: en },
    position: {
      domain: en,
      domainLabel: { key: "", en, zhCN: en },
      domainOrder: i + 1,
      domainIcon: "boxes",
      group: "inbox",
      groupLabel: { key: "", en: "Inbox", zhCN: "收件箱" },
      groupOrder: 1,
      workspace: "applications",
      recommended: false,
    },
  }));
  const read = mocks.read.getMockImplementation()!;
  mocks.read.mockImplementation(async (name, input, signal, version) => {
    if (name !== "navigation.menu.read")
      return read(name, input, signal, version);
    if (version === "1.0.0")
      return {
        items: menus.map(
          ({
            key,
            applicationId,
            applicationLabelKey,
            labelKey,
            route,
            icon,
            sort,
          }) => ({
            key,
            applicationId,
            applicationLabelKey,
            labelKey,
            route,
            icon,
            sort,
          }),
        ),
      };
    return {
      ...runtimeNavigationFixture(applications),
      items: menus,
      revision: "7",
      shortcuts: [],
    };
  });
  show("/settings?tab=menus");
}

it("previews and saves a cross-application menu placement using the current revision", async () => {
  showMenuSettings(true);
  const user = userEvent.setup();
  await chooseOption(
    user,
    await screen.findByRole("combobox", { name: "Destination for Mail" }),
    "Projects / Inbox",
  );
  expect(mocks.execute).not.toHaveBeenCalled();
  expect(
    screen.queryByRole("heading", { name: "Mail / Inbox" }),
  ).not.toBeInTheDocument();
  expect(
    screen.getByRole("combobox", { name: "Destination for Mail" }),
  ).toHaveTextContent("Projects / Inbox");
  await user.click(screen.getByRole("button", { name: "Save layout" }));
  await waitFor(() =>
    expect(mocks.execute.mock.calls[0]?.slice(0, 3)).toEqual([
      "navigation.menu.order",
      "2.0.0",
      {
        revision: "7",
        orders: [
          { key: "Mail/list", domain: "Projects", group: "inbox", sort: 2 },
        ],
        domains: [],
        groups: [],
      },
    ]),
  );
  expect(await screen.findByText("Menu layout saved.")).toBeInTheDocument();
});

it("previews a new bilingual group and sends only the changed menu and group", async () => {
  showMenuSettings(true);
  const user = userEvent.setup();
  await user.click(
    (await screen.findAllByRole("button", { name: "Move to a new group" }))[0],
  );
  const dialog = within(screen.getByRole("dialog"));
  await user.type(
    dialog.getByRole("textbox", { name: "Group name in Chinese" }),
    "审批",
  );
  await user.type(
    dialog.getByRole("textbox", { name: "Group name in English" }),
    "Approvals",
  );
  await user.click(dialog.getByRole("button", { name: "Preview" }));
  expect(
    await screen.findByRole("heading", { name: "Projects / Approvals" }),
  ).toBeInTheDocument();
  expect(mocks.execute).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Save layout" }));
  await waitFor(() => expect(mocks.execute).toHaveBeenCalledOnce());
  const payload = mocks.execute.mock.calls[0][2] as {
    groups: { id: string }[];
  };
  const id = payload.groups[0].id;
  expect(id).toMatch(/^custom-/);
  expect(payload).toEqual({
    revision: "7",
    orders: [{ key: "Projects/list", domain: "Projects", group: id, sort: 1 }],
    domains: [],
    groups: [
      { id, domain: "Projects", zhCN: "审批", en: "Approvals", order: 1 },
    ],
  });
});

it("does not allow a menu reader to change tenant placements", async () => {
  showMenuSettings(false);
  expect(await screen.findByText("Projects / Inbox")).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Save layout" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("combobox", { name: "Destination for Mail" }),
  ).not.toBeInTheDocument();
});

it("submits a settings draft from the Runtime route", async () => {
  show();
  expect(
    screen.queryByRole("combobox", { name: "Configuration scope" }),
  ).not.toBeInTheDocument();
  const user = userEvent.setup();
  const brandingTab = await screen.findByRole("tab", { name: "Branding" });
  await user.click(brandingTab);
  expect(brandingTab).toHaveAttribute("aria-selected", "true");
  await chooseOption(
    user,
    await screen.findByRole("combobox", { name: "Product name · Operation" }),
    "Set value",
  );
  expect(
    screen.queryByRole("combobox", { name: "Brand logo · Operation" }),
  ).not.toBeInTheDocument();
  await user.clear(screen.getByRole("textbox", { name: "Product name" }));
  await user.type(
    screen.getByRole("textbox", { name: "Product name" }),
    "Updated brand",
  );
  await user.click(screen.getByRole("tab", { selected: false }));
  expect(screen.queryByRole("textbox", { name: "Product name" })).toBeNull();
  await user.click(brandingTab);
  expect(screen.getByRole("textbox", { name: "Product name" })).toHaveValue(
    "Updated brand",
  );
  await user.type(
    screen.getByRole("textbox", { name: "Change reason" }),
    "Update organization branding",
  );
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  await waitFor(() =>
    expect(mocks.execute.mock.calls[0]?.slice(0, 3)).toEqual([
      "settings.draft.create",
      "1.0.0",
      {
        target: { kind: "workspace", id: 0 },
        baseRevision: 0,
        reason: "Update organization branding",
        changes: [
          { key: "branding.name", operation: "set", value: '"Updated brand"' },
        ],
      },
    ]),
  );
  expect(screen.getByRole("status")).toHaveTextContent("Changes saved");
});

it("distinguishes invalid setting JSON from a short change reason", async () => {
  mocks.workspace.mockResolvedValue({
    ...workspace,
    definitions: [{ key: "temporary.allowedMinutes" }],
    entries: [
      {
        key: "temporary.allowedMinutes",
        value: "[30,60]",
        overridden: true,
        configured: true,
      },
    ],
  });
  show();
  const user = userEvent.setup();
  const durations = await screen.findByRole("textbox", {
    name: "Allowed durations (minutes)",
  });
  const reason = screen.getByRole("textbox", { name: "Change reason" });
  const save = screen.getByRole("button", { name: "Save draft" });
  await user.clear(durations);
  await user.type(durations, "private-value");
  await user.type(reason, "Update durations");
  await user.click(save);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Allowed durations (minutes) must use the JSON format.",
  );
  expect(screen.getByRole("alert")).not.toHaveTextContent("private-value");
  expect(mocks.execute).not.toHaveBeenCalled();

  await user.clear(durations);
  await user.type(durations, "[[45]");
  await user.clear(reason);
  await user.type(reason, "  ok  ");
  await user.click(save);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Change reason must contain at least 5 characters.",
  );
  expect(mocks.execute).not.toHaveBeenCalled();
});

it("opens the only authorized tab and binds the dictionary list through Runtime", async () => {
  mocks.permissions = ["dictionary.list.read"];
  show("/settings?tab=config");
  expect(await screen.findByRole("button", { name: /Priority/ })).toBeVisible();
  expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
  expect(mocks.read).toHaveBeenCalledWith(
    "dictionary.list.read",
    { targetKind: "workspace", targetId: 0 },
    expect.anything(),
    "1.0.0",
  );
});

it("shows an access denial when neither settings tab is authorized", async () => {
  mocks.permissions = [];
  show("/settings?tab=fields");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "You do not have access",
  );
  expect(mocks.read).not.toHaveBeenCalledWith(
    "dictionary.list.read",
    expect.anything(),
    expect.anything(),
    expect.anything(),
  );
});

it("renders workspace settings in preview with write controls disabled", async () => {
  mocks.permissions.push("settings.draft.publish", "settings.export.read");
  show("/settings", true);
  await userEvent
    .setup()
    .click(await screen.findByRole("tab", { name: "Branding" }));
  expect(
    await screen.findByRole("combobox", { name: "Product name · Operation" }),
  ).toBeDisabled();
  expect(
    screen.queryByRole("button", { name: "Save draft" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Export" }),
  ).not.toBeInTheDocument();
  expect(mocks.execute).not.toHaveBeenCalled();
});

it("saves personal preferences and reapplies the theme without management permissions", async () => {
  mocks.permissions = [];
  show("/preferences");
  expect(
    await screen.findByRole("heading", { name: "Personal preferences" }),
  ).toBeVisible();
  await waitFor(() =>
    expect(screen.getByLabelText("Applied theme")).toHaveTextContent("light"),
  );
  const user = userEvent.setup();
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Theme · Operation" }),
    "Set value",
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Theme" }),
    "Dark",
  );
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() =>
    expect(screen.getByLabelText("Applied theme")).toHaveTextContent("dark"),
  );
  expect(mocks.execute.mock.calls[0].slice(0, 3)).toEqual([
    "settings.preferences.update",
    "1.0.0",
    { changes: [{ key: "display.theme", operation: "set", value: '"dark"' }] },
  ]);
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Theme · Operation" }),
    "Use system default",
  );
  await user.click(screen.getByRole("button", { name: "Save" }));
  await waitFor(() =>
    expect(screen.getByLabelText("Applied theme")).toHaveTextContent("light"),
  );
  expect(mocks.execute.mock.calls[1].slice(0, 3)).toEqual([
    "settings.preferences.update",
    "1.0.0",
    { changes: [{ key: "display.theme", operation: "reset", value: "" }] },
  ]);
});

it("previews a dictionary import and submits a draft from the Runtime table", async () => {
  mocks.permissions = [
    "dictionary.list.read",
    "dictionary.detail.read",
    "dictionary.import.draft",
  ];
  mocks.importPreview.mockResolvedValue({
    status: 200,
    data: {
      document: {
        definition: priority,
        items: [{ code: "urgent", labelEn: "Urgent" }],
      },
      errors: [],
      added: 1,
      updated: 0,
    },
  });
  show("/settings?tab=fields");
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: /Priority/ }));
  await user.click(await screen.findByRole("button", { name: "Import" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Import" }));
  const csv = "code,labelEn\nurgent,Urgent";
  const file = new File([csv], "priority.csv", { type: "text/csv" });
  Object.defineProperty(file, "text", { value: async () => csv });
  await user.upload(await dialog.findByLabelText("File name"), file);
  expect(
    dialog.getByRole("button", { name: "Save import draft" }),
  ).toBeDisabled();
  await user.click(
    dialog.getByRole("button", { name: "Validate and preview" }),
  );
  expect(await dialog.findByText("Urgent")).toBeVisible();
  expect(mocks.importPreview).toHaveBeenCalledWith(41, {
    format: "csv",
    content: csv,
  });
  expect(mocks.importDraft).not.toHaveBeenCalled();
  await user.type(
    dialog.getByLabelText("Change reason"),
    "Add urgent priority",
  );
  await user.click(dialog.getByRole("button", { name: "Save import draft" }));
  await waitFor(() =>
    expect(mocks.importDraft).toHaveBeenCalledWith(41, {
      format: "csv",
      content: csv,
      reason: "Add urgent priority",
      baseRevision: 1,
    }),
  );
});

it("submits a sensitive release with a proof that stays inside the current action", async () => {
  mocks.permissions.push("settings.draft.publish");
  mocks.workspace.mockResolvedValue({
    ...workspace,
    drafts: [
      {
        id: 27,
        reason: "Change password policy",
        baseRevision: 0,
        sensitive: true,
        createdAt: "2026-10-29T00:00:00Z",
        changes: [],
      },
    ],
  });
  show();
  const user = userEvent.setup();
  await user.click(await screen.findByRole("button", { name: "Publish" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Publish" }));
  await user.type(dialog.getByLabelText("Current password"), "correct-horse");
  await user.click(dialog.getByRole("button", { name: "Publish" }));
  await waitFor(() =>
    expect(mocks.execute.mock.calls.map((call) => call.slice(0, 3))).toEqual([
      [
        "settings.password.verify",
        "1.0.0",
        {
          password: "correct-horse",
          operation: "settings.publish",
          resourceId: 27,
          revision: 0,
        },
      ],
      [
        "settings.draft.publish",
        "1.0.0",
        { id: 27, baseRevision: 0, proof: "private-proof" },
      ],
    ]),
  );
  await waitFor(() =>
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
  );
  expect(screen.queryByText("private-proof")).not.toBeInTheDocument();
});
