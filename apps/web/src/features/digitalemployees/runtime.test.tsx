import { readFileSync } from "node:fs";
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
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { ApiError } from "@/api/client/request";
import { errorText } from "@/lib/error-text";
import { ProtocolPage } from "@/features/application-runtime/protocol/protocol-page";
import { changeLanguage, i18n } from "@/i18n";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  execute: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 9, memberships: [] },
    tenantId: "trial",
    permissions: api.permissions,
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

// The generated catalog contains only the latest version. Keep the exact
// 1.0.0 protocol for tenants whose trial installation is still pinned.
const application = JSON.parse(
  readFileSync(
    "src/features/digitalemployees/trial-1.0.0.fixture.json",
    "utf8",
  ),
) as NonNullable<RuntimeApplicationV2["protocol"]>;
const employee = {
  id: 41,
  name: "Mira",
  role: "Coordinator",
  owner: "Zhou",
  scope: "Site A",
  revision: 3,
  createdAt: "2026-12-29T05:00:00Z",
};
let mailEnabled = false;
let approvalId: number | undefined;
function mount(path: string) {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            {application.pages.map((page) => (
              <Route
                key={page.id}
                path={page.route}
                element={
                  <ProtocolPage
                    application={application}
                    page={page}
                    invocation={{
                      applicationId: application.id,
                      pageId: page.id,
                      metadataVersion: "1",
                      installationRevision: 1,
                    }}
                  />
                }
              />
            ))}
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}
beforeEach(async () => {
  vi.clearAllMocks();
  mailEnabled = false;
  approvalId = undefined;
  await changeLanguage("en", false);
  api.permissions = [
    "employee.list",
    "employee.get",
    "employee.create",
    "employee.update",
    "duty.list",
    "duty.publish",
    "duty.enable",
    "duty.pause",
    "signal.receive",
    "item.list",
    "record.list",
    "task.list",
    "task.take",
    "task.release",
    "task.file",
    "task.complete",
    "task.decline",
    "task.targets",
    "task.forward",
    "receipt.list",
  ].map((action) => "digitalEmployee." + action);
  api.read.mockImplementation(
    async (
      name: string,
      input?: { agentSearch?: { keyword?: string; selected?: string } },
    ) => {
      if (name === "ai.config.read")
        return {
          agentOptions:
            input?.agentSearch?.keyword === "Aiva" ||
            input?.agentSearch?.selected === "agent-17@2"
              ? [{ ref: "agent-17@2", name: "Aiva", version: 2 }]
              : [],
        };
      if (name === "digitalEmployee.employee.get") return employee;
      if (name === "digitalEmployee.employee.list")
        return { items: [employee], total: 1 };
      if (name === "digitalEmployee.duty.list")
        return {
          items: [
            {
              id: 53,
              employeeId: 41,
              employeeName: "Mira",
              source: "order",
              enabled: true,
              autoEnabled: false,
              version: 2,
              goal: "Monitor deliveries",
              criteria: "Available quantity",
              agentRef: "agent-17@2",
              agentLinked: true,
              createdAt: employee.createdAt,
            },
            {
              id: 54,
              employeeId: 41,
              employeeName: "Mira",
              source: "mail",
              enabled: mailEnabled,
              autoEnabled: approvalId !== undefined,
              ...(approvalId === undefined ? {} : { approvalId }),
              version: 1,
              goal: "Triage applications",
              criteria: "Email intent",
              agentRef: "",
              agentLinked: false,
              createdAt: employee.createdAt,
            },
          ],
          total: 2,
        };
      return { items: [], total: 0 };
    },
  );
  api.execute.mockResolvedValue({ status: "succeeded", data: { id: 55 } });
});

