import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { runtimeDeploymentCandidates } from "@/api/generated/runtime";
import { changeLanguage, i18n } from "@/i18n";
import { InstallationsPage } from "./installations";

const api = vi.hoisted(() => ({ read: vi.fn(), execute: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({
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

it("hides platform core applications from application management", async () => {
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
      },
    ],
    applications: [
      {
        applicationId: "system-settings",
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
    await screen.findByRole("heading", { name: "Business applications" }),
  ).toBeVisible();
  expect(
    screen.queryByRole("heading", { name: "Core applications" }),
  ).toBeNull();
  expect(screen.queryByRole("cell", { name: "System settings" })).toBeNull();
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
    expect(screen.getByText("Business applications")).toBeVisible();
    expect(
      screen.getByRole("cell", { name: installed ? "2.0.1" : "—" }),
    ).toBeVisible();
    expect(screen.queryByText(/2\.0\.[02]/)).toBeNull();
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
      { applicationId: "projects", pluginId, enabled: true, revision: 1 },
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
