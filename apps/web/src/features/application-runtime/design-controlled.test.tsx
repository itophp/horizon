import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider, useTranslation } from "react-i18next";
import { MemoryRouter } from "react-router";
import type { ReactNode } from "react";
import { chooseOption } from "@/test/choose-option";
import { ApiError } from "@/api/client/request";
import { changeLanguage, i18n } from "@/i18n";
import type {
  RuntimeApplicationV2,
  RuntimeDefinitionReceipt,
  RuntimeDefinitionView,
} from "@/api/generated/runtime";
import { ProtocolPage, type ApplicationV3, type Expression } from "./protocol";
import { RuntimeRouteParams } from "./route-params";
import { ApplicationMessages } from "./application-messages";
import { DesignRequest } from "./design-request";
import { TaskPanel } from "./task-panel";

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
    tenantId: "tenant",
    account: { id: 1 },
    authorizationVersion: 1,
    permissions: api.permissions,
  }),
}));

vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

const prefix = "application.runtime.definition.";
const parent = {
  version: "2.0.7.0",
  revision: 8,
  publishedVersion: "2.0.7.0",
} as RuntimeDefinitionView;
const proof: RuntimeDefinitionReceipt = {
  target: "create",
  status: "completed",
  runId: 34,
  applicationId: "app_demo",
  version: "0.1.0.1",
  parentVersion: "0.1.0.0",
  digest: "exact",
  revision: 2,
  validation: "failed",
  isCurrentProposal: true,
  enabled: false,
  publishedVersion: "",
  diagnostic: "invalid_candidate",
  changes: [],
  additions: [{ section: "pages", id: "records", change: "added" }],
  bindings: [
    {
      ref: "project.list@1.0.0",
      permission: "project.list",
      readOnly: true,
      available: true,
    },
  ],
};
function mount(children: ReactNode, url = "/") {
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={[url]}>{children}</MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}
beforeEach(async () => {
  vi.resetAllMocks();
  await changeLanguage("en", false);
  api.permissions = [
    "assistant:use",
    "orchestration.workflow.run",
    ...[
      "get",
      "list",
      "preview",
      "propose",
      "contracts",
      "validate",
      "diff",
      "inspect",
      "create",
      "compile",
      "receipt",
    ].map((key) => prefix + key),
  ];
  api.execute.mockResolvedValue({ status: "succeeded", data: { runId: 34 } });
});