it("creates a profile with manual fields only", async () => {
  const user = userEvent.setup();
  mount("/digital-employees");
  await user.click(
    await screen.findByRole("button", { name: "Create profile" }),
  );
  const form = within(await screen.findByRole("dialog"));
  await user.type(form.getByLabelText(/Employee name/), "Nova");
  await user.type(form.getByLabelText(/Role/), "Planner");
  await user.type(form.getByLabelText(/Owner/), "Lin");
  await user.type(form.getByLabelText(/Scope/), "Site B");
  await user.click(form.getByRole("button", { name: "Create profile" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.employee.create",
    "1.0.0",
    { name: "Nova", role: "Planner", owner: "Lin", scope: "Site B" },
  ]);
});

it("uses the selected employee revision and preserves fields on edit", async () => {
  const user = userEvent.setup();
  mount("/digital-employees");
  const row = await screen.findByRole("row", { name: /Mira/ });
  await user.click(within(row).getByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Edit profile" }),
  );
  const form = within(await screen.findByRole("dialog"));
  await user.clear(form.getByLabelText(/Owner/));
  await user.type(form.getByLabelText(/Owner/), "Chen");
  await user.click(form.getByRole("button", { name: /Save/ }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.employee.update",
    "1.0.0",
    {
      id: 41,
      revision: 3,
      name: "Mira",
      role: "Coordinator",
      owner: "Chen",
      scope: "Site A",
    },
  ]);
});

it("does not offer mutation actions without their capability grants", async () => {
  api.permissions = ["digitalEmployee.employee.list"];
  mount("/digital-employees");
  const row = await screen.findByRole("row", { name: /Mira/ });
  expect(screen.queryByRole("button", { name: "Create profile" })).toBeNull();
  expect(within(row).queryByRole("button", { name: "Actions" })).toBeNull();
  expect(api.execute).not.toHaveBeenCalled();
});

it("distinguishes identically named profiles by their displayed number", async () => {
  const user = userEvent.setup();
  const second = { ...employee, id: 86 };
  api.read.mockImplementation(async (name: string) => {
    if (name === "digitalEmployee.employee.list")
      return { items: [employee, second], total: 2 };
    if (name === "digitalEmployee.employee.get") return second;
    return { items: [], total: 0 };
  });
  mount("/digital-employees");
  const profiles = await screen.findAllByRole("row", { name: /Mira/ });
  expect(profiles).toHaveLength(2);
  expect(within(profiles[0]).getByText("41")).toBeVisible();
  expect(within(profiles[1]).getByText("86")).toBeVisible();
  await user.click(
    within(profiles[1]).getByRole("button", { name: "Actions" }),
  );
  await user.click(await screen.findByRole("menuitem", { name: "Duties" }));
  expect(
    await screen.findByRole("button", { name: "Publish duty version" }),
  ).toBeVisible();
  expect(screen.getByText("86")).toBeVisible();
  expect(
    api.read.mock.calls.find(
      ([name]) => name === "digitalEmployee.duty.list",
    )?.[1],
  ).toMatchObject({ employeeId: 86 });
});

it.each([
  ["Enable trigger", /Triage applications/, "enable", 54],
  ["Pause trigger", /Monitor deliveries/, "pause", 53],
] as const)(
  "targets only the selected duty version for %s",
  async (name, pattern, action, id) => {
    const user = userEvent.setup();
    mount("/digital-employees/41/duties");
    const row = await screen.findByRole("row", { name: pattern });
    expect(within(row).getByText(String(id))).toBeVisible();
    await user.click(within(row).getByRole("button", { name: "Actions" }));
    await user.click(await screen.findByRole("menuitem", { name }));
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.duty." + action,
      "1.0.0",
      { id },
    ]);
  },
);

