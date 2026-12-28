import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { readFileSync } from "node:fs";
import { beforeEach, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import { ApiError } from "@/api/client/request";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { i18n, changeLanguage } from "@/i18n";
import { DynamicApplicationRoute } from "../route";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";

const api = vi.hoisted(() => ({
  application: vi.fn(),
  read: vi.fn(),
  execute: vi.fn(),
  previewRole: vi.fn(),
  missingPermissions: new Set<string>(),
}));

vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: api.application,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
  previewIdentityRole: api.previewRole,
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },

    permissions: [
      "identity.accounts.admin.read",
      "identity.accounts.read",
      "identity.departmentMembership.add",
      "identity.departmentMembership.remove",
      "identity.account.create",
      "identity.account.update",
      "identity.account.delete",
      "identity.organizations.read",
      "identity.organization.update",
      "identity.departments.read",
      "identity.roles.read",
      "identity.role.create",
      "identity.role.preview",
      "identity.roleGrant.create",
      "identity.role.update",
      "identity.role.delete",
      "access:manage",
    ].filter((permission) => !api.missingPermissions.has(permission)),
  }),
}));

vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

const applications = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];

const organization = {
  id: 8,
  name: "Acme",
  code: "ACME",
  kind: "enterprise",
  parentId: 0,
  status: "active",
  createdAt: "2026-01-01T00:00:00Z",
};
const company = {
  ...organization,
  id: 9,
  name: "Acme Labs",
  kind: "company",
  parentId: 8,
};
const department = {
  id: 3,
  name: "Platform",
  code: "PLAT",
  organizationId: 9,
  parentId: 0,
  manager: "Alice",
  status: "active",
  createdAt: "2026-01-01T00:00:00Z",
};
const role = {
  id: 4,
  name: "Administrator",
  code: "ADMIN",
  description: "Full access",
  status: "active",
  memberCount: 2,
  grants: [],
  createdAt: "2026-01-01T00:00:00Z",
};
const adminOrganization = {
  id: organization.id,
  name: organization.name,
  code: organization.code,
  kind: organization.kind,
  status: organization.status,
};
const adminCompany = {
  ...adminOrganization,
  id: company.id,
  name: company.name,
  kind: company.kind,
};
const adminDepartment = {
  id: department.id,
  name: department.name,
  code: department.code,
  organizationId: department.organizationId,
  parentId: department.parentId,
  manager: department.manager,
  status: department.status,
  description: "",
};
const departmentOrganization = {
  id: organization.id,
  name: organization.name,
  kind: organization.kind,
};
const departmentCompany = {
  ...departmentOrganization,
  id: company.id,
  name: company.name,
  kind: company.kind,
};

const accountDepartment = {
  id: adminDepartment.id,
  name: adminDepartment.name,
  code: adminDepartment.code,
  organizationId: adminDepartment.organizationId,
  parentId: adminDepartment.parentId,
  manager: adminDepartment.manager,
  status: adminDepartment.status,
};

const adminRole = {
  id: role.id,
  name: role.name,
  code: role.code,
  status: role.status,
  grants: role.grants,
};

const account = {
  id: 1,
  username: "alice",
  fullName: "Alice Chen",
  email: "alice@example.test",
  status: "active",
  createdAt: "2026-01-01T00:00:00Z",
  organizationId: 9,
  memberships: [
    {
      organizationId: 9,
      departmentId: 3,
      departmentName: "Platform",
      roleIds: [4],
      overrides: [],
    },
  ],
  isAdmin: false,
};

function mount(
  path: string,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[path]}>
          <DynamicApplicationRoute />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