it("keeps 1.1.0 selectable and pins the reviewed head in a controlled change", async () => {
  const user = userEvent.setup();
  const started = vi.fn();
  mount(
    <DesignRequest
      applicationId="projects"
      parent={parent}
      onStarted={started}
      refresh={vi.fn()}
      canGenerate
    />,
  );
  const workflow = screen.getByRole("combobox", { name: "Design workflow" });
  expect(workflow).toHaveTextContent("1.1.0");
  await chooseOption(user, workflow, /Controlled change/);
  await user.type(
    screen.getByRole("textbox", { name: "Describe the change" }),
    "tasks",
  );
  await user.click(screen.getByRole("button", { name: "Generate proposal" }));
  expect(api.execute).toHaveBeenCalledWith(
    "orchestration.workflow.run",
    "1.0.0",
    {
      flow: "application-runtime-designer",
      version: "1.2.0",
      input: {
        applicationId: "projects",
        baseVersion: parent.version,
        revision: 8,
        request: "tasks",
      },
    },
    expect.any(String),
    expect.any(String),
  );
  expect(started).toHaveBeenCalledWith(34, true);
});
it("requires a confirmed slug and reuses the same start key after a lost response", async () => {
  const user = userEvent.setup();
  api.execute.mockRejectedValueOnce(new Error("disconnected"));
  mount(
    <DesignRequest
      applicationId="new"
      onStarted={vi.fn()}
      refresh={vi.fn()}
      canGenerate
    />,
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Design workflow" }),
    /Controlled creation/,
  );
  await user.type(
    screen.getByRole("textbox", { name: "Describe the change" }),
    "new table",
  );
  const submit = screen.getByRole("button", { name: "Generate proposal" });
  await user.click(submit);
  expect(api.execute).not.toHaveBeenCalled();
  await user.type(
    screen.getByRole("textbox", { name: /Confirm the application URL slug/ }),
    "portfolio",
  );
  await user.click(submit);
  await user.click(submit);
  expect(api.execute).toHaveBeenCalledTimes(2);
  const [first, second] = api.execute.mock.calls;
  expect(first[2]).toEqual({
    flow: "application-runtime-creator",
    version: "1.0.0",
    input: { slug: "portfolio", request: "new table" },
  });
  expect(second[3]).toEqual(first[3]);
});
it("lists missing design authority without requesting publication rights", async () => {
  api.permissions = api.permissions.filter(
    (code) => code !== prefix + "receipt",
  );
  const user = userEvent.setup();
  mount(
    <DesignRequest
      applicationId="new"
      onStarted={vi.fn()}
      refresh={vi.fn()}
      canGenerate
    />,
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Design workflow" }),
    /Controlled creation/,
  );
  expect(screen.getByText(prefix + "receipt")).toBeVisible();
  expect(screen.queryByText(prefix + "publish")).toBeNull();
  expect(
    screen.getByRole("button", { name: "Generate proposal" }),
  ).toBeDisabled();
});
it("keeps a negative historical verdict after successful revalidation, showing all unpublished additions", async () => {
  const user = userEvent.setup();
  api.read.mockImplementation(async (name) =>
    name === prefix + "receipt" ? proof : { valid: true, code: "" },
  );
  mount(<TaskPanel controlled runId={34} />);
  expect(await screen.findByText(/Validation at save failed/)).toBeVisible();
  await user.click(screen.getByRole("button", { name: /All additions/ }));
  expect(await screen.findByText(/records/)).toBeVisible();
  await user.click(
    screen.getByRole("button", { name: "Check this version now" }),
  );
  expect(await screen.findByText("Definition validation passed")).toBeVisible();
  expect(screen.getByText(/Validation at save failed/)).toBeVisible();
  expect(api.read.mock.calls.map((row) => row[0])).toEqual([
    prefix + "receipt",
    prefix + "validate",
  ]);
  expect(api.read.mock.calls[1][1]).toEqual({
    applicationId: "app_demo",
    version: "0.1.0.1",
  });
});
it("refreshes a superseded proposal by run and never promotes missing proof", async () => {
  const user = userEvent.setup();
  api.read.mockResolvedValue({
    ...proof,
    validation: "unverified",
    diagnostic: "missing_validation",
    isCurrentProposal: false,
    enabled: true,
  });
  mount(<TaskPanel controlled runId={34} />);
  expect(await screen.findByText(/superseded/)).toBeVisible();
  expect(screen.getByText(/No historical validation/)).toBeVisible();
  expect(
    screen.queryByRole("link", { name: "Review current proposal" }),
  ).toBeNull();
  await user.click(screen.getByRole("button", { name: "Refresh receipt" }));
  await waitFor(() => expect(api.read).toHaveBeenCalledTimes(2));
  expect(
    api.read.mock.calls.every(
      ([name, input]) => name === prefix + "receipt" && input.runId === 34,
    ),
  ).toBe(true);
});
it("keeps a saved candidate reviewable after an interrupted validation", async () => {
  api.read.mockResolvedValue({
    ...proof,
    status: "failed",
    validation: "unverified",
    diagnostic: "context_changed",
  });
  mount(<TaskPanel controlled runId={34} />);
  expect(
    await screen.findByText(/catalog changed after the save/),
  ).toBeVisible();
  expect(screen.getByText(/No historical validation/)).toBeVisible();
  expect(
    screen.getByRole("link", { name: "Review current proposal" }),
  ).toHaveAttribute("href", "/applications/design/app_demo?designRun=34");
  expect(screen.queryByText(/Validation at save passed/)).toBeNull();
  expect(api.execute).not.toHaveBeenCalled();
});
it("removes cached roles and task status when a refresh loses permission", async () => {
  const user = userEvent.setup();
  api.permissions.push("identity.roles.read");
  let requests = 0;
  api.read.mockImplementation(async (name) => {
    if (name === prefix + "receipt" && ++requests <= 2) return proof;
    if (name === "identity.roles.read" && requests === 1) {
      return {
        items: [
          {
            name: "Project reviewers",
            status: "active",
            grants: [
              { permission: "project.list", effect: "allow", scope: "OWN" },
            ],
          },
        ],
      };
    }
    throw new ApiError("forbidden", 403);
  });
  mount(<TaskPanel controlled runId={34} />);
  expect(await screen.findByText(/Project reviewers/)).toBeVisible();
  const refresh = screen.getByRole("button", { name: "Refresh receipt" });
  await user.click(refresh);
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.queryByText(/Project reviewers/)).toBeNull();
  expect(screen.getByText(/Workflow ·/)).toBeVisible();
  await user.click(refresh);
  await waitFor(() => expect(screen.queryByText(/Workflow ·/)).toBeNull());
  expect(screen.queryByText(/app_demo/)).toBeNull();
  expect(screen.getByRole("alert")).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});