it("shows mail samples without order review controls", async () => {
  mailEnabled = true;
  const user = userEvent.setup();
  mount("/digital-employees/41/duties");
  const row = await screen.findByRole("row", { name: /Triage applications/ });
  await user.click(within(row).getByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Submit synthetic sample" }),
  );
  const form = within(await screen.findByRole("dialog"));
  expect(form.queryByLabelText(/Review time/)).toBeNull();
  await user.type(form.getByLabelText(/Event key/), "mail-A");
  await user.type(form.getByLabelText(/Email or order reference/), "letter-A");
  await user.click(form.getByLabelText(/^Sample$/));
  expect(screen.queryByRole("option", { name: /F01/ })).toBeNull();
  expect(
    await screen.findByRole("option", { name: /C01.*Wednesday.*60/ }),
  ).toBeVisible();
  await user.click(await screen.findByRole("option", { name: /H01/ }));
  fireEvent.change(form.getByLabelText(/Sample time/), {
    target: { value: "2026-12-29T09:00" },
  });
  await user.click(form.getByRole("button", { name: "Submit sample" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.signal.receive",
    "1.0.0",
    {
      id: 54,
      eventKey: "mail-A",
      objectRef: "letter-A",
      sample: "H01",
      observedAt: "2026-12-29T09:00",
      reviewAt: "",
    },
  ]);
});

async function openActions(
  user: ReturnType<typeof userEvent.setup>,
  name: RegExp,
) {
  const row = await screen.findByRole("row", { name });
  await user.click(within(row).getByRole("button", { name: "Actions" }));
  return within(await screen.findByRole("menu"));
}

it("confirms approval for the active email version without granting revocation", async () => {
  mailEnabled = true;
  api.permissions.push("digitalEmployee.automation.approve");
  const user = userEvent.setup();
  mount("/digital-employees/41/duties");
  const order = await openActions(user, /Monitor deliveries/);
  expect(
    order.queryByRole("menuitem", { name: "Approve automatic recording" }),
  ).toBeNull();
  await user.keyboard("{Escape}");
  const mail = await openActions(user, /Triage applications/);
  await user.click(
    mail.getByRole("menuitem", { name: "Approve automatic recording" }),
  );
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/Only new H01 samples/)).toBeVisible();
  expect(
    dialog.getByText(/sample time must be at or after approval/),
  ).toHaveTextContent("Historical replays require manual handling");
  expect(api.execute).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("button", { name: "Confirm approval" }));
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.automation.approve",
    "1.0.0",
    { id: 54 },
  ]);
});

it.each([
  { active: false, approved: false, permission: "approve", canRevoke: false },
  { active: true, approved: false, permission: "revoke", canRevoke: false },
  { active: true, approved: true, permission: "approve", canRevoke: false },
  { active: true, approved: true, permission: "revoke", canRevoke: true },
])(
  "limits automation to the current grant and version ($active, $approved, $permission)",
  async ({ active, approved, permission, canRevoke }) => {
    mailEnabled = active;
    approvalId = approved ? 702 : undefined;
    api.permissions.push("digitalEmployee.automation." + permission);
    const user = userEvent.setup();
    mount("/digital-employees/41/duties");
    const menu = await openActions(user, /Triage applications/);
    expect(
      menu.queryByRole("menuitem", { name: "Approve automatic recording" }),
    ).toBeNull();
    if (!canRevoke) {
      expect(
        menu.queryByRole("menuitem", { name: "Revoke automatic recording" }),
      ).toBeNull();
      return;
    }
    await user.click(
      menu.getByRole("menuitem", { name: "Revoke automatic recording" }),
    );
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.automation.revoke",
      "1.0.0",
      { id: 54, approvalId: 702 },
    ]);
  },
);

const task = {
  id: 72,
  itemId: 60,
  dutyId: 54,
  employeeName: "Mira",
  version: 1,
  objectRef: "MSG-08",
  eventKey: "mail-B",
  sample: "H02",
  part: 1,
  kind: "intake",
  state: "open",
  revision: 4,
  createdAt: employee.createdAt,
  automatic: false,
  mine: false,
  available: true,
};

