import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, within, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { runtimeDeploymentCandidates } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import { InstallationsPage } from "./installations";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  execute: vi.fn(),
  workspace: vi.fn(),
  draft: vi.fn(),
}));
vi.mock("@/lib/capabilities", () => ({
  settingsWorkspace: api.workspace,
  settingsDraft: api.draft,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
const auth = vi.hoisted(() => ({ permissions: [] as string[] }));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: auth.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  governanceKey: "governance",
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

const pluginId = "com.horizon.projects";
const installation = {
  pluginId,
  version: "2.0.1",
  status: "enabled",
  revision: 3,
  digest: "current",
  previousVersion: "2.0.0",
  versionPolicy: "fixed",
};
const candidates = ["2.0.0", "2.0.1", "2.0.2"].map((version) => ({
  pluginId,
  version,
  digest: version,
  applications: ["projects"],
  dependencies: [],
  dependencyVersions: [],
  base: false,
  labelKeys: { projects: "projects:heading" },
}));

// Permission points are capabilities: reading the installation catalog,
// designing definitions and each lifecycle command are granted separately.
const readApplications = "application.runtime.installation.list";
const designApplications = [
  "application.runtime.definition.create",
  "application.runtime.definition.propose",
];
const manageApplications = [
  "application.runtime.installation.install",
  "application.runtime.installation.check",
  "application.runtime.installation.enable",
  "application.runtime.installation.disable",
  "application.runtime.installation.upgrade",
  "application.runtime.installation.setVersionPolicy",
  "application.runtime.installation.rollback",
  "application.runtime.installation.uninstall",
  "application.runtime.application.enable",
  "application.runtime.application.disable",
];

beforeEach(async () => {
  vi.resetAllMocks();
  auth.permissions = [
    readApplications,
    ...designApplications,
    ...manageApplications,
  ];
  await changeLanguage("en", false);
});

it.each([
  ["en", "WeCom"],
  ["zh-CN", "企业微信"],
] as const)(
  "lists the independent WeCom package in %s",
  async (locale, label) => {
    await changeLanguage(locale, false);
    api.read.mockResolvedValue({
      candidates: runtimeDeploymentCandidates.filter(
        (candidate) => candidate.pluginId === "builtin:wecom",
      ),
      items: [],
      applications: [],
    });
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter>
            <InstallationsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </I18nextProvider>,
    );
    expect(await screen.findByRole("cell", { name: label })).toBeVisible();
  },
);

it("lists managed applications without tenant lifecycle or design commands", async () => {
  api.read.mockResolvedValue({
    candidates: [
      {
        pluginId: "builtin:system-settings",
        version: "1.0.3",
        digest: "settings",
        applications: ["system-settings"],
        dependencies: [],
        dependencyVersions: [],
        base: true,
        labelKeys: { "system-settings": "governance:settings" },
      },
    ],
    items: [
      {
        pluginId: "builtin:system-settings",
        version: "1.0.3",
        status: "enabled",
        revision: 2,
        digest: "settings",
        previousVersion: "",
        versionPolicy: "latest",
      },
    ],
    applications: [
      {
        applicationId: "system-settings",
        tenantCreated: false,
        configurable: false,
        labelEn: "",
        labelZhCN: "",
        pluginId: "builtin:system-settings",
        enabled: true,
        revision: 2,
      },
    ],
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(
    await screen.findByRole("heading", { name: "All applications" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("heading", { name: "Core applications" }),
  ).toBeNull();
  expect(screen.getByRole("cell", { name: "System settings" })).toBeVisible();
  expect(
    screen.getByText("Platform upgrades · Cannot uninstall"),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: "Design" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
  expect(screen.getByRole("button", { name: "New application" })).toBeVisible();
});

it("shows the design action to accounts without lifecycle management", async () => {
  auth.permissions = [readApplications, ...designApplications];
  api.read.mockResolvedValue({
    candidates,
    items: [],
    applications: [],
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(await screen.findByRole("link", { name: "Design" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
});

it.each([
  ["Install", "install", "2.0.2"],
  ["Upgrade to latest", "upgrade", "2.0.2"],
  ["Return to previous version", "rollback", "2.0.0"],
  ["Check compatibility", "check", "2.0.2"],
  ["Install", "install", "2.0.2", "uninstalled"],
])(
  "shows one plugin row and submits %s for the intended version",
  async (label, action, version, status?: string) => {
    const installed = action !== "install";
    api.read.mockImplementation(async (name: string) =>
      name === "application.runtime.installation.list"
        ? {
            candidates,
            items: status
              ? [{ ...installation, status }]
              : installed
                ? [installation]
                : [],
            applications: installed
              ? [
                  {
                    applicationId: "projects",
                    tenantCreated: false,
                    configurable: false,
                    labelEn: "",
                    labelZhCN: "",
                    pluginId,
                    enabled: true,
                    revision: 1,
                  },
                ]
              : [],
          }
        : { compatible: true, issues: [], candidate: candidates[0] },
    );
    api.execute.mockResolvedValue({ status: "succeeded" });
    const user = userEvent.setup();
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter>
            <InstallationsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </I18nextProvider>,
    );

    const cells = await screen.findAllByRole("cell", { name: "Projects" });
    expect(cells).toHaveLength(1);
    expect(screen.getByText("All applications")).toBeVisible();
    expect(
      screen.getByRole("cell", { name: installed ? "2.0.1" : "—" }),
    ).toBeVisible();
    expect(
      screen.getByRole("columnheader", { name: "Latest deployed" }),
    ).toBeVisible();
    expect(screen.getByRole("cell", { name: "2.0.2" })).toBeVisible();
    expect(screen.queryByText("2.0.0")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.getByRole("link", { name: "Design" })).toBeVisible();
    const menu = await screen.findByRole("menu");
    expect(menu).not.toHaveTextContent(/2\.0\./);
    if (installed) {
      expect(
        within(menu).getAllByRole("menuitem", { name: "Disable" }),
      ).toHaveLength(1);
      expect(
        within(menu).getAllByRole("menuitem", { name: "Projects: Disable" }),
      ).toHaveLength(1);
    }
    await user.click(within(menu).getByRole("menuitem", { name: label }));
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByText(`Target version: ${version}`),
    ).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: "Confirm" }));

    if (action === "check") {
      expect(api.read).toHaveBeenCalledWith(
        "application.runtime.installation.check",
        { pluginId, version },
      );
      expect(await within(dialog).findByText("Compatible")).toBeVisible();
    } else {
      expect(api.execute).toHaveBeenCalledWith(
        `application.runtime.installation.${action}`,
        "1.0.0",
        { pluginId, version, ...(installed || status ? { revision: 3 } : {}) },
        expect.any(String),
        expect.any(String),
      );
    }
  },
);

it("offers only the lifecycle commands the account holds", async () => {
  auth.permissions = [
    readApplications,
    "application.runtime.installation.upgrade",
    "application.runtime.application.disable",
  ];
  api.read.mockResolvedValue({
    candidates,
    items: [installation],
    applications: [
      {
        applicationId: "projects",
        tenantCreated: false,
        configurable: false,
        labelEn: "",
        labelZhCN: "",
        pluginId,
        enabled: true,
        revision: 1,
      },
    ],
  });
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  const menu = await screen.findByRole("menu");
  expect(
    within(menu).getByRole("menuitem", { name: "Upgrade to latest" }),
  ).toBeVisible();
  expect(
    within(menu).getByRole("menuitem", { name: "Projects: Disable" }),
  ).toBeVisible();
  // Install, compatibility check, rollback, installation state changes and
  // the design entry stay hidden without their own grants.
  expect(within(menu).getAllByRole("menuitem")).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "New application" })).toBeNull();
});

it.each([
  ["fixed", "latest", "Follow the latest version", "2.0.2"],
  ["latest", "fixed", "Pin current version", "2.0.1"],
])(
  "changes a shared package from %s to %s with a single revision-bound request",
  async (current, next, action, target) => {
    const policy = "application.runtime.installation.setVersionPolicy";
    auth.permissions = [readApplications, policy];
    if (next === "latest")
      auth.permissions.push("application.runtime.installation.upgrade");
    const shared = candidates.map((c) => ({
      ...c,
      applications: ["projects", "system-settings"],
      labelKeys: { ...c.labelKeys, "system-settings": "governance:settings" },
    }));
    const catalog = (versionPolicy: string) => ({
      candidates: shared,
      items: [{ ...installation, versionPolicy }],
      applications: [],
    });
    api.read
      .mockResolvedValueOnce(catalog(current))
      .mockResolvedValue(catalog(next));
    api.execute.mockResolvedValue({ status: "succeeded" });
    const user = userEvent.setup();
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter>
            <InstallationsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </I18nextProvider>,
    );
    await user.click(
      (await screen.findAllByRole("button", { name: "Actions" }))[0],
    );
    await user.click(await screen.findByRole("menuitem", { name: action }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByText("Projects · System settings")).toBeVisible();
    expect(dialog.getByText(`Target version: ${target}`)).toBeVisible();
    expect(api.execute).not.toHaveBeenCalled();
    await user.click(dialog.getByRole("button", { name: "Confirm" }));
    expect(api.execute).toHaveBeenCalledTimes(1);
    expect(api.execute).toHaveBeenCalledWith(
      policy,
      "1.0.0",
      { pluginId, revision: 3, versionPolicy: next },
      expect.any(String),
      expect.any(String),
    );
    expect(
      await screen.findAllByText(
        next === "latest" ? "Follow latest" : "Fixed version",
      ),
    ).toHaveLength(2);
  },
);

it("requires an upgrade grant to turn on automatic upgrades", async () => {
  auth.permissions = [
    readApplications,
    "application.runtime.installation.setVersionPolicy",
  ];
  api.read.mockResolvedValue({
    candidates,
    items: [installation],
    applications: [],
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(await screen.findByText("Fixed version")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
});

it("shows the blocked update reason and the active local definition in Chinese", async () => {
  await changeLanguage("zh-CN", false);
  auth.permissions = [readApplications];
  api.read.mockResolvedValue({
    candidates,
    items: [
      {
        ...installation,
        versionPolicy: "latest",
        autoUpgradeError: "pending_proposal",
        developmentDigest: "12345678c0de",
      },
    ],
    applications: [],
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(await screen.findByText("自动跟随最新版")).toBeVisible();
  expect(screen.getByText("本地开发版 · 12345678")).toBeVisible();
  expect(
    screen.getByText("自动更新受阻。请先在应用设计中处理待审核的草稿。"),
  ).toBeVisible();
  expect(screen.queryByText("有可用更新")).toBeNull();
  expect(screen.queryByText("已是最新版")).toBeNull();
  expect(screen.queryByRole("button", { name: "操作" })).toBeNull();
});

it("hides version changes when on the latest version and the previous version is unavailable", async () => {
  api.read.mockResolvedValue({
    candidates,
    items: [{ ...installation, version: "2.0.2", previousVersion: "1.0.0" }],
    applications: [],
  });
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  const menu = await screen.findByRole("menu");
  expect(
    within(menu).getByRole("menuitem", { name: "Check compatibility" }),
  ).toBeVisible();
  expect(
    within(menu).queryByRole("menuitem", { name: "Upgrade to latest" }),
  ).toBeNull();
  expect(
    within(menu).queryByRole("menuitem", {
      name: "Return to previous version",
    }),
  ).toBeNull();
});

it.each([
  ["en", "Application Secret", "Configure", "Change reason", "Save draft"],
  ["zh-CN", "应用 Secret", "配置", "变更原因", "保存草稿"],
] as const)(
  "opens WeCom settings and leaves stored credentials masked in %s",
  async (locale, label, configure, reason, save) => {
    const user = userEvent.setup();
    await changeLanguage(locale, false);
    auth.permissions = [
      readApplications,
      "settings.workspace.read",
      "settings.draft.create",
    ];
    const pluginId = "builtin:wecom";
    const candidate = runtimeDeploymentCandidates.find(
      (c) => c.pluginId === pluginId,
    )!;
    const applicationId = "wecom";
    api.read.mockResolvedValue({
      candidates: [candidate],
      items: [
        {
          ...installation,
          pluginId,
          version: candidate.version,
          digest: candidate.digest,
        },
      ],
      applications: [
        {
          applicationId,
          pluginId,
          revision: 1,
          enabled: true,
          tenantCreated: false,
          configurable: true,
          labelEn: "",
          labelZhCN: "",
        },
      ],
    });
    const target = { kind: "workspace", id: 0 };
    const key = "wecom.secret";
    api.workspace.mockResolvedValue({
      status: 200,
      data: {
        target,
        revision: 1,
        definitions: [
          {
            key,
            group: "wecom",
            kind: "secret",
            defaultValue: '""',
            secret: true,
            sensitive: true,
            choices: [],
            scopes: ["workspace"],
          },
        ],
        entries: [{ key, value: "", configured: true, overridden: true }],
        drafts: [],
        history: [],
      },
    });
    api.draft.mockResolvedValue({ status: 200 });
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter>
            <InstallationsPage />
          </MemoryRouter>
        </QueryClientProvider>
      </I18nextProvider>,
    );
    await user.click(await screen.findByRole("button", { name: configure }));
    const field = await screen.findByLabelText(label);
    expect(field).toHaveAttribute("type", "password");
    expect(field).toHaveValue("");
    expect(api.workspace).toHaveBeenCalledWith({
      targetKind: "workspace",
      targetId: 0,
      applicationId,
    });
    await user.type(field, "replacement");
    await user.type(screen.getByLabelText(reason), "Update credentials");
    await user.click(screen.getByRole("button", { name: save }));
    await waitFor(() =>
      expect(api.draft).toHaveBeenCalledWith({
        applicationId,
        target,
        baseRevision: 1,
        reason: "Update credentials",
        changes: [{ key, operation: "set", value: '"replacement"' }],
      }),
    );
  },
);

it("opens plugin settings on a managed application and scopes the draft to its owner", async () => {
  const user = userEvent.setup();
  auth.permissions = [
    readApplications,
    "settings.workspace.read",
    "settings.draft.create",
    ...manageApplications,
  ];
  const pluginId = "builtin:mail";
  api.read.mockResolvedValue({
    candidates: [
      {
        ...candidates[1],
        pluginId,
        base: true,
        applications: ["mail"],
        labelKeys: { mail: "mail:heading" },
      },
    ],
    items: [{ ...installation, pluginId }],
    applications: [
      {
        applicationId: "mail",
        pluginId,
        revision: 1,
        enabled: true,
        tenantCreated: false,
        configurable: true,
        labelEn: "",
        labelZhCN: "",
      },
    ],
  });
  const target = { kind: "workspace", id: 0 };
  const key = "mail.syncBatch";
  api.workspace.mockResolvedValue({
    status: 200,
    data: {
      target,
      revision: 9,
      definitions: [
        {
          key,
          group: "mail",
          kind: "integer",
          min: 1,
          max: 100,
          defaultValue: "20",
          secret: false,
          sensitive: false,
          choices: [],
          scopes: ["workspace"],
        },
      ],
      entries: [{ key, value: "12", overridden: true }],
      drafts: [],
      history: [],
    },
  });
  api.draft.mockResolvedValue({ status: 200 });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  await user.click(await screen.findByRole("button", { name: "Configure" }));
  const field = await screen.findByRole("spinbutton", {
    name: "Messages per sync batch",
  });
  expect(api.workspace).toHaveBeenCalledWith({
    targetKind: "workspace",
    targetId: 0,
    applicationId: "mail",
  });
  expect(field).toHaveValue(12);
  expect(
    screen.getByText(/Local override · Allowed range 1–100/),
  ).toBeVisible();
  expect(field).toHaveAttribute("max", "100");
  await user.clear(field);
  await user.type(field, "15");
  await user.type(screen.getByLabelText("Change reason"), "Change batch size");
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  await waitFor(() =>
    expect(api.draft).toHaveBeenCalledWith({
      applicationId: "mail",
      target,
      baseRevision: 9,
      reason: "Change batch size",
      changes: [{ key, operation: "set", value: "15" }],
    }),
  );
});

it("lists every application in a shared package and tenant-created applications without granting settings access", async () => {
  auth.permissions = [readApplications];
  const state = {
    pluginId,
    revision: 1,
    enabled: true,
    configurable: true,
    tenantCreated: false,
    labelEn: "",
    labelZhCN: "",
  };
  const host = "builtin:runtime-host";
  api.read.mockResolvedValue({
    candidates: candidates.map((c) => ({
      ...c,
      applications: ["projects", "system-settings"],
      labelKeys: { ...c.labelKeys, "system-settings": "governance:settings" },
    })),
    items: [installation, { ...installation, pluginId: host }],
    applications: [
      { ...state, applicationId: "projects" },
      { ...state, applicationId: "system-settings" },
      {
        ...state,
        applicationId: "custom",
        pluginId: host,
        tenantCreated: true,
        labelEn: "Team directory",
        labelZhCN: "团队目录",
        configurable: false,
      },
    ],
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <InstallationsPage />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(await screen.findByText("Team directory")).toBeVisible();
  expect(screen.getByText("System settings")).toBeVisible();
  expect(screen.getAllByText("Access restricted")).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "Configure" })).toBeNull();
  expect(api.workspace).not.toHaveBeenCalled();
});