it("shows a gap only and never writes or previews a candidate", async () => {
  api.read.mockResolvedValue({
    ...proof,
    status: "failed",
    diagnostic: "missing_template",
    applicationId: "",
    version: "",
    digest: "",
  });
  mount(<TaskPanel controlled runId={34} />);
  expect(await screen.findByText(/parseable template/)).toBeVisible();
  expect(screen.queryByText(/Preview this version/)).toBeNull();
  expect(api.execute).not.toHaveBeenCalled();
});
it("isolates translated labels across a preview and a live definition", () => {
  const key = "app_demo_local:table.title";
  const app = (en: string) =>
    ({
      id: "app_demo",
      messages: [{ key, en, zhCN: "清单" }],
    }) as RuntimeApplicationV2;
  function Label() {
    const { t } = useTranslation();
    return <span>{t(key)}</span>;
  }
  mount(
    <>
      <ApplicationMessages application={app("Candidate")}>
        <Label />
      </ApplicationMessages>
      <ApplicationMessages application={app("Published")}>
        <Label />
      </ApplicationMessages>
    </>,
  );
  expect(screen.getByText("Candidate")).toBeVisible();
  expect(screen.getByText("Published")).toBeVisible();
  expect(i18n.exists(key)).toBe(false);
});

function mountTaskView() {
  const expr = (args: Partial<Expression>): Expression => ({
    kind: "",
    path: "",
    literal: "",
    items: [],
    fields: [],
    ...args,
  });
  const path = (path: string) => expr({ kind: "path", path });
  const value = (s: string) =>
    expr({ kind: "literal", literal: JSON.stringify(s) });
  const permission = "project.task.list";
  const visible = expr({
    kind: "in",
    items: [value(permission), path("context.permissions")],
  });
  const protocol: ApplicationV3 = {
    schemaVersion: "3.0",
    runtimeCompatibility: "3.0",
    id: "projects",
    version: "2.0.7",
    source: "com.horizon.projects",
    labelKey: "projects:title",
    route: "/projects",
    permission: "project.get",
    pages: [
      {
        schemaVersion: "3.0",
        layoutVersion: "1.1",
        id: "project.detail",
        route: "/projects/:id",
        titleKey: "projects:name",
        permission: "project.get",
        root: {
          type: "layout",
          layout: {
            id: "root",
            kind: "stack",
            props: {},
            children: [
              {
                type: "layout",
                layout: {
                  id: "designSection",
                  kind: "stack",
                  props: {},
                  visible,
                  data: [
                    { id: "_design", provider: "design", enabledWhen: visible },
                  ],
                  children: [
                    {
                      type: "component",
                      component: {
                        id: "design",
                        kind: "table-panel",
                        version: "1.0",
                        data: "$_design",
                        props: {
                          panelHeading: {
                            titleKey: "projects_local:design.title",
                          },
                          columns: [
                            {
                              name: "title",
                              labelKey: "projects_local:design.field.title",
                            },
                          ],
                          keyField: "id",
                          rowsPath: "items",
                          totalPath: "total",
                          search: false,
                          serverPage: true,
                          serverSearch: true,
                          pageParam: "design_page",
                          pageSizeParam: "design_pageSize",
                          defaultPageSize: 20,
                        },
                      },
                    },
                  ],
                },
              },
            ],
          },
        },
      },
    ],
    providers: [
      {
        id: "design",
        adapter: "capability",
        capability: { name: permission, version: "1.0.0" },
        permission,
        pagination: "server",
        pageSize: 20,
        keyField: "id",
        labelField: "",
        resultPath: "",
        pollInterval: 0,
        tags: [],
        input: [
          { target: "page", value: path("query.design_page") },
          { target: "pageSize", value: path("query.design_pageSize") },
          { target: "projectId", value: path("route.id") },
          { target: "status", value: value("in_progress") },
        ],
        inputSchema: JSON.stringify({
          type: "object",
          required: ["projectId"],
          properties: {
            projectId: { type: "integer" },
            page: { type: "integer" },
            pageSize: { type: "integer" },
            status: { type: "string", enum: ["in_progress"] },
          },
        }),
        outputSchema: "",
      },
    ],
  };
  const application = {
    id: protocol.id,
    messages: [
      {
        key: "projects_local:design.title",
        en: "Tasks in progress",
        zhCN: "进行中任务",
      },
      {
        key: "projects_local:design.field.title",
        en: "Task summary",
        zhCN: "任务概述",
      },
    ],
  } as RuntimeApplicationV2;
  return mount(
    <ApplicationMessages application={application}>
      <RuntimeRouteParams.Provider value={{ id: "37" }}>
        <ProtocolPage
          application={protocol}
          page={protocol.pages[0]}
          readOnly
        />
      </RuntimeRouteParams.Provider>
    </ApplicationMessages>,
    "/projects/37?page=7&pageSize=10&status=done",
  );
}