it.each([
  { label: "Take over", action: "take", mine: false },
  { label: "Release task", action: "release", mine: true },
  { label: "Confirm trial entry", action: "file", mine: true },
])(
  "submits the selected task and revision for $label",
  async ({ label, action, mine }) => {
    const user = userEvent.setup();
    api.read.mockResolvedValue({
      items: [{ ...task, mine, state: mine ? "held" : "open" }],
      total: 1,
    });
    mount("/digital-employees/tasks");
    const menu = await openActions(user, /MSG-08/);
    expect(menu.queryByRole("menuitem", { name: "Record outcome" })).toBeNull();
    expect(
      menu.queryByRole("menuitem", { name: "Choose follow-up employee" }),
    ).toBeNull();
    expect(
      menu.queryByRole("menuitem", {
        name: mine ? "Take over" : "Release task",
      }),
    ).toBeNull();
    await user.click(menu.getByRole("menuitem", { name: label }));
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.task." + action,
      "1.0.0",
      { id: 72, revision: 4 },
    ]);
  },
);

it.each([
  {
    label: "Record outcome",
    action: "complete",
    note: "Confirmed with warehouse",
  },
  { label: "Return task", action: "decline", note: "" },
])(
  "records optional notes for $label on a follow-up task",
  async ({ label, action, note }) => {
    const user = userEvent.setup();
    api.read.mockResolvedValue({
      items: [
        { ...task, kind: "followup", sample: "C01", part: 0, parentId: 69 },
      ],
      total: 1,
    });
    mount("/digital-employees/tasks");
    const menu = await openActions(user, /MSG-08/);
    expect(
      menu.queryByRole("menuitem", { name: "Confirm trial entry" }),
    ).toBeNull();
    await user.click(menu.getByRole("menuitem", { name: label }));
    const dialog = within(await screen.findByRole("dialog"));
    if (note) await user.type(dialog.getByLabelText("Notes"), note);
    await user.click(dialog.getByRole("button", { name: label }));
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.task." + action,
      "1.0.0",
      { id: 72, revision: 4, note },
    ]);
  },
);

it("filters tasks on the server and shows outcomes without offering stale actions", async () => {
  const user = userEvent.setup();
  api.read.mockImplementation(
    async (_name: string, input: { state?: string }) => {
      const items =
        input.state === "done"
          ? [
              {
                ...task,
                id: 75,
                state: "done",
                objectRef: "MSG-09",
                available: false,
                receiptId: 98,
                note: "Reviewed attachment",
              },
            ]
          : [{ ...task, state: "held", available: false }];
      return { items, total: 1 };
    },
  );
  mount("/digital-employees/tasks");
  const held = await screen.findByRole("row", { name: /MSG-08/ });
  expect(within(held).queryByRole("button", { name: "Actions" })).toBeNull();
  await user.click(screen.getByRole("tab", { name: "Completed" }));
  const done = await screen.findByRole("row", { name: /MSG-09/ });
  expect(api.read.mock.calls.at(-1)?.slice(0, 2)).toEqual([
    "digitalEmployee.task.list",
    expect.objectContaining({ state: "done" }),
  ]);
  expect(within(done).queryByRole("button", { name: "Actions" })).toBeNull();
  expect(within(done).getByText("Reviewed attachment")).toBeVisible();
  expect(within(done).getByText("98")).toBeVisible();
});

it.each(["task.targets", "task.forward"])(
  "requires both grants to choose a follow-up employee when %s is missing",
  async (missing) => {
    api.permissions = api.permissions.filter(
      (permission) => permission !== "digitalEmployee." + missing,
    );
    const user = userEvent.setup();
    api.read.mockResolvedValue({
      items: [{ ...task, kind: "customer", sample: "C01", part: 0 }],
      total: 1,
    });
    mount("/digital-employees/tasks");
    const menu = await openActions(user, /MSG-08/);
    expect(
      menu.getByRole("menuitem", { name: "Record outcome" }),
    ).toBeVisible();
    expect(
      menu.queryByRole("menuitem", { name: "Choose follow-up employee" }),
    ).toBeNull();
    expect(api.execute).not.toHaveBeenCalled();
  },
);

it("keeps tasks from paused duties and superseded tasks read-only", async () => {
  api.read.mockResolvedValue({
    items: [
      { ...task, state: "held", mine: true, available: false },
      { ...task, id: 73, state: "superseded", available: false },
    ],
    total: 2,
  });
  mount("/digital-employees/tasks");
  expect(await screen.findAllByRole("row", { name: /MSG-08/ })).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
});

