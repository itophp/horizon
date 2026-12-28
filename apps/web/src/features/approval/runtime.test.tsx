import { StrictMode } from "react";
import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { i18n } from "@/i18n";
import { chooseOption } from "@/test/choose-option";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  references: vi.fn(),
  execute: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 7 },
    permissions: api.permissions,
  }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  approvalTemplateReferences: api.references,
  runtimeApplication: async () => definition,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
const catalog = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const definition = catalog.find((app) => app.id === "approval");
if (!definition) throw new Error("Missing approval application");
const navigation = runtimeNavigationFixture([definition]);
const template = {
  id: 42,
  templateCode: "equipment",
  title: "Equipment",
  revision: 7,
  publicationStatus: "changed",
  publishedVersion: 3,
  hasUnpublishedChanges: true,
};
const fields = [
  { key: "purpose", type: "text", label: "Purpose", required: true },
];
const request = {
  id: "request-a",
  instanceId: "request-a",
  templateCode: "equipment",
  title: "Equipment",
  version: 3,
  submittedAt: "2026-01-02T12:30:00Z",
  externalNo: "W-211",
  submissionStatus: "accepted",
  businessStatus: "pending",
  syncStatus: "synced",
};
const submittedRequest = { ...request, groupName: "Office", summary: [] };
const processedRequest = {
  ...submittedRequest,
  applicantId: 42,
  applicantName: "Morgan",
  applicantCode: "morgan",
  firstSeenAt: "2026-01-02T12:31:00Z",
  processedAt: "2026-01-02T12:46:00Z",
  myStatus: "approved",
  summary: [{ label: "Purpose", value: "Field research" }],
};