beforeEach(async () => {
  vi.clearAllMocks();
  api.missingPermissions.clear();
  await changeLanguage("en", false);
  api.execute.mockResolvedValue({ status: "succeeded" });
  api.read.mockImplementation(
    async (name: string, input: Record<string, unknown>) => {
      if (name === "navigation.menu.read")
        return runtimeNavigationFixture(applications);
      if (name === "identity.accounts.admin.read")
        return {
          items: [account],
          organizations: [
            adminOrganization,
            adminCompany,
            { ...adminCompany, id: 10, name: "Other company" },
          ],
          departments: [accountDepartment],
          roles: [adminRole],
          catalog: [],
          total: 1,
        };
      if (name === "identity.organizations.read")
        return {
          items: [{ ...company, parentId: 0, description: "" }],
          total: 1,
        };
      if (name === "identity.departments.read")
        return {
          items: [adminDepartment],
          organizations: [departmentOrganization, departmentCompany],
          accounts: [
            {
              id: account.id,
              fullName: account.fullName,
              username: account.username,
              memberships: [],
            },
          ],
          total: 1,
        };
      if (name === "identity.roles.read")
        return {
          items: [
            {
              id: role.id,
              name: role.name,
              code: role.code,
              description: role.description,
              status: role.status,
              memberCount: role.memberCount,
              grants: role.grants,
            },
          ],
          catalog: [
            {
              code: "identity.account.read",
              application: "identity",
              applicationLabelKey: "admin:permissions.apps.identity",
              module: "account",
              action: "read",
              title: "Read accounts",
              description: "",
              temporaryEligible: true,
              scopeConfigurable: true,
            },
          ],
          total: 1,
        };
      if (name === "application.runtime.data.read") {
        const providerId = String(input.providerId);
        if (providerId === "protocol.organization.options")
          return { items: [organization, company], total: 2 };
        if (providerId === "protocol.department.options")
          return {
            items: [department],
            organizations: [departmentOrganization, departmentCompany],
            total: 1,
          };
        if (providerId === "protocol.role.options")
          return {
            items: [
              {
                id: role.id,
                name: role.name,
                code: role.code,
                description: role.description,
                status: role.status,
                memberCount: role.memberCount,
                grants: role.grants,
              },
            ],
            catalog: [],
            total: 1,
          };
      }
      return { items: [] };
    },
  );
});

it("renders the account console from the deployed V3 definition", async () => {
  const fixture = applications.find((item) => item.id === "accounts");
  api.application.mockResolvedValue(fixture);
  mount("/accounts");
  expect(await screen.findByText("Alice Chen")).toBeInTheDocument();
  expect(screen.getByRole("combobox", { name: "Status" })).toHaveTextContent(
    "All statuses",
  );
  expect(
    screen.getByRole("button", { name: /Create account/i }),
  ).toBeInTheDocument();
  expect(
    screen.queryByText("Platform · Administrator"),
  ).not.toBeInTheDocument();
});

it("opens role assignment from the signed-in account's row menu", async () => {
  const user = userEvent.setup();
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "accounts"),
  );
  mount("/accounts");
  const table = within(await screen.findByRole("table"));
  await user.click(await table.findByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Assign role" }),
  );
  expect(
    await screen.findByRole("dialog", { name: "Assign role" }),
  ).toBeVisible();
});

it("retains the pinned account deletion and key across a network retry", async () => {
  const user = userEvent.setup();
  const definition = applications.find((item) => item.id === "accounts")!;
  api.application.mockResolvedValue(definition);
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation(async (name, input) => {
    const result = await read(name, input);
    return name === "identity.accounts.admin.read"
      ? { ...result, items: [{ ...account, id: 8 }] }
      : result;
  });
  api.execute.mockRejectedValueOnce(new ApiError("request_network_failure", 0));
  mount("/accounts");
  async function remove() {
    await user.click(await screen.findByRole("button", { name: "Actions" }));
    await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
  }
  await remove();
  expect(await screen.findByRole("alert")).toBeVisible();
  await user.keyboard("{Escape}");
  await remove();
  expect(
    await screen.findByText(i18n.t("admin:feedback.deleted")),
  ).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(2);
  expect(api.execute.mock.calls[1]).toEqual(api.execute.mock.calls[0]);
  expect(api.execute).toHaveBeenCalledWith(
    "identity.account.delete",
    "1.0.0",
    { id: 8 },
    expect.any(String),
    expect.any(String),
    expect.objectContaining({
      applicationId: "accounts",
      pageId: definition.protocol!.pages[0].id,
      applicationVersion: definition.applicationVersion,
    }),
  );
});