it("marks new H01 tasks waiting for automatic recording and allows manual takeover", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValue({
    items: [{ ...task, sample: "H01", automatic: true }],
    total: 1,
  });
  mount("/digital-employees/tasks");
  const row = within(await screen.findByRole("row", { name: /MSG-08/ }));
  expect(screen.getByText("Queued for automatic recording")).toBeVisible();
  expect(row.getByText("Yes")).toBeVisible();
  expect(row.getByText(/H01.*Complete resume/)).toBeVisible();
  const menu = await openActions(user, /MSG-08/);
  expect(menu.getByRole("menuitem", { name: "Take over" })).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

it("searches and pages through eligible follow-up duties, preserving the task revision at selection", async () => {
  const user = userEvent.setup();
  api.read.mockImplementation(
    async (name: string, input: { keyword?: string; page?: number }) => {
      if (name === "digitalEmployee.task.targets") {
        const target = {
          id: 87,
          employeeName: "Lin",
          goal: "Confirm dispatch",
          taskId: 72,
          revision: 4,
          version: 3,
        };
        if (input.keyword !== "Lin") return { items: [], total: 0 };
        return {
          items: [
            input.page === 2
              ? { ...target, id: 97, goal: "Check Wednesday delivery" }
              : target,
          ],
          total: 21,
        };
      }
      return {
        items: [{ ...task, kind: "customer", sample: "C01", part: 0 }],
        total: 1,
      };
    },
  );
  mount("/digital-employees/tasks");
  const menu = await openActions(user, /MSG-08/);
  await user.click(
    menu.getByRole("menuitem", { name: "Choose follow-up employee" }),
  );
  await user.type(
    await screen.findByRole("textbox", { name: /Search this list/ }),
    "Lin",
  );
  expect(
    await screen.findByRole("row", { name: /Confirm dispatch/ }),
  ).toBeVisible();
  await user.click(screen.getByRole("link", { name: "Next" }));
  const targets = await openActions(user, /Check Wednesday delivery/);
  expect(api.read.mock.calls.at(-1)?.slice(0, 2)).toEqual([
    "digitalEmployee.task.targets",
    expect.objectContaining({ taskId: 72, keyword: "Lin", page: 2 }),
  ]);
  await user.click(
    targets.getByRole("menuitem", { name: "Assign to this employee" }),
  );
  await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.task.forward",
    "1.0.0",
    { id: 72, revision: 4, targetDutyId: 97 },
  ]);
  expect(await screen.findByRole("row", { name: /MSG-08/ })).toBeVisible();
});

it("does not silently adopt a newer task revision or leave the target page after a conflict", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValue({
    items: [
      {
        id: 87,
        employeeName: "Lin",
        goal: "Confirm dispatch",
        taskId: 72,
        revision: 5,
        version: 3,
      },
    ],
    total: 1,
  });
  api.execute.mockRejectedValueOnce(new ApiError("conflict", 409));
  mount("/digital-employees/tasks/72/forward/4");
  const targets = await openActions(user, /Confirm dispatch/);
  await user.click(
    targets.getByRole("menuitem", { name: "Assign to this employee" }),
  );
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/The data changed/)).toBeVisible();
  expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
    "digitalEmployee.task.forward",
    "1.0.0",
    { id: 72, revision: 4, targetDutyId: 87 },
  ]);
  await user.keyboard("{Escape}");
  expect(
    await screen.findByRole("row", { name: /Confirm dispatch/ }),
  ).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
});