beforeEach(async () => {
  await i18n.changeLanguage("en");
  api.references.mockReset();
  api.permissions = [];
  api.read
    .mockReset()
    .mockImplementation(async (name: string, input: { box?: string }) => {
      switch (name) {
        case "navigation.menu.read":
          return navigation;
        case "approval.template.list":
          return { items: [template] };
        case "approval.inbox.list":
          return { items: input.box === "processed" ? [processedRequest] : [] };
        case "approval.inbox.get":
          return {
            ...processedRequest,
            syncedAt: "2026-01-02T12:50:00Z",
            actualActions: [
              {
                status: "approved",
                time: processedRequest.processedAt,
                opinion: "Verified quote",
              },
            ],
          };
        case "approval.template.available":
          return {
            items: [
              {
                id: 17,
                title: "Equipment",
                groupName: "Office",
                icon: "lucide:package-open",
                templateCode: "equipment",
                version: 3,
                fields,
                departments: [{ id: 18, label: "Research" }],
                drafts: [],
              },
              {
                id: 18,
                title: "Travel",
                templateCode: "travel",
                version: 1,
                fields,
                departments: [],
                drafts: [],
              },
            ],
          };
        case "approval.instance.list":
          return {
            items: [
              submittedRequest,
              {
                ...submittedRequest,
                id: "request-b",
                instanceId: "request-b",
                title: "Travel",
                templateCode: "travel",
                externalNo: "",
                submissionStatus: "failed",
              },
            ],
          };
        case "approval.instance.get":
          return {
            ...request,
            applicantId: 7,
            departmentId: 18,
            departmentName: "设计部",
            participantLabels: [{ id: 7, label: "小林" }],
            channelStatus: 1,
            syncedAt: "",
            values: { purpose: "Laptop" },
            fields,
            ccAccountIds: [],
            total: "",
            comments: [],
            attachments: [],
            nodes: [],
          };
        default:
          throw new Error(name);
      }
    });
  api.execute.mockReset().mockResolvedValue({
    status: "succeeded",
    data: {
      revision: 7,
      design: {
        title: "Equipment",
        templateCode: "equipment",
        organizationIds: [],
        fields,
        branches: [],
      },
    },
  });
});
function open(path: string) {
  render(
    <StrictMode>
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
      </I18nextProvider>
    </StrictMode>,
  );
  return userEvent.setup();
}
it("opens one approval menu and shows every personal view without role grants", async () => {
  expect(definition.protocol?.navigation).toMatchObject([
    { pageId: "approval.home", labelKey: "approval:heading" },
  ]);
  open("/approval");
  expect(await screen.findByRole("heading", { name: "Office" })).toBeVisible();
  await waitFor(() => {
    expect(
      screen
        .getByRole("button", { name: "Equipment" })
        .querySelector("svg.lucide-package-open"),
    ).toBeInTheDocument();
    expect(
      screen
        .getByRole("button", { name: "Travel" })
        .querySelector("svg.lucide-clipboard-check"),
    ).toBeInTheDocument();
  });
  expect(screen.getByRole("link", { name: "Start approval" })).toHaveAttribute(
    "aria-current",
    "page",
  );
  for (const name of ["Pending", "Processed", "Copied to me", "Submitted"])
    expect(screen.getByRole("link", { name })).toBeVisible();
  expect(
    screen.queryByRole("link", { name: "Approval management" }),
  ).toBeNull();
  expect(
    screen.queryByRole("button", {
      name: i18n.t("approval:suggestApplication"),
    }),
  ).toBeNull();
  expect(
    api.read.mock.calls.every(([name]) =>
      ["navigation.menu.read", "approval.template.available"].includes(name),
    ),
  ).toBe(true);
});
it.each(["management", "templates", "editor/42", "editor/new"])(
  "rejects direct access to %s without template management rights",
  async (path) => {
    open("/approval/" + path);
    expect(await screen.findByText(i18n.t("runtime:denied"))).toBeVisible();
    expect(
      api.read.mock.calls.every(([name]) => name === "navigation.menu.read"),
    ).toBe(true);
    expect(api.execute).not.toHaveBeenCalled();
  },
);
it("opens only the selected inbox using the fixed box for each route", async () => {
  const user = open("/approval/inbox/pending");
  for (const [name, box] of [
    ["Pending", "pending"],
    ["Processed", "processed"],
    ["Copied to me", "cc"],
  ] as const) {
    if (box !== "pending") await user.click(screen.getByRole("link", { name }));
    expect(await screen.findByRole("heading", { name })).toBeVisible();
    expect(screen.getByRole("link", { name })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(
      api.read.mock.calls
        .filter(([cap]) => cap === "approval.inbox.list")
        .at(-1)?.[1],
    ).toEqual({ box });
    if (box === "processed") {
      expect(screen.getByText("Field research")).toBeVisible();
      expect(
        screen.getByRole("button", { name: /View details/ }),
      ).toBeEnabled();
    }
  }
  expect(
    api.read.mock.calls.every(([name]) =>
      ["navigation.menu.read", "approval.inbox.list"].includes(name),
    ),
  ).toBe(true);
});
it("keeps received details scoped to the original inbox and separate from my requests", async () => {
  const user = open("/approval/inbox/processed");
  await user.click(await screen.findByRole("button", { name: /View details/ }));
  expect(await screen.findByText("Verified quote")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "approval.inbox.get")?.[1],
  ).toEqual({
    instanceId: request.instanceId,
    box: "processed",
  });
  expect(
    api.read.mock.calls.some(([name]) => name === "approval.instance.get"),
  ).toBe(false);
  expect(api.references).not.toHaveBeenCalled();
});
it("uses the authorized inbox for applicant search and keeps the user's decision separate from the overall status", async () => {
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { items: [processedRequest] },
  });
  const user = open("/approval/inbox/processed");
  expect(await screen.findByText("My decision · Approved")).toBeVisible();
  expect(screen.getByText("In review")).toBeVisible();
  const person = screen.getByLabelText("Applicant");
  await chooseOption(user, person, "Morgan · morgan");
  expect(await screen.findByDisplayValue("Morgan · morgan")).toBeVisible();
  expect(api.execute.mock.calls.map((call) => call.slice(0, 3))).toEqual(
    expect.arrayContaining([
      [
        "approval.inbox.list",
        "1.0.0",
        { box: "processed", applicantSearch: "" },
      ],
      ["approval.inbox.list", "1.0.0", { box: "processed", applicantId: 42 }],
    ]),
  );
  expect(api.references).not.toHaveBeenCalled();
  await user.type(screen.getByRole("searchbox"), "research");
  expect(screen.getByText("Field research")).toBeVisible();
  await user.type(screen.getByRole("searchbox"), "zzz");
  expect(screen.getByText("No matching records")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(screen.getByText("Field research")).toBeVisible();
});
it("filters the submission day in the configured zone and clears stale URL filters", async () => {
  const user = open("/approval/instances?from=2026-01-03&to=2026-01-03");
  expect(await screen.findByText("No matching records")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(screen.getByText("Equipment")).toBeVisible();
  expect(screen.getByText("Travel")).toBeVisible();
  await user.click(
    screen.getByRole("button", { name: i18n.t("approval:requestStatus") }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: "Submission failed" }),
  );
  expect(screen.queryByText("Equipment")).toBeNull();
  expect(screen.getByText("Travel")).toBeVisible();
});
it("selects an archived template by group without querying the current catalog", async () => {
  const user = open("/approval/instances");
  await user.click(await screen.findByRole("button", { name: "Template" }));
  const group = await screen.findByRole("menuitem", { name: "Office" });
  await user.keyboard("{End}");
  expect(group).toHaveFocus();
  await user.keyboard("{ArrowRight}");
  const travel = await screen.findByRole("menuitem", {
    name: /Travel\s*travel/,
  });
  await user.keyboard("{End}");
  await waitFor(() => expect(travel).toHaveFocus());
  await user.keyboard("{Enter}");
  expect(await screen.findByRole("button", { name: "Travel" })).toBeVisible();
  expect(screen.queryByText("Equipment")).toBeNull();
  expect(
    api.read.mock.calls.every(([name]) =>
      ["navigation.menu.read", "approval.instance.list"].includes(name),
    ),
  ).toBe(true);
  await user.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(screen.getByText("Equipment")).toBeVisible();
});
it("includes both calendar dates when the user selects a range across midnight", async () => {
  api.read.mockImplementation(async (name: string) =>
    name === "navigation.menu.read"
      ? navigation
      : {
          items: [
            submittedRequest,
            {
              ...submittedRequest,
              instanceId: "late",
              title: "Late",
              submittedAt: "2026-01-02T16:15:00Z",
            },
            {
              ...submittedRequest,
              instanceId: "outside",
              title: "Outside",
              submittedAt: "2026-01-03T16:00:00Z",
            },
          ],
        },
  );
  const user = open("/approval/instances?from=2026-01-02");
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(screen.queryByText("Late")).toBeNull();
  await user.click(screen.getByRole("button", { name: "2026-01-02" }));
  await user.click(
    await screen.findByRole("button", { name: /January 3rd, 2026/ }),
  );
  await user.click(screen.getByRole("button", { name: "Done" }));
  expect(screen.getByText("Equipment")).toBeVisible();
  expect(screen.getByText("Late")).toBeVisible();
  expect(screen.queryByText("Outside")).toBeNull();
});
it("does not substitute submission time for missing CC observations", async () => {
  api.read.mockImplementation(async (name: string) =>
    name === "navigation.menu.read"
      ? navigation
      : {
          items: [
            {
              ...processedRequest,
              myStatus: "cc",
              processedAt: "",
              firstSeenAt: "",
              businessStatus: "approved",
            },
          ],
        },
  );
  const user = open("/approval/inbox/cc?from=2026-01-02");
  expect(await screen.findByText("No matching records")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(screen.getByText(/Time not recorded/)).toBeVisible();
  expect(screen.getByText("Morgan’s Equipment")).toBeVisible();
  expect(screen.getByRole("button", { name: /View details/ })).toBeEnabled();
});
it("adds the management card for a template reader and retains the personal views", async () => {
  api.permissions = ["approval.template.list"];
  const user = open("/approval");
  expect(await screen.findByRole("heading", { name: "Office" })).toBeVisible();
  await user.click(screen.getByRole("link", { name: "Approval management" }));
  const card = await screen.findByRole("button", {
    name: /Template management/,
  });
  expect(
    screen.getByRole("link", { name: "Approval management" }),
  ).toHaveAttribute("aria-current", "page");
  expect(
    api.read.mock.calls.every(([name]) =>
      ["navigation.menu.read", "approval.template.available"].includes(name),
    ),
  ).toBe(true);
  await user.click(card);
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(
    screen.getByRole("link", { name: "Approval management" }),
  ).toHaveAttribute("aria-current", "page");
});
it("opens a template from the Runtime table and resolves the draft using the authorized code", async () => {
  api.permissions = [
    "approval.template.list",
    "approval.template.get",
    "approval.template.create",
  ];
  const user = open("/approval/templates");
  expect(
    await screen.findByRole("columnheader", { name: /Draft revision/ }),
  ).toBeVisible();
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(screen.getByText("Published · Unpublished changes")).toBeVisible();
  expect(screen.getByText("3")).toBeVisible();
  expect(screen.getByRole("button", { name: "New template" })).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Open template" }),
  );
  expect(await screen.findByDisplayValue("Equipment")).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
    "approval.template.get",
    "1.0.0",
    { templateCode: "equipment" },
  ]);
});
it("opens a blank designer from the list without reading a draft", async () => {
  api.permissions = ["approval.template.list", "approval.template.create"];
  const user = open("/approval/templates");
  await user.click(await screen.findByRole("button", { name: "New template" }));
  expect(await screen.findByLabelText("Template name")).toHaveValue("");
  expect(api.execute).not.toHaveBeenCalled();
});
it("keeps direct publication available without granting draft creation", async () => {
  api.permissions = ["approval.template.list", "approval.template.publish"];
  const user = open("/approval/templates");
  await user.click(await screen.findByRole("button", { name: "New template" }));
  expect(await screen.findByRole("button", { name: "Publish" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Save draft" })).toBeDisabled();
});
it("rejects an unlisted template ID before reading a draft", async () => {
  api.permissions = ["approval.template.list", "approval.template.get"];
  open("/approval/editor/999");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("approval:templateChanged"),
  );
  expect(api.execute).not.toHaveBeenCalled();
});
it("does not offer creation or draft access to a list-only reader", async () => {
  api.permissions = ["approval.template.list"];
  open("/approval/templates");
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(screen.queryByRole("button", { name: "New template" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
});
it("combines the URL group and search filters and keeps all authorized group choices", async () => {
  const user = open("/approval/apply?group=Office");
  const group = await screen.findByRole("button", { name: "Office" });
  expect(group).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByRole("button", { name: "Equipment" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "Travel" })).toBeNull();
  await user.type(screen.getByRole("searchbox"), "travel");
  expect(
    screen.getByText(i18n.t("approval:noMatchingTemplates")),
  ).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Ungrouped" }));
  expect(screen.getByRole("button", { name: "Travel" })).toBeVisible();
  await user.clear(screen.getByRole("searchbox"));
  expect(screen.queryByRole("button", { name: "Equipment" })).toBeNull();
  await user.click(screen.getByRole("button", { name: "All" }));
  expect(screen.getByRole("button", { name: "Equipment" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Travel" })).toBeVisible();
});
it("binds the selected published version to the dynamic fields without a second template picker", async () => {
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: {
      requiredKeys: [],
      applicantName: "Alix",
      routeNodes: [],
      templateCc: [],
      additionalCc: [],
    },
  });
  const user = open("/approval/apply");
  expect(await screen.findByRole("heading", { name: "Office" })).toBeVisible();
  expect(screen.getByRole("heading", { name: "Ungrouped" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Travel" })).toBeVisible();
  const search = screen.getByRole("searchbox");
  await user.type(search, "Office");
  expect(screen.queryByRole("button", { name: "Travel" })).toBeNull();
  expect(screen.queryByRole("table")).toBeNull();
  await user.click(await screen.findByRole("button", { name: "Equipment" }));
  expect(await screen.findByLabelText("Purpose")).toBeVisible();
  expect(
    screen.queryByRole("combobox", { name: "Request template" }),
  ).toBeNull();
  expect(screen.getByRole("link", { name: "Start approval" })).toBeVisible();
  expect(await screen.findByText("Alix")).toBeVisible();
  expect(api.execute.mock.calls.map(([name]) => name)).toEqual([
    "approval.draft.evaluate",
  ]);
  expect(screen.getByRole("button", { name: "Save draft" })).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: "Suggest template and values" }),
  ).toBeNull();
});
it("does not silently select another template for an obsolete version", async () => {
  open("/approval/apply/42");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("approval:templateChanged"),
  );
  expect(screen.queryByLabelText("Purpose")).toBeNull();
});
it("binds the current assignment, live route, CC search and confirmed additions on the published form", async () => {
  api.execute.mockImplementation(
    async (
      name: string,
      _: string,
      input: { searchCc?: boolean; additionalCcAccountIds?: number[] },
    ) => {
      const candidate = { id: 57, label: "Morgan", code: "morgan" };
      if (name === "approval.draft.save") {
        return { status: "succeeded", data: { draftId: "d", revision: 1 } };
      }
      return {
        status: "succeeded",
        data: {
          requiredKeys: [],
          applicantName: "Alix",
          approverNodes: [],
          routeNodes: [
            { selector: "direct_supervisor", mode: "single", names: ["Rowan"] },
          ],
          templateCc: [{ id: 43, label: "Casey" }],
          additionalCc: input.additionalCcAccountIds?.includes(candidate.id)
            ? [candidate]
            : [],
          ...(input.searchCc ? { candidates: [candidate] } : {}),
        },
      };
    },
  );
  const user = open("/approval/apply/17");
  expect(
    await screen.findByLabelText("Applicant department"),
  ).toHaveTextContent("Research");
  expect(await screen.findByText("Rowan")).toBeVisible();
  expect(screen.getByText("Casey")).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
    "approval.draft.evaluate",
    "1.0.0",
    { templateCode: "equipment", version: 3, departmentId: 18, values: {} },
  ]);
  await user.click(screen.getByRole("button", { name: "Add CC recipient" }));
  await chooseOption(
    user,
    screen.getByLabelText("Choose a CC recipient"),
    "Morgan · morgan",
  );
  await user.click(screen.getByRole("button", { name: "Confirm recipients" }));
  expect(await screen.findByText("Morgan")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  expect(
    api.execute.mock.calls.find(
      ([name]) => name === "approval.draft.save",
    )?.[2],
  ).toMatchObject({
    departmentId: 18,
    additionalCcAccountIds: [57],
    values: {},
  });
});
it("distinguishes missing assignments from an empty template catalog", async () => {
  api.read.mockImplementation(async (name: string) =>
    name === "navigation.menu.read"
      ? navigation
      : { items: [], noAssignments: true },
  );
  open("/approval/apply");
  expect(
    await screen.findByText(/You have no active department assignment/),
  ).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});
it("distinguishes submission and business status and loads the selected string ID on its detail route", async () => {
  const user = open("/approval/instances");
  expect(await screen.findByText("In review")).toBeVisible();
  expect(screen.getByText(i18n.t("approval:submission.failed"))).toBeVisible();
  await user.type(screen.getByRole("searchbox"), "W-211");
  expect(screen.queryByText("Travel")).toBeNull();
  await user.click(screen.getByRole("button", { name: /View details/ }));
  expect(await screen.findByText("Laptop")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "approval.instance.get")?.[1],
  ).toEqual({ instanceId: "request-a" });
  expect(api.references).not.toHaveBeenCalled();
});
it.each([false, true])(
  "shows projected names without consulting the template directory (directory grant %s)",
  async (directoryGrant) => {
    await i18n.changeLanguage("zh-CN");
    if (directoryGrant) api.permissions.push("approval.template.references");
    open("/approval/instances/request-a");
    expect(await screen.findByText("设计部", { selector: "dd" })).toBeVisible();
    expect(await screen.findByText("小林")).toBeVisible();
    expect(screen.getByRole("region", { name: "审批流程" })).toBeVisible();
    expect(api.references).not.toHaveBeenCalled();
  },
);