it("assigns a second role from the account row and refreshes the role column", async () => {
  const user = userEvent.setup();
  const member = { ...account, id: 8, roleIds: [4] };
  const extra = { ...adminRole, id: 5, name: "Reviewer" };
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation((name, input) =>
    name === "identity.accounts.admin.read"
      ? Promise.resolve({
          // Each server read returns an independent snapshot. Mutating the
          // fixture below must not also change the cached response.
          items: [structuredClone(member)],
          roles: [adminRole, extra],
          departments: [],
          organizations: [],
          total: 1,
        })
      : read(name, input),
  );
  api.execute.mockImplementationOnce(async () => {
    member.roleIds = [4, 5];
    return { status: "succeeded" };
  });
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "accounts"),
  );
  mount("/accounts");
  const table = within(await screen.findByRole("table"));
  expect(await table.findByText(adminRole.name)).toBeVisible();
  await user.click(await table.findByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Assign role" }),
  );
  const dialog = within(
    await screen.findByRole("dialog", { name: "Assign role" }),
  );
  await user.click(dialog.getByRole("combobox"));
  await user.click(await screen.findByRole("option", { name: "Reviewer" }));
  const duration = dialog.getByLabelText("Validity in minutes");
  await user.clear(duration);
  await user.type(duration, "30");
  await user.type(
    dialog.getByLabelText("Change reason"),
    "Review project access",
  );
  await user.click(dialog.getByRole("button", { name: "Assign role" }));
  await waitFor(() =>
    expect(api.execute).toHaveBeenCalledWith(
      "identity.roleGrant.create",
      "1.0.0",
      { accountId: 8, roleId: 5, minutes: 30, reason: "Review project access" },
      expect.any(String),
      expect.any(String),
      expect.anything(),
    ),
  );
  expect(await table.findByText(extra.name)).toBeVisible();
  expect(table.getByText(adminRole.name)).toBeVisible();
  expect(
    api.read.mock.calls.filter(
      ([name]) => name === "identity.accounts.admin.read",
    ),
  ).toHaveLength(2);
});

it("hides the role assignment control when the operator lacks its permission", async () => {
  const user = userEvent.setup();
  api.missingPermissions.add("identity.roleGrant.create");
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "accounts"),
  );
  mount("/accounts");
  const table = within(await screen.findByRole("table"));
  await user.click(await table.findByRole("button", { name: "Actions" }));
  expect(
    screen.queryByRole("menuitem", { name: "Assign role" }),
  ).not.toBeInTheDocument();
});

it.each([
  ["accounts", "/accounts", "Departments", "Remove Platform", "remove"],
  [
    "organizations",
    "/organizations?tab=departments",
    "Department members",
    "Add Alice Chen",
    "add",
  ],
] as const)(
  "manages department assignments through the %s row action",
  async (application, path, action, button, operation) => {
    const user = userEvent.setup();
    api.application.mockResolvedValue(
      applications.find((item) => item.id === application),
    );
    mount(path);
    const table = within(await screen.findByRole("table"));
    await user.click(await table.findByRole("button", { name: "Actions" }));
    await user.click(await screen.findByRole("menuitem", { name: action }));
    const dialog = within(await screen.findByRole("dialog", { name: action }));
    await user.click(dialog.getByRole("button", { name: button }));
    if (operation === "remove")
      await user.click(dialog.getByRole("button", { name: "Confirm removal" }));
    await waitFor(() =>
      expect(api.execute).toHaveBeenCalledWith(
        `identity.departmentMembership.${operation}`,
        "1.0.0",
        { accountId: account.id, departmentId: department.id },
        expect.any(String),
        expect.any(String),
        expect.anything(),
      ),
    );
    const directory =
      application === "accounts"
        ? "identity.accounts.admin.read"
        : "identity.departments.read";
    await waitFor(() =>
      expect(
        api.read.mock.calls.filter(([name]) => name === directory).length,
      ).toBeGreaterThan(1),
    );
  },
);

