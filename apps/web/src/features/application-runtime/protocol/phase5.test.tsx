import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { chooseOption } from "@/test/choose-option";
import { readFileSync } from "node:fs";
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { changeLanguage, i18n } from "@/i18n";
import { DynamicApplicationRoute } from "../route";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";

const api = vi.hoisted(() => ({
  application: vi.fn(),
  read: vi.fn(),
  execute: vi.fn(),
}));

vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: api.application,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    // Permission points are capabilities: a project manager holds the reads
    // and the write capabilities the project pages gate.
    permissions: [
      "project.list",
      "project.get",
      "project.create",
      "project.update",
      "project.status.change",
      "project.plan.list",
      "project.plan.get",
      "project.plan.create",
      "project.plan.update",
      "project.plan.status.change",
      "project.task.list",
      "project.task.get",
      "project.task.create",
      "project.task.update",
      "project.task.assign",
      "project.task.status.change",
      "project.member.list",
      "project.member.search",
      "project.member.add",
      "project.member.remove",
    ],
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
const projectApp = applications.find((item) => item.id === "projects")!;

function mount(path: string) {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={[path]}>
          <DynamicApplicationRoute />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en", false);
  api.execute.mockResolvedValue({ status: "succeeded" });
  api.application.mockImplementation(async (id: string) =>
    applications.find((item) => item.id === id),
  );
  api.read.mockImplementation(async (name: string) => {
    if (name === "navigation.menu.read")
      return runtimeNavigationFixture([projectApp]);
    if (name === "project.get")
      return {
        id: 3,
        code: "OPS",
        name: "Operations",
        status: "active",
        priority: "high",
        ownerId: 1,
        ownerName: "Alice Chen",
        dueDate: "",
        taskCount: 4,
        taskDoneCount: 1,
        taskOverdueCount: 0,
        planCount: 1,
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
      };
    if (name === "project.list")
      return {
        items: [
          {
            id: 3,
            code: "OPS",
            name: "Operations",
            ownerId: 1,
            status: "active",
            priority: "high",
            ownerName: "Alice",
            taskCount: 4,
          },
        ],
        total: 21,
        page: 1,
        pageSize: 20,
      };
    if (name === "project.task.get")
      return {
        id: 9,
        projectId: 3,
        title: "Release checklist",
        description: "**Ship it**",
        status: "todo",
        priority: "high",
        assigneeId: 0,
        assigneeName: "",
        planId: 0,
        planTitle: "",
        dueDate: "",
        brief: "",
        briefModel: "",
      };
    if (name === "project.member.list")
      return {
        items: [
          {
            accountId: 11,
            name: "Alice Chen",
            email: "alice@test",
            isOwner: true,
          },
          { accountId: 12, name: "Bob Lin", email: "bob@test", isOwner: false },
        ],
      };
    if (name === "project.member.search")
      return {
        items: [{ accountId: 13, name: "Cara Wu", email: "cara@test" }],
      };
    if (name === "project.plan.list")
      return {
        items: [
          {
            id: 4,
            projectId: 3,
            title: "Launch",
            planType: "milestone",
            status: "pending",
            priority: "high",
            ownerId: 1,
            ownerName: "Alice Chen",
            content: "",
            dueDate: "",
            createdAt: "2026-01-01T00:00:00Z",
            updatedAt: "2026-01-01T00:00:00Z",
          },
        ],
      };
    return { items: [] };
  });
});

it("paginates the project's V3 list through its registered provider", async () => {
  const user = userEvent.setup();
  mount("/projects?view=table");
  expect(await screen.findByText("Operations")).toBeInTheDocument();
  const manageColumns = screen.getByRole("button", { name: "Manage columns" });
  const actions = manageColumns.closest(".toolbar-right");
  expect(actions).toHaveClass("ml-auto");
  expect(actions?.lastElementChild).toBe(manageColumns);
  expect(manageColumns).not.toHaveTextContent(/\S/);
  expect(document.querySelector(".table-pagination")?.textContent).toContain(
    "21",
  );
  const next = screen.getByRole("link", { name: "Next" });
  expect(next).toHaveAttribute("href", "/projects?view=table&page=2");
  await user.click(next);
  await waitFor(() =>
    expect(api.read).toHaveBeenCalledWith(
      "project.list",
      expect.objectContaining({ page: 2, pageSize: 20 }),
      expect.any(AbortSignal),
      "1.0.0",
    ),
  );
});