it("distinguishes automatic and manual trial receipts by source, attachment and task", async () => {
  await changeLanguage("zh-CN", false);
  const receipt = {
    id: 131,
    taskId: 72,
    objectRef: "MSG-11",
    eventKey: "evt-11",
    sample: "H01",
    part: 1,
    automatic: true,
    createdAt: employee.createdAt,
  };
  api.read.mockResolvedValue({
    items: [
      receipt,
      {
        ...receipt,
        id: 132,
        taskId: 75,
        objectRef: "MSG-12",
        eventKey: "evt-12",
        sample: "H02",
        automatic: false,
      },
    ],
    total: 2,
  });
  mount("/digital-employees/receipts");
  const auto = within(await screen.findByRole("row", { name: /MSG-11/ }));
  expect(auto.getByText("自动入账")).toBeVisible();
  expect(auto.getByText("附件一")).toBeVisible();
  expect(auto.getByText("131")).toBeVisible();
  expect(auto.getByText("72")).toBeVisible();
  expect(
    within(screen.getByRole("row", { name: /MSG-12/ })).getByText("人工确认"),
  ).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

it.each([
  { canRead: false, agentRef: "" },
  { canRead: true, agentRef: "agent-17@2" },
])(
  "publishes for the selected profile without enabling its trigger (AI settings access: $canRead)",
  async ({ canRead, agentRef }) => {
    if (canRead) api.permissions.push("ai.config.read");
    const user = userEvent.setup();
    mount("/digital-employees");
    const row = await screen.findByRole("row", { name: /Mira/ });
    await user.click(within(row).getByRole("button", { name: "Actions" }));
    await user.click(await screen.findByRole("menuitem", { name: "Duties" }));
    expect(
      await screen.findByRole("row", { name: /Monitor deliveries/ }),
    ).not.toHaveTextContent("agent-17@2");
    expect(screen.getByText("Agent linked")).toBeVisible();
    await user.click(
      await screen.findByRole("button", { name: "Publish duty version" }),
    );
    const dialog = within(await screen.findByRole("dialog"));
    await user.click(dialog.getByLabelText(/Source/));
    await user.click(
      await screen.findByRole("option", { name: "Synthetic order snapshot" }),
    );
    await user.type(dialog.getByLabelText(/Goal/), "Check each batch");
    await user.type(
      dialog.getByLabelText(/Decision criteria/),
      "Use approved targets",
    );
    if (canRead) {
      const picker = dialog.getByRole("combobox", { name: "Agent version" });
      await user.type(picker, "Aiva");
      await user.click(
        await screen.findByRole("option", { name: "Aiva · Version 2" }),
      );
      await waitFor(() => expect(picker).toHaveValue("Aiva · Version 2"));
      expect(api.read).toHaveBeenCalledWith(
        "ai.config.read",
        { agentSearch: { keyword: "Aiva", selected: undefined } },
        expect.any(AbortSignal),
      );
    } else {
      expect(dialog.queryByLabelText("Agent version")).toBeNull();
      expect(
        api.read.mock.calls.some(([action]) => action === "ai.config.read"),
      ).toBe(false);
    }
    await user.click(
      dialog.getByRole("button", { name: "Publish duty version" }),
    );
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.duty.publish",
      "1.0.0",
      {
        employeeId: 41,
        source: "order",
        goal: "Check each batch",
        criteria: "Use approved targets",
        agentRef,
      },
    ]);
  },
);