it("creates an account without assigning a department or role", async () => {
  const user = userEvent.setup();
  const fixture = applications.find((item) => item.id === "accounts");
  api.application.mockResolvedValue(fixture);
  mount("/accounts");
  await user.click(
    await screen.findByRole("button", { name: /Create account/i }),
  );
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
  expect(screen.getByLabelText("Full name")).toBeInTheDocument();
  expect(screen.queryByLabelText("Company")).not.toBeInTheDocument();
  expect(screen.queryByLabelText("Department")).not.toBeInTheDocument();
  await user.type(screen.getByLabelText("Account"), "bob");
  await user.type(screen.getByLabelText("Full name"), "Bob Chen");
  await user.type(
    screen.getByLabelText("Initial password"),
    "safe-password-123",
  );
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute).toHaveBeenCalledWith(
    "identity.account.create",
    "1.0.0",
    {
      username: "bob",
      fullName: "Bob Chen",
      email: "",
      initialStatus: "active",
      password: "safe-password-123",
    },
    expect.any(String),
    expect.any(String),
    expect.anything(),
  );
});

it("shows a failed schema form submission in an error dialog", async () => {
  const user = userEvent.setup();
  api.execute.mockResolvedValue({ status: "failed", errorCode: "conflict" });
  const fixture = applications.find((item) => item.id === "accounts");
  api.application.mockResolvedValue(fixture);
  mount("/accounts");
  await user.click(
    await screen.findByRole("button", { name: /Create account/i }),
  );
  await user.type(await screen.findByLabelText("Full name"), "Bob Chen");
  await user.type(await screen.findByLabelText("Account"), "bob");
  await user.type(
    await screen.findByLabelText("Initial password"),
    "safe-password-123",
  );
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  const errorDialog = await screen.findByRole("dialog", {
    name: "Action failed",
  });
  expect(errorDialog).toHaveTextContent(
    "The data changed or conflicts with an existing record. Refresh and try again.",
  );
});

it("requires a policy-length password", async () => {
  const user = userEvent.setup();
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "accounts"),
  );
  mount("/accounts");
  await user.click(
    await screen.findByRole("button", { name: /Create account/i }),
  );
  await user.type(screen.getByLabelText("Full name"), "Bob Chen");
  await user.type(screen.getByLabelText("Account"), "bob");
  const password = screen.getByLabelText("Initial password");
  await user.type(password, "short");
  const save = screen.getByRole("button", { name: "Save changes" });
  await user.click(save);
  expect(
    await screen.findByText(
      /New passwords must contain at least 12 characters/,
    ),
  ).toBeInTheDocument();
  expect(api.execute).not.toHaveBeenCalled();

  await user.clear(password);
  await user.type(password, "TestOnly!2026Secure");
  await user.click(save);
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
});

it("renders organization and department views from one V3 page", async () => {
  const fixture = applications.find((item) => item.id === "organizations");
  api.application.mockResolvedValue(fixture);
  const view = mount("/organizations");
  expect((await screen.findAllByText("Acme Labs")).length).toBeGreaterThan(0);
  const departments = screen.getByRole("button", { name: /Departments/i });
  await userEvent.click(departments);
  expect(departments).toHaveClass("active");
  expect(await screen.findByText("Platform")).toBeInTheDocument();
  expect(screen.queryByText("Companies")).not.toBeInTheDocument();
  view.unmount();
});

it("shows one editable organization without create or delete actions", async () => {
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "organizations"),
  );
  mount("/organizations");
  const user = userEvent.setup();
  const table = within(await screen.findByRole("table"));
  expect(table.getAllByRole("row")).toHaveLength(2);
  expect(table.getByText("Acme Labs")).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Create organization" }),
  ).toBeNull();
  await user.click(table.getByRole("button", { name: "Actions" }));
  const edit = await screen.findByRole("menuitem", { name: "Edit" });
  expect(screen.queryByRole("menuitem", { name: "Delete" })).toBeNull();
  await user.click(edit);
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.queryByLabelText("Parent enterprise")).toBeNull();
  const name = dialog.getByLabelText("Name");
  await user.clear(name);
  await user.type(name, "Acme Workspace");
  await user.click(dialog.getByRole("button", { name: "Save changes" }));
  await waitFor(() =>
    expect(api.execute).toHaveBeenCalledWith(
      "identity.organization.update",
      "1.0.0",
      {
        id: company.id,
        name: "Acme Workspace",
        code: company.code,
        kind: "company",
        parentId: 0,
        status: "active",
        description: "",
      },
      expect.any(String),
      expect.any(String),
      expect.anything(),
    ),
  );
});