it("uses the current project's list page and filters to generate a default AI column", async () => {
  const user = userEvent.setup();
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation((name, ...args) => {
    if (name !== "application.runtime.tableColumns.read")
      return read(name, ...args);
    return Promise.resolve({
      canManageGlobal: false,
      canGenerate: true,
      policy: {
        hideable: ["name"],
        formula: { name: "string" },
        ai: { list: true, rowProvider: "projects", fields: ["name"] },
      },
      global: { revision: 0, hidden: [], columns: [] },
      personal: {
        revision: 1,
        hidden: [],
        columns: [
          {
            id: "personal/summary",
            name: "Summary",
            kind: "ai",
            output: "text",
            fields: ["name"],
            unavailable: false,
          },
        ],
      },
    });
  });
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { value: "Project summary" },
  });
  mount("/projects?page=2&status=active&priority=high");
  await user.click(
    await screen.findByRole("button", { name: "Generate for Summary" }),
  );
  expect(await screen.findByText("Project summary")).toBeVisible();
  expect(api.execute).toHaveBeenCalledWith(
    "application.runtime.tableColumns.generate",
    "1.0.0",
    expect.objectContaining({
      componentId: "project-list",
      recordId: 3,
      providerInput: {
        page: 2,
        pageSize: 20,
        filters: [
          { key: "status", condition: "eq", value: "active" },
          { key: "priority", condition: "eq", value: "high" },
        ],
      },
    }),
    expect.any(String),
    expect.any(String),
  );
});

it("selects a project status condition and shows the server's filtered total", async () => {
  const user = userEvent.setup();
  const read = api.read.getMockImplementation()!;
  api.read.mockImplementation(
    (
      name: string,
      input?: { filters?: Array<{ key: string; value: string }> },
    ) =>
      name === "project.list" &&
      input?.filters?.some(
        ({ key, value }) => key === "status" && value === "archived",
      )
        ? Promise.resolve({ items: [], total: 0, page: 1, pageSize: 20 })
        : read(name, input),
  );
  mount("/projects");
  expect(await screen.findByText("21 projects")).toBeVisible();
  await user.click(
    within(screen.getByRole("columnheader", { name: /Status/ })).getByRole(
      "button",
      { name: "Filter by Status" },
    ),
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Value for Status" }),
    "Archived",
  );
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  expect(await screen.findByText("0 projects")).toBeVisible();
  expect(screen.getByText("Status equals Archived")).toBeVisible();
  expect(api.read).toHaveBeenCalledWith(
    "project.list",
    expect.objectContaining({
      filters: [{ key: "status", condition: "eq", value: "archived" }],
    }),
    expect.any(AbortSignal),
    "1.0.0",
  );
});

it("reveals the project priority filter and clears the applied condition", async () => {
  const user = userEvent.setup();
  mount("/projects");
  await user.click(
    await screen.findByRole("button", { name: "Custom filters" }),
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Field" }),
    "Priority",
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Value for Priority" }),
    "High",
  );
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  await waitFor(() =>
    expect(api.read).toHaveBeenCalledWith(
      "project.list",
      expect.objectContaining({
        filters: [{ key: "priority", condition: "eq", value: "high" }],
      }),
      expect.any(AbortSignal),
      "1.0.0",
    ),
  );
  await user.click(
    screen.getByRole("button", { name: "Remove Priority equals High" }),
  );
  expect(screen.queryByText("Priority equals High")).not.toBeInTheDocument();
});