it.each([
  ["F01", "2026-12-29T14:00"],
  ["F03", ""],
] as const)(
  "keeps only the applicable review time when changing an enabled duty sample from F01 to %s",
  async (sample, reviewAt) => {
    const user = userEvent.setup();
    mount("/digital-employees/41/duties");
    const paused = await screen.findByRole("row", {
      name: /Triage applications/,
    });
    await user.click(within(paused).getByRole("button", { name: "Actions" }));
    expect(
      await screen.findByRole("menuitem", { name: "Enable trigger" }),
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", { name: "Submit synthetic sample" }),
    ).toBeNull();
    await user.keyboard("{Escape}");
    const active = screen.getByRole("row", { name: /Monitor deliveries/ });
    await user.click(within(active).getByRole("button", { name: "Actions" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Submit synthetic sample" }),
    );
    const dialog = within(await screen.findByRole("dialog"));
    await user.type(dialog.getByLabelText(/Event key/), "sample-A");
    await user.type(
      dialog.getByLabelText(/Email or order reference/),
      "SO-217",
    );
    await user.click(dialog.getByLabelText(/^Sample$/));
    expect(screen.queryByRole("option", { name: /H01/ })).toBeNull();
    await user.click(await screen.findByRole("option", { name: /F01/ }));
    fireEvent.change(dialog.getByLabelText(/Sample time/), {
      target: { value: "2026-12-29T09:00" },
    });
    await user.click(dialog.getByRole("button", { name: "Submit sample" }));
    expect(api.execute).not.toHaveBeenCalled();
    fireEvent.change(dialog.getByLabelText(/Review time/), {
      target: { value: "2026-12-29T14:00" },
    });
    if (sample === "F03") {
      await user.click(dialog.getByLabelText(/^Sample$/));
      await user.click(await screen.findByRole("option", { name: /F03/ }));
      expect(dialog.queryByLabelText(/Review time/)).toBeNull();
    }
    await user.click(dialog.getByRole("button", { name: "Submit sample" }));
    await waitFor(() => expect(api.execute).toHaveBeenCalledTimes(1));
    expect(api.execute.mock.calls[0].slice(0, 3)).toEqual([
      "digitalEmployee.signal.receive",
      "1.0.0",
      {
        id: 53,
        eventKey: "sample-A",
        objectRef: "SO-217",
        sample,
        observedAt: "2026-12-29T09:00",
        reviewAt,
      },
    ]);
  },
);

it("explains an early review time in both languages", async () => {
  const invalid = new ApiError("invalid", 400, {
    field: "reviewAt",
    reason: "digitalEmployeeReviewTime",
  });
  expect(errorText(invalid, i18n.t)).toContain("at or after the sample time");
  await changeLanguage("zh-CN", false);
  expect(errorText(invalid, i18n.t)).toBe("复查时间不能早于样本时间。");
});

it("shows the Chinese proposal and preserves a verified zero shortfall", async () => {
  await changeLanguage("zh-CN", false);
  api.read.mockResolvedValue({
    items: [
      {
        id: 8,
        dutyId: 53,
        employeeName: "Mira",
        source: "order",
        version: 2,
        objectRef: "SO-217",
        sample: "F03",
        observedAt: employee.createdAt,
        action: "check_complete",
        reason: "check_confirmed",
        gap: 0,
        reviewed: false,
      },
    ],
    total: 1,
  });
  mount("/digital-employees/items");
  const row = within(await screen.findByRole("row", { name: /SO-217/ }));
  expect(screen.getByText("已记录到期复查")).toBeVisible();
  expect(row.getByText("8")).toBeVisible();
  expect(row.getByText("53")).toBeVisible();
  expect(row.getByText("核查完成")).toBeVisible();
  expect(row.getByText("0")).toBeVisible();
  expect(row.getByText(/尚未发货/)).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});

it("distinguishes a review with no progress from a late snapshot in the activity log", async () => {
  const record = {
    dutyId: 53,
    employeeName: "Mira",
    source: "order",
    version: 2,
    objectRef: "SO-217",
    itemId: 8,
    sample: "F01",
    observedAt: employee.createdAt,
    createdAt: "2026-12-29T06:00:00Z",
  };
  api.read.mockResolvedValue({
    items: [
      {
        ...record,
        id: 19,
        eventKey: "sample-A",
        action: "review",
        reason: "no_update",
      },
      {
        ...record,
        id: 20,
        eventKey: "sample-B",
        action: "ignore",
        reason: "late",
      },
    ],
    total: 2,
  });
  mount("/digital-employees/records");
  const review = await screen.findByRole("row", { name: /sample-A/ });
  expect(within(review).getByText("8")).toBeVisible();
  expect(within(review).getByText("53")).toBeVisible();
  expect(within(review).queryByText("19")).toBeNull();
  expect(within(review).getByText("Manual review")).toBeVisible();
  expect(within(review).getByText(/no new progress/)).toBeVisible();
  const late = screen.getByRole("row", { name: /sample-B/ });
  expect(within(late).getByText("No action")).toBeVisible();
  expect(within(late).getByText(/Late snapshot/)).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});