it("renders the V3 permissions role gallery and detail tabs", async () => {
  const fixture = applications.find((item) => item.id === "permissions");
  api.application.mockResolvedValue(fixture);
  mount("/permissions?type=roles");
  expect(await screen.findByText("Administrator")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Roles/i })).toBeInTheDocument();
});

async function expireDefinition(client: QueryClient) {
  api.application.mockRejectedValueOnce(new ApiError("unavailable", 503));
  await act(async () => {
    await client.refetchQueries({ queryKey: ["runtime-definition"] });
  });
  await screen.findByText(i18n.t("runtime:definitionExpired"));
}

it.each(["grid", "list"])(
  "revokes an open %s deletion when the role page becomes read-only",
  async (view) => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const user = userEvent.setup();
    api.application.mockResolvedValue(
      applications.find((item) => item.id === "permissions"),
    );
    mount("/permissions?type=roles", client);
    await screen.findByText("Administrator");
    if (view === "list")
      await user.click(screen.getByRole("button", { name: "List view" }));
    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
    expect(await screen.findByRole("button", { name: "Delete" })).toBeEnabled();
    await expireDefinition(client);
    expect(screen.getByText("Administrator")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Delete" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: i18n.t("admin:roles.create") }),
    ).toBeNull();
    expect(api.execute).not.toHaveBeenCalled();
  },
);

it("keeps the role matrix visible but blocks edits after a failed refresh", async () => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  mount("/permissions?type=role&id=4", client);
  expect(
    await screen.findByRole("button", { name: "Save changes" }),
  ).toBeEnabled();
  await expireDefinition(client);
  expect(screen.getByRole("button", { name: "Save changes" })).toBeDisabled();
  expect(
    screen.getByRole("checkbox", { name: "Accounts · Read" }),
  ).toHaveAttribute("aria-disabled", "true");
  expect(api.previewRole).not.toHaveBeenCalled();
  expect(api.execute).not.toHaveBeenCalled();
});

it("pins role deletion to the loaded page and does not claim a pending approval succeeded", async () => {
  const user = userEvent.setup();
  const definition = applications.find((item) => item.id === "permissions")!;
  api.application.mockResolvedValue(definition);
  api.execute.mockResolvedValueOnce({ status: "awaiting_approval" });
  mount("/permissions?type=roles");
  await user.click(await screen.findByRole("button", { name: "Actions" }));
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
  await user.click(await screen.findByRole("button", { name: "Delete" }));
  expect(
    await screen.findByText(i18n.t("runtime:approvalPrefix")),
  ).toBeVisible();
  expect(screen.queryByText(i18n.t("admin:feedback.deleted"))).toBeNull();
  expect(api.execute).toHaveBeenCalledWith(
    "identity.role.delete",
    "1.0.0",
    { id: role.id },
    expect.any(String),
    expect.any(String),
    expect.objectContaining({
      applicationId: "permissions",
      pageId: "permissions.console",
      metadataVersion: definition.metadataVersion,
      applicationVersion: definition.applicationVersion,
      definitionDigest: definition.definitionDigest,
      installationRevision: definition.installationRevision ?? 1,
    }),
  );
});