it.each(["/articles", "/articles/8"])(
  "does not mount a retired article route at %s",
  async (route) => {
    expect(applications.some((item) => item.id === "articles")).toBe(false);
    mount(route);
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(api.application).not.toHaveBeenCalled();
  },
);

it("creates a project through the schema-declared V3 form command", async () => {
  const user = userEvent.setup();
  mount("/projects");
  expect(await screen.findByText("Operations")).toBeInTheDocument();
  await user.click(
    screen.getAllByRole("button", { name: /New project/i }).at(-1)!,
  );
  const dialog = within(await screen.findByRole("dialog"));
  await user.type(dialog.getByLabelText("Code"), "HR");
  await user.type(dialog.getByLabelText("Name"), "Human resources");
  await chooseOption(user, dialog.getByLabelText("Priority"), "High");
  await user.click(dialog.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute).toHaveBeenCalledWith(
    "project.create",
    "2.0.0",
    expect.objectContaining({
      code: "HR",
      name: "Human resources",
      priority: "high",
      dueDate: "",
    }),
    expect.any(String),
    expect.any(String),
    expect.anything(),
  );
});

it("keeps the new project draft and shows the Workflow error on its code field", async () => {
  api.execute.mockResolvedValueOnce({
    status: "failed",
    errorCode: "invalid",
    issue: { reason: "projectCodeContainsHan", field: "code" },
  });
  const user = userEvent.setup();
  mount("/projects");
  await user.click(
    (await screen.findAllByRole("button", { name: /New project/i })).at(-1)!,
  );
  const dialog = within(await screen.findByRole("dialog"));
  const code = dialog.getByLabelText("Code");
  await user.type(code, "项目-1");
  await user.type(dialog.getByLabelText("Name"), "Human resources");
  await user.click(dialog.getByRole("button", { name: "Save changes" }));
  expect(
    await dialog.findByText(
      "The project code cannot contain Chinese characters.",
    ),
  ).toBeVisible();
  expect(dialog.getByLabelText("Name")).toHaveValue("Human resources");
  await user.clear(code);
  await user.type(code, "HR-1");
  await user.click(dialog.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(api.execute).toHaveBeenLastCalledWith(
    "project.create",
    "2.0.0",
    expect.objectContaining({ code: "HR-1", name: "Human resources" }),
    expect.any(String),
    expect.any(String),
    expect.anything(),
  );
});

it("assigns a task from schema-declared project-scoped references", async () => {
  const user = userEvent.setup();
  mount("/projects/3/tasks/9");
  expect(await screen.findByText("Release checklist")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: /Assign/i }));
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
  const assignee = screen.getByRole("combobox");
  expect(assignee).toHaveTextContent("None");
  await chooseOption(user, assignee, "Alice Chen");
  await user.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute).toHaveBeenCalledWith(
    "project.task.assign",
    "1.0.0",
    { id: 9, assigneeId: 11 },
    expect.any(String),
    expect.any(String),
    expect.anything(),
  );
});

it("adds a project member through the generic schema-declared search picker", async () => {
  const user = userEvent.setup();
  mount("/projects/3");
  expect(await screen.findByText("Operations")).toBeInTheDocument();
  await user.click(screen.getByRole("tab", { name: /Members/i }));
  expect(await screen.findByText("Alice Chen")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: /^Add/i }));
  expect(await screen.findByRole("dialog")).toBeInTheDocument();
  await user.type(
    screen.getByRole("textbox", { name: /name or email/i }),
    "Cara",
  );
  await user.click(screen.getByRole("button", { name: "Search" }));
  expect(await screen.findByText("Cara Wu")).toBeInTheDocument();
  await user.click(screen.getAllByRole("button", { name: "Add" }).at(-1)!);
  await waitFor(() => expect(api.execute).toHaveBeenCalled());
  expect(api.execute).toHaveBeenCalledWith(
    "project.member.add",
    "1.0.0",
    { projectId: 3, accountId: 13 },
    expect.any(String),
    expect.any(String),
    expect.anything(),
  );
});
