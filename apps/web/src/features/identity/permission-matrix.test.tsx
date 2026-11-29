import { chooseOption } from "@/test/choose-option";
import { useState, type ComponentProps } from "react";
import { it, expect, vi, describe } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { changeLanguage } from "@/i18n";
import type {
  PermissionDefinition,
  PermissionGrant,
} from "@/api/generated/models";
import fixture from "./permission-catalog.fixture.json";
import { PermissionMatrix } from "./permission-matrix";

type MatrixProps = ComponentProps<typeof PermissionMatrix>;

function definition(
  code: string,
  application: string,
  module: string,
  action: string,
  flags: {
    scope?: boolean;
    temporary?: boolean;
    applicationLabelKey?: string;
    title?: string;
    description?: string;
  } = {},
): PermissionDefinition {
  return {
    code,
    application,
    applicationLabelKey:
      flags.applicationLabelKey ?? `admin:permissions.apps.${application}`,
    module,
    action,
    title: flags.title ?? "",
    description: flags.description ?? "",
    temporaryEligible: flags.temporary ?? false,
    scopeConfigurable: flags.scope ?? false,
  };
}

const projects = (code: string, module: string, action: string) =>
  definition(code, "projects", module, action, {
    scope: true,
    applicationLabelKey: "projects:heading",
  });

const catalog: PermissionDefinition[] = [
  definition("identity.account.read", "identity", "account", "read", {
    scope: true,
    temporary: true,
    title: "Read accounts",
    description: "Lists the accounts of the tenant.",
  }),
  definition("identity.account.update", "identity", "account", "update", {
    scope: true,
    temporary: true,
    title: "Update account",
  }),
  definition("identity.role.read", "identity", "role", "read", {
    temporary: true,
    title: "Read roles",
  }),
  definition("identity.role.update", "identity", "role", "update", {
    title: "Update role",
  }),
  definition("access:manage", "identity", "access", "manage"),
  definition("temporary:approve", "identity", "access", "approve"),
  projects("project.plan.create", "plan", "create"),
  projects("project.plan.update", "plan", "update"),
  projects("project.task.create", "task", "create"),
];

const grant = (
  permission: string,
  effect: "allow" | "deny" = "allow",
  scope: "ALL" | "OWN" = "OWN",
): PermissionGrant => ({ permission, effect, scope });

/** Stateful host so toggling a control updates the grants the table renders from. */
function Harness({
  initial = [],
  ...props
}: Omit<MatrixProps, "grants" | "onChange"> & {
  initial?: PermissionGrant[];
}) {
  const [grants, setGrants] = useState<PermissionGrant[]>(initial);
  return <PermissionMatrix {...props} grants={grants} onChange={setGrants} />;
}

const groupCell = (label: string) => screen.getByText(label).closest("th");
const moduleToggle = (name: string) => screen.getByRole("checkbox", { name });