it("opens AI column settings in the roles list and generates without a parent record", async () => {
  const fixture = applications.find((item) => item.id === "permissions");
  api.application.mockResolvedValue(fixture);
  const previous = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    async (name: string, input: Record<string, unknown>) => {
      if (name === "application.runtime.tableColumns.read")
        return {
          canGenerate: true,
          canSuggest: true,
          canManageGlobal: false,
          policy: {
            hideable: ["name", "memberCount", "status"],
            formula: {},
            ai: {
              list: true,
              rowProvider: "protocol.roles",
              fields: ["name", "memberCount", "status"],
            },
          },
          global: { revision: 0, hidden: [], columns: [] },
          personal: {
            revision: 1,
            hidden: [],
            columns: [
              {
                id: "personal/summary",
                kind: "ai",
                name: "Role summary",
                output: "text",
                prompt: "Summarize this role",
                fields: ["name"],
                unavailable: false,
              },
            ],
          },
        };
      return previous(name, input);
    },
  );
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    data: { value: "Role description" },
  });
  const user = userEvent.setup();
  mount("/permissions?type=roles");
  await user.click(await screen.findByRole("button", { name: "List view" }));
  await user.click(
    await screen.findByRole("button", { name: "Generate for Role summary" }),
  );
  expect(await screen.findByText("Role description")).toBeInTheDocument();
  expect(api.execute).toHaveBeenCalledWith(
    "application.runtime.tableColumns.generate",
    "1.0.0",
    expect.objectContaining({
      panelId: "roles",
      recordId: role.id,
      columnId: "personal/summary",
    }),
    expect.any(String),
    expect.any(String),
  );
  const invocation = api.execute.mock.calls.find(
    ([name]) => name === "application.runtime.tableColumns.generate",
  );
  expect(invocation?.[2]).not.toHaveProperty("parentId");
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  await user.click(
    within(await screen.findByRole("dialog")).getByRole("button", {
      name: "Add AI column",
    }),
  );
  expect(screen.getByRole("textbox", { name: "Prompt" })).toBeVisible();
});

it("renders the schema-declared role permission table", async () => {
  const fixture = applications.find((item) => item.id === "permissions");
  api.application.mockResolvedValue(fixture);
  mount("/permissions?type=role&id=4");
  expect((await screen.findAllByText("Administrator")).length).toBeGreaterThan(
    0,
  );
  const table = await screen.findByRole("table", { name: "Permission matrix" });
  expect(table.closest(".permission-matrix")).toBeInTheDocument();
  expect(
    within(table).getByRole("columnheader", { name: "Application" }),
  ).toBeInTheDocument();
  expect(
    within(table).getByText("Identity & Access").closest("th"),
  ).toHaveAttribute("rowspan", "1");
  expect(
    within(table).getByRole("checkbox", { name: "Accounts · Read" }),
  ).toHaveAttribute("aria-checked", "false");
});

it("places save above the role matrix and confirms the previewed grants", async () => {
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  const grants = [
    { permission: "identity.account.read", effect: "allow", scope: "OWN" },
  ];
  api.previewRole.mockResolvedValueOnce({
    data: {
      added: grants,
      removed: [],
      statusBefore: "active",
      statusAfter: "active",
      revision: "role-revision",
      impact: { principals: 0, sessions: 0, tasks: 0 },
    },
  });
  const user = userEvent.setup();
  mount("/permissions?type=role&id=4");

  const table = await screen.findByRole("table", { name: "Permission matrix" });
  const save = screen.getByRole("button", { name: "Save changes" });
  expect(
    save.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
  await user.click(
    within(table).getByRole("checkbox", { name: "Accounts · Read" }),
  );
  await user.click(save);
  expect(api.previewRole).toHaveBeenCalledWith(
    expect.objectContaining({ id: role.id, grants }),
  );
  expect(api.execute).not.toHaveBeenCalled();
  expect(screen.getByRole("region", { name: "Preview changes" })).toBeVisible();

  await user.click(screen.getByRole("button", { name: "Confirm role update" }));
  expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
    "identity.role.update",
    "1.0.0",
    expect.objectContaining({ id: role.id, grants, revision: "role-revision" }),
  ]);
});