it("pages a read-only design view independently of the original list and renders its own labels", async () => {
  const user = userEvent.setup();
  api.permissions.push("project.get", "project.task.list");
  api.read.mockImplementation(async (_, input) => ({
    items: [
      { id: 1, title: input.page === 2 ? "Second result" : "First result" },
    ],
    total: 21,
  }));
  mountTaskView();
  expect(await screen.findByText("First result")).toBeVisible();
  expect(
    screen.getByRole("heading", { name: "Tasks in progress" }),
  ).toBeVisible();
  expect(screen.getByText("Task summary")).toBeVisible();
  expect(screen.getByText("Showing 1–20 of 21")).toBeVisible();
  const filter = { projectId: 37, status: "in_progress", pageSize: 20 };
  expect(api.read).toHaveBeenCalledWith(
    "project.task.list",
    filter,
    expect.any(AbortSignal),
    "1.0.0",
  );
  const next = screen.getByRole("link", { name: "Next" });
  expect(next.getAttribute("href")).toContain(
    "page=7&pageSize=10&status=done&design_page=2",
  );
  await user.click(next);
  expect(await screen.findByText("Second result")).toBeVisible();
  expect(screen.getByText("Showing 21–21 of 21")).toBeVisible();
  expect(api.read).toHaveBeenLastCalledWith(
    "project.task.list",
    { ...filter, page: 2 },
    expect.any(AbortSignal),
    "1.0.0",
  );
  expect(api.execute).not.toHaveBeenCalled();
});

it("does not request an optional design view when only the detail grant is present", () => {
  api.permissions.push("project.get");
  mountTaskView();
  expect(screen.queryByText("Tasks in progress")).toBeNull();
  expect(api.read).not.toHaveBeenCalled();
  expect(api.execute).not.toHaveBeenCalled();
});