describe("PermissionMatrix table", () => {
  it("merges application and module cells across their capability rows", async () => {
    await changeLanguage("en", false);
    render(<Harness catalog={catalog} />);
    const table = screen.getByRole("table", { name: "Permission matrix" });
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((header) => header.textContent),
    ).toEqual(["Application", "Module", "Capability"]);
    expect(screen.getByText("No permissions selected.")).toBeInTheDocument();

    expect(groupCell("Identity & Access")).toHaveAttribute("rowspan", "6");
    expect(groupCell("Projects")).toHaveAttribute("rowspan", "3");
    expect(groupCell("Accounts")).toHaveAttribute("rowspan", "2");
    expect(groupCell("Roles")).toHaveAttribute("rowspan", "2");
    expect(within(table).getAllByRole("row")).toHaveLength(catalog.length + 1);

    const read = within(table).getByRole("checkbox", {
      name: "Accounts · Read",
    });
    const row = read.closest("tr")!;
    const capability = within(row).getByRole("rowheader", {
      name: /Accounts · Read/,
    });
    expect(capability).toContainElement(read);
    expect(
      within(capability).getByText("Lists the accounts of the tenant."),
    ).toBeVisible();
    expect(
      within(capability).queryByText("Read accounts"),
    ).not.toBeInTheDocument();
    expect(within(table).queryByText("Update account")).not.toBeInTheDocument();
    expect(
      within(table).getByRole("checkbox", { name: "Roles · Update" }),
    ).toBeInTheDocument();
  });

  it("shows the current counts and keeps every capability visible after clearing selections", async () => {
    await changeLanguage("en", false);
    render(
      <Harness
        catalog={catalog}
        initial={[grant("project.plan.create"), grant("project.task.create")]}
      />,
    );
    expect(groupCell("Projects")).toHaveTextContent("2/3 selected");
    expect(groupCell("Identity & Access")).toHaveTextContent("0/6 selected");
    expect(
      screen.getByRole("checkbox", { name: "Plans · Create" }),
    ).toHaveAttribute("aria-checked", "true");
    expect(
      screen.getByRole("checkbox", { name: "Accounts · Read" }),
    ).toBeVisible();
    expect(
      screen.queryByText("No permissions selected."),
    ).not.toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("checkbox", { name: "Plans · Create" }),
    );
    await userEvent.click(
      screen.getByRole("checkbox", { name: "Tasks · Create" }),
    );
    expect(groupCell("Projects")).toHaveTextContent("0/3 selected");
    expect(
      screen.getByRole("checkbox", { name: "Plans · Create" }),
    ).toBeVisible();
    expect(screen.getByText("No permissions selected.")).toBeInTheDocument();
  });

  it("writes an allow grant for a role checkbox with the chosen scope, or ALL when the server fixes the scope", async () => {
    await changeLanguage("en", false);
    const onChange = vi.fn();
    render(
      <PermissionMatrix catalog={catalog} grants={[]} onChange={onChange} />,
    );
    await chooseOption(
      userEvent,
      screen.getByRole("combobox", { name: "Data scope" }),
      "Own account only",
    );
    await userEvent.click(
      await screen.findByRole("checkbox", { name: "Accounts · Read" }),
    );
    expect(onChange).toHaveBeenLastCalledWith([
      grant("identity.account.read", "allow", "OWN"),
    ]);
    await userEvent.click(
      screen.getByRole("checkbox", { name: "Roles · Update" }),
    );
    expect(onChange).toHaveBeenLastCalledWith([
      grant("identity.role.update", "allow", "ALL"),
    ]);
    const access = screen.getByRole("checkbox", {
      name: "Access Administration",
    });
    await userEvent.click(access);
    expect(onChange).toHaveBeenLastCalledWith([
      grant("access:manage", "allow", "ALL"),
    ]);
    // Kernel permissions carry no server description; the known warning shows.
    expect(access.closest("tr")).toHaveTextContent(
      "Allows managing all role policies and account grants in this tenant. Assign carefully.",
    );
  });

  it("checks and unchecks one capability without touching other modules", async () => {
    await changeLanguage("en", false);
    render(
      <Harness
        catalog={catalog}
        initial={[grant("identity.role.read"), grant("project.task.create")]}
      />,
    );
    const read = screen.getByRole("checkbox", { name: "Accounts · Read" });
    expect(read).toHaveAttribute("aria-checked", "false");
    await userEvent.click(read);
    expect(read).toHaveAttribute("aria-checked", "true");
    expect(groupCell("Identity & Access")).toHaveTextContent("2/6 selected");
    await userEvent.click(read);
    expect(read).toHaveAttribute("aria-checked", "false");
    expect(groupCell("Identity & Access")).toHaveTextContent("1/6 selected");
    expect(
      screen.getByRole("checkbox", { name: "Roles · Read" }),
    ).toHaveAttribute("aria-checked", "true");
    expect(
      screen.getByRole("checkbox", { name: "Tasks · Create" }),
    ).toHaveAttribute("aria-checked", "true");
  });

  it("selects a whole module from a mixed state and clears it again without touching other modules", async () => {
    await changeLanguage("en", false);
    const onChange = vi.fn();
    const matrix = (grants: PermissionGrant[]) => (
      <PermissionMatrix catalog={catalog} grants={grants} onChange={onChange} />
    );
    const { rerender } = render(
      matrix([grant("identity.account.update"), grant("identity.role.read")]),
    );
    expect(moduleToggle("Select all in Accounts")).toHaveAttribute(
      "aria-checked",
      "mixed",
    );
    expect(groupCell("Accounts")).toHaveTextContent("1/2 selected");
    await userEvent.click(moduleToggle("Select all in Accounts"));
    expect(onChange).toHaveBeenLastCalledWith([
      grant("identity.role.read"),
      grant("identity.account.read"),
      grant("identity.account.update"),
    ]);
    rerender(matrix(onChange.mock.lastCall?.[0] ?? []));
    expect(moduleToggle("Clear all in Accounts")).toHaveAttribute(
      "aria-checked",
      "true",
    );
    await userEvent.click(moduleToggle("Clear all in Accounts"));
    expect(onChange).toHaveBeenLastCalledWith([grant("identity.role.read")]);
    rerender(matrix(onChange.mock.lastCall?.[0] ?? []));
    expect(moduleToggle("Select all in Accounts")).toHaveAttribute(
      "aria-checked",
      "false",
    );
    expect(
      screen.getByRole("checkbox", { name: "Roles · Read" }),
    ).toHaveAttribute("aria-checked", "true");
  });

  it("offers inherit, allow and deny for account overrides and counts explicit decisions", async () => {
    await changeLanguage("en", false);
    render(
      <Harness catalog={catalog} account initial={[grant("access:manage")]} />,
    );
    expect(screen.getByRole("columnheader", { name: "Grant" })).toBeVisible();
    expect(
      screen.getByText(
        "Account overrides take priority; otherwise role permissions are inherited.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("checkbox", { name: "Accounts · Read" }),
    ).not.toBeInTheDocument();
    const group = await screen.findByRole("group", { name: "Accounts · Read" });
    const [inherit, allow, deny] = within(group).getAllByRole("button");
    expect([inherit, allow, deny].map((button) => button.textContent)).toEqual([
      "Inherit",
      "Allow",
      "Deny",
    ]);
    expect(inherit).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(deny);
    expect(deny).toHaveAttribute("aria-pressed", "true");
    expect(inherit).toHaveAttribute("aria-pressed", "false");
    expect(groupCell("Identity & Access")).toHaveTextContent("2/6 selected");
    expect(moduleToggle("Select all in Accounts")).toHaveAttribute(
      "aria-checked",
      "mixed",
    );
    await userEvent.click(allow);
    expect(allow).toHaveAttribute("aria-pressed", "true");
    await userEvent.click(inherit);
    // Inherit is a state of its own: the override is removed, the role applies.
    expect(inherit).toHaveAttribute("aria-pressed", "true");
    expect(allow).toHaveAttribute("aria-pressed", "false");
    expect(deny).toHaveAttribute("aria-pressed", "false");
    expect(groupCell("Identity & Access")).toHaveTextContent("1/6 selected");
  });

  it("limits request mode to temporary-eligible permissions", async () => {
    await changeLanguage("en", false);
    render(<Harness catalog={catalog} request />);
    expect(
      screen.getByText(
        "Only permissions that can be requested for temporary access are listed.",
      ),
    ).toBeInTheDocument();
    expect(
      await screen.findByRole("checkbox", { name: "Accounts · Read" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("checkbox", { name: "Roles · Read" }),
    ).toBeInTheDocument();
    for (const name of [
      "Roles · Update",
      "Access Administration",
      "Temporary Access Approval",
    ])
      expect(screen.queryByRole("checkbox", { name })).not.toBeInTheDocument();
    expect(screen.queryByText("Access Control")).not.toBeInTheDocument();
  });

  it("applies the scope editor to scope-configurable grants only", async () => {
    await changeLanguage("en", false);
    const onChange = vi.fn();
    render(
      <PermissionMatrix
        catalog={catalog}
        grants={[
          grant("identity.account.read", "allow", "OWN"),
          grant("identity.role.update", "allow", "ALL"),
          grant("access:manage", "allow", "ALL"),
        ]}
        onChange={onChange}
      />,
    );
    const scope = screen.getByRole("combobox", { name: "Data scope" });
    expect(scope).toHaveTextContent("Own account only");
    await chooseOption(userEvent, scope, "All tenant data");
    expect(onChange).toHaveBeenLastCalledWith([
      grant("identity.account.read", "allow", "ALL"),
      grant("identity.role.update", "allow", "ALL"),
      grant("access:manage", "allow", "ALL"),
    ]);
    await chooseOption(userEvent, scope, "Own account only");
    expect(onChange).toHaveBeenLastCalledWith([
      grant("identity.account.read", "allow", "OWN"),
      grant("identity.role.update", "allow", "ALL"),
      grant("access:manage", "allow", "ALL"),
    ]);
  });

  it("keeps controls disabled while showing the capability rows", async () => {
    await changeLanguage("en", false);
    render(
      <Harness
        catalog={catalog}
        disabled
        initial={[grant("project.plan.create")]}
      />,
    );
    // The shadcn checkbox announces `aria-disabled` and leaves the tab order.
    for (const name of ["Plans · Create", "Select all in Plans"]) {
      const checkbox = screen.getByRole("checkbox", { name });
      expect(checkbox).toHaveAttribute("aria-disabled", "true");
      expect(checkbox).toHaveAttribute("tabindex", "-1");
    }
    expect(screen.getByRole("combobox", { name: "Data scope" })).toBeDisabled();
    expect(
      await screen.findByRole("checkbox", { name: "Accounts · Read" }),
    ).toHaveAttribute("aria-disabled", "true");
  });

  it("labels the table in the active language", async () => {
    await changeLanguage("zh-CN", false);
    render(
      <Harness catalog={catalog} initial={[grant("project.plan.create")]} />,
    );
    expect(screen.queryByText("尚未选择任何权限。")).not.toBeInTheDocument();
    expect(groupCell("项目协作")).toHaveTextContent("已选 1/3");
    expect(
      screen.getByRole("checkbox", { name: "计划 · 创建" }),
    ).toBeInTheDocument();
    expect(groupCell("计划")).toBeInTheDocument();
    expect(
      screen.getByRole("columnheader", { name: "能力" }),
    ).toBeInTheDocument();
    expect(moduleToggle("全选计划")).toHaveAttribute("aria-checked", "mixed");
    expect(
      screen.getByText("使用模块列的复选框可全选或清空该模块的能力。"),
    ).toBeInTheDocument();
    expect(groupCell("身份与访问")).toHaveTextContent("已选 0/6");
  });

  it("renders the deployed catalog in framework-then-label order and never shows a key", async () => {
    await changeLanguage("en", false);
    const deployed: PermissionDefinition[] = fixture.items;
    render(<Harness catalog={deployed} />);
    expect(
      Array.from(document.querySelectorAll('th[scope="rowgroup"]')).map(
        (heading) => heading.querySelector("span")?.textContent,
      ),
    ).toEqual([
      "Identity & Access",
      "System Governance",
      "AI & Knowledge",
      "Applications",
      "Orchestration",
      "Agent Collaboration",
      "Automation",
      "Memory Center",
      "Mail",
      "Projects",
      "Workflow example test",
    ]);
    const playground = deployed.filter(
      (item) => item.application === "example-playground",
    ).length;
    expect(groupCell("Workflow example test")).toHaveTextContent(
      `0/${playground} selected`,
    );
    await screen.findByRole("checkbox", { name: "Accounts · Admin · Read" });
    const capabilities = screen
      .getAllByRole("checkbox")
      .filter(
        (node) =>
          !/^(Select all in|Clear all in) /.test(
            node.getAttribute("aria-label") ?? "",
          ),
      );
    expect(capabilities).toHaveLength(deployed.length);
    expect(document.body.textContent).not.toMatch(/admin:permissions/);
  });

  it("shows raw ids for an unknown catalog and an empty state without entries", async () => {
    await changeLanguage("en", false);
    const { rerender } = render(
      <Harness
        catalog={[
          definition(
            "custom.widget.flux.rebuild",
            "custom-app",
            "widget",
            "rebuild",
            {
              applicationLabelKey: "",
            },
          ),
        ]}
      />,
    );
    expect(screen.getByText("custom-app")).toBeInTheDocument();
    expect(
      await screen.findByRole("checkbox", { name: "widget · flux · rebuild" }),
    ).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/admin:permissions/);
    rerender(<Harness catalog={[]} />);
    expect(
      screen.getByText("No permissions are available here."),
    ).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });
});