it("previews and saves all 322 permissions selected in an application", async () => {
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  const grants = Array.from({ length: 322 }, (_, index) => ({
    permission: `identity.account.test${index}.read`,
    effect: "allow",
    scope: "OWN",
  }));
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation(async (name, input) => {
    const result = await read(name, input);
    if (name !== "identity.roles.read") return result;
    return {
      ...result,
      catalog: grants.map(({ permission }) => ({
        ...result.catalog[0],
        code: permission,
      })),
    };
  });
  api.previewRole.mockResolvedValueOnce({
    data: {
      added: grants,
      removed: [],
      statusBefore: "active",
      statusAfter: "active",
      revision: "role-revision",
      impact: { principals: 0, sessions: 0, tasks: 0 },
    },
  });
  const user = userEvent.setup();
  mount("/permissions?type=role&id=4");
  await user.click(
    await screen.findByRole("checkbox", {
      name: "Select all in Identity & Access",
    }),
  );
  expect(screen.getAllByText("322/322 selected")[0]).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  const submittedGrants = api.previewRole.mock.calls[0]?.[0].grants;
  expect(submittedGrants).toHaveLength(grants.length);
  expect(submittedGrants).toEqual(expect.arrayContaining(grants));

  await user.click(screen.getByRole("button", { name: "Confirm role update" }));
  expect(api.execute.mock.calls[0]?.[2]).toEqual(
    expect.objectContaining({
      grants: submittedGrants,
      revision: "role-revision",
    }),
  );
});

it("shows the role matrix as read-only when a save prerequisite is missing", async () => {
  api.missingPermissions.add("identity.role.preview");
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  mount("/permissions?type=role&id=4");
  const table = await screen.findByRole("table", { name: "Permission matrix" });
  expect(
    within(table).getByRole("checkbox", { name: "Accounts · Read" }),
  ).toHaveAttribute("aria-disabled", "true");
  expect(screen.getByRole("button", { name: "Save changes" })).toBeDisabled();
  expect(
    screen.getByText(
      "Saving requires access administration and permission to preview and update roles.",
    ),
  ).toBeVisible();
});

it("switches permission subjects and loads each role's own grants", async () => {
  const user = userEvent.setup();
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    async (name: string, input: Record<string, unknown>) => {
      const result = await read(name, input);
      if (name !== "identity.roles.read") return result;
      return {
        ...result,
        total: 2,
        items: [
          role,
          {
            ...role,
            id: 5,
            name: "Project collaboration and mail",
            description: "Projects, inbox, and AI workbench",
            grants: [
              {
                permission: "identity.account.read",
                effect: "allow",
                scope: "OWN",
              },
            ],
          },
        ],
      };
    },
  );
  mount("/permissions?type=role&id=4");

  const navigation = within(
    await screen.findByRole("navigation", { name: "Select a role" }),
  );
  const first = navigation.getByRole("link", { name: /Administrator/ });
  const second = navigation.getByRole("link", {
    name: /Project collaboration and mail.*Projects, inbox, and AI workbench/,
  });
  const permission = () =>
    screen.getByRole("checkbox", { name: "Accounts · Read" });

  expect(first).toHaveAttribute("aria-current", "true");
  expect(second).toHaveAttribute("href", "/permissions?type=role&id=5");
  expect(permission()).toHaveAttribute("aria-checked", "false");

  second.focus();
  await user.keyboard("{Enter}");
  expect(
    screen.getByRole("heading", { name: "Project collaboration and mail" }),
  ).toBeVisible();
  expect(second).toHaveAttribute("aria-current", "true");
  expect(first).not.toHaveAttribute("aria-current");
  expect(permission()).toHaveAttribute("aria-checked", "true");

  await user.click(first);
  expect(permission()).toHaveAttribute("aria-checked", "false");
});

it("shows the role tabs without loading account records", async () => {
  api.application.mockResolvedValue(
    applications.find((item) => item.id === "permissions"),
  );
  mount("/permissions");
  expect(
    await screen.findByRole("navigation", { name: "Select a role" }),
  ).toBeVisible();
  expect(screen.getByRole("button", { name: "Roles" })).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Account overrides" }),
  ).toBeNull();
  expect(api.read.mock.calls.map(([name]) => name)).not.toContain(
    "identity.accounts.admin.read",
  );
});
