import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { i18n } from "@/i18n";
import { chooseOption } from "@/test/choose-option";
import { ApprovalApplicationForm } from "./apply";
import { ApprovalInstanceList } from "./instances";
import type { RuntimeProps } from "./runtime-actions";

const api = vi.hoisted(() => ({
  permissions: [] as string[],
  download: vi.fn(),
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: api.permissions,
  }),
}));
vi.mock("@/features/governance/shared", () => ({
  downloadContent: api.download,
}));
const template = {
  id: 1,
  templateCode: "purchase",
  version: 3,
  title: "Purchase",
  fields: [
    { key: "purpose", type: "text", label: "Purpose", required: true },
    {
      key: "items",
      type: "table",
      label: "Items",
      required: true,
      children: [
        { key: "quantity", type: "number", label: "Quantity", required: true },
        {
          key: "unitPrice",
          type: "money",
          label: "Unit price",
          required: true,
        },
      ],
    },
    { key: "quote", type: "file", label: "Quote", required: false },
  ],
  departments: [{ id: 101, label: "R&D" }],
};
const route = {
  requiredKeys: [],
  applicantName: "Rowan",
  routeNodes: [
    {
      name: "Management",
      selector: "supervisor_chain",
      mode: "single",
      names: ["Lee"],
      part: 1,
      parts: 2,
    },
    {
      name: "Management",
      selector: "supervisor_chain",
      mode: "single",
      names: ["Ray"],
      part: 2,
      parts: 2,
    },
  ],
  templateCc: [
    { id: 17, label: "Chris" },
    { id: 18, label: "Drew" },
  ],
  additionalCc: [],
};
const instance = {
  instanceId: "i-1",
  departmentName: "",
  participantLabels: [],
  title: "Purchase",
  templateCode: "purchase",
  version: 3,
  externalNo: "202612220001",
  submissionStatus: "accepted",
  businessStatus: "pending",
  syncStatus: "pending",
};
const events = [
  "evaluate",
  "reload",
  "upload",
  "mine",
  "save",
  "get",
  "preview",
  "submit",
  "explain",
  "summarize",
  "refresh",
  "attachment",
  "suggest",
];
beforeEach(async () => {
  await i18n.changeLanguage("en");
  api.download.mockReset();
  api.permissions = [];
});
function setup(
  values: Record<string, unknown>,
  list = false,
  readOnly = false,
  form: unknown = template,
  actions = events,
) {
  const Component = list ? ApprovalInstanceList : ApprovalApplicationForm;
  const replies: Record<string, unknown> = {
    evaluate: { ...route, routeNodes: [], templateCc: [] },
    ...values,
  };
  const emit = vi.fn<RuntimeProps["emit"]>((event, _, options) =>
    options?.onResult?.(replies[event]),
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <Component
          readOnly={readOnly}
          props={{}}
          events={actions}
          emit={emit}
          data={{ items: [list ? instance : form] }}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { user: userEvent.setup(), emit };
}
it("warns an unlinked applicant without sending the form", async () => {
  const { user, emit } = setup({}, false, false, {
    ...template,
    needsAccountLink: true,
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(screen.getByRole("alert")).toHaveTextContent("not linked to WeCom");
  expect(emit).not.toHaveBeenCalled();
});
it("uses only the department tree supplied by the applicant's template", async () => {
  const { user, emit } = setup({}, false, false, {
    ...template,
    departments: [
      { id: 5, label: "Office", code: "O" },
      { id: 7, label: "Design", parentId: 5, code: "D" },
    ],
  });
  await chooseOption(user, control("Request template"), "Purchase");
  await user.click(control("Applicant department"));
  expect(screen.getByRole("treeitem", { name: "Design · D" })).toHaveAttribute(
    "aria-level",
    "2",
  );
  await user.click(button("Collapse Office"));
  expect(screen.queryByRole("treeitem", { name: "Design · D" })).toBeNull();
  await user.click(button("Expand Office"));
  await user.click(screen.getByRole("treeitem", { name: "Design · D" }));
  expect(control("Applicant department")).toHaveTextContent("Design");
  await user.click(button("Clear Applicant department"));
  expect(button("Preview route")).toBeDisabled();
  expect(emit).not.toHaveBeenCalled();
});
it("updates material requirements and serializes stable choice keys without creating previews", async () => {
  const options = [
    { key: "a", label: "Travel" },
    { key: "b", label: "Shift" },
  ];
  const { user, emit } = setup(
    { evaluate: { ...route, requiredKeys: ["proof"] } },
    false,
    false,
    {
      ...template,
      conditional: true,
      fields: [
        { key: "kind", label: "Kind", type: "single", required: true, options },
        { key: "tags", label: "Tags", type: "multi", required: false, options },
        {
          key: "proof",
          label: "Proof",
          type: "file",
          required: false,
          requiredHint: "Please attach evidence",
        },
      ],
    },
  );
  await chooseOption(user, control("Request template"), "Purchase");
  expect(control("Applicant department")).toHaveTextContent("R&D");
  await chooseOption(user, control("Kind"), "Travel");
  await user.click(screen.getByRole("checkbox", { name: "Shift" }));
  expect(await screen.findByText("Please attach evidence")).toBeVisible();
  await waitFor(() =>
    expect(emit.mock.calls.at(-1)?.[1]).toMatchObject({
      departmentId: 101,
      values: { kind: "a", tags: ["b"] },
    }),
  );
  expect(emit.mock.calls.every((c) => c[0] === "evaluate")).toBe(true);
});
const button = (name: string) => screen.getByRole("button", { name });
const control = (name: string) => screen.getByLabelText(name);
const response = {
  upload: { id: 501 },
  save: { draftId: "d", revision: 4 },
  preview: {
    draftId: "d",
    expectedRevision: 4,
    departmentId: 101,
    previewId: "pv",
    nodes: [{ mode: "any", names: ["Alex", "Kim"] }],
    ccNames: ["Chris"],
    total: "13600.00",
  },
  submit: { instanceId: "i", submissionStatus: "unknown" },
};
it("resolves fixed steps and locked copies before input and only saves confirmed CC additions", async () => {
  const { user, emit } = setup(response);
  const members = [
    { id: 91, label: "Alex", code: "alex" },
    { id: 92, label: "Kim", code: "kim" },
  ];
  emit.mockImplementation((event, payload, options) => {
    if (event === "evaluate") {
      const input = payload as {
        ids?: number[];
        searchCc?: boolean;
        additionalCcAccountIds?: number[];
      };
      options?.onResult?.({
        ...route,
        additionalCc: members.filter((m) =>
          input.additionalCcAccountIds?.includes(m.id),
        ),
        ...(input.searchCc
          ? {
              candidates: members.filter(
                (m) => !input.ids?.length || input.ids.includes(m.id),
              ),
            }
          : {}),
      });
    } else if (event === "save" || event === "preview")
      options?.onResult?.(response[event]);
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(
    screen.queryByRole("button", { name: "Applicant department" }),
  ).toBeNull();
  expect(await screen.findByText("Management (1/2)")).toBeVisible();
  expect(screen.getByText("Management (2/2)")).toBeVisible();
  expect(screen.getByText("Lee")).toBeVisible();
  expect(screen.getByText("Ray")).toBeVisible();
  expect(screen.getByText("Rowan")).toBeVisible();
  const copies = () =>
    within(screen.getByRole("region", { name: "CC recipients" }));
  expect(copies().getByText("Chris")).toBeVisible();
  expect(copies().getByText("Drew")).toBeVisible();
  expect(copies().getAllByText("Template")).toHaveLength(2);
  expect(copies().getAllByRole("button")).toHaveLength(1);
  expect(emit.mock.calls.map(([event]) => event)).toEqual(["evaluate"]);
  expect(emit.mock.calls[0][1]).toEqual({
    templateCode: "purchase",
    version: 3,
    departmentId: 101,
    values: {},
  });
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("Choose a CC recipient"), "Alex · alex");
  await user.click(button("Cancel"));
  expect(copies().queryByText("Alex")).toBeNull();
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("Choose a CC recipient"), "Alex · alex");
  await chooseOption(
    user,
    await screen.findByLabelText("Choose another CC recipient"),
    "Kim · kim",
  );
  await user.click(button("Confirm recipients"));
  expect(screen.queryByRole("button", { name: "Submit to WeCom" })).toBeNull();
  expect(await screen.findByText("Alex")).toBeVisible();
  expect(copies().getByText("Kim")).toBeVisible();
  expect(copies().getAllByText("Added by you")).toHaveLength(2);
  expect(copies().getAllByRole("button")).toHaveLength(1);
  await user.click(button("Save draft"));
  const saves = emit.mock.calls.filter(([event]) => event === "save");
  expect(saves[0][1]).not.toHaveProperty("additionalCcAccountIds");
  expect(saves[1][1]).toEqual({
    draftId: "d",
    expectedRevision: 4,
    templateCode: "purchase",
    version: 3,
    requestId: expect.any(String),
    departmentId: 101,
    values: {},
    additionalCcAccountIds: [91, 92],
  });
  expect(emit.mock.calls.some(([event]) => event === "submit")).toBe(false);
});
it("chooses the main assignment, then re-evaluates restored draft recipients and a changed department", async () => {
  const { user, emit } = setup(
    {
      ...response,
      evaluate: route,
    },
    false,
    false,
    {
      ...template,
      drafts: [response.save],
      departments: [...template.departments, { id: 102, label: "Design" }],
      defaultDepartmentId: 102,
    },
  );
  await chooseOption(user, control("Request template"), "Purchase");
  expect(control("Applicant department")).toHaveTextContent("Design");
  expect(await screen.findByText("Ray")).toBeVisible();
  expect(emit.mock.calls[0][1]).toMatchObject({ departmentId: 102 });
  emit.mockImplementation((event, payload, options) => {
    if (event === "get") {
      options?.onResult?.({
        ...response.save,
        templateCode: template.templateCode,
        version: template.version,
        departmentId: 101,
        values: {},
        additionalCcAccountIds: [88],
      });
    } else if (event === "evaluate") {
      const input = payload as { departmentId: number };
      options?.onResult?.({
        ...route,
        additionalCc: [{ id: 88, label: "Ali" }],
        templateCc:
          input.departmentId === 101
            ? [{ id: 99, label: "Jade" }]
            : route.templateCc,
      });
    }
  });
  await chooseOption(
    user,
    control("Open request draft"),
    "Draft d · revision 4",
  );
  expect(await screen.findByText("Jade")).toBeVisible();
  expect(screen.getByText("Ali")).toBeVisible();
  expect(screen.queryByText("Chris")).toBeNull();
  expect(control("Applicant department")).toHaveTextContent("R&D");
  expect(emit.mock.calls.at(-1)?.[1]).toMatchObject({
    departmentId: 101,
    additionalCcAccountIds: [88],
  });
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "Design" }));
  expect(await screen.findByText("Chris")).toBeVisible();
  expect(screen.queryByText("Jade")).toBeNull();
  expect(screen.getByText("Ali")).toBeVisible();
});
const optionalManager = {
  ...route,
  routeNodes: [
    route.routeNodes[0],
    {
      nodeId: "missing-manager",
      name: "Manager",
      selector: "department_manager",
      mode: "single",
      names: [],
    },
  ],
  approverNodes: [
    { nodeId: "missing-manager", name: "Manager", mode: "single", step: 2 },
  ],
};

it("retains repeated approvers within and across steps and as template and additional copies", async () => {
  const { user, emit } = setup(response, false, false, {
    ...template,
    hasApproverChoices: true,
  });
  const alex = { id: 7, label: "Alex", code: "alex" };
  const review = { nodeId: "lead", name: "Review", mode: "all", step: 1 };
  emit.mockImplementation((event, payload, options) => {
    if (event === "evaluate") {
      const { additionalCcAccountIds = [] } = payload as {
        additionalCcAccountIds?: number[];
      };
      options?.onResult?.({
        ...optionalManager,
        routeNodes: [
          { ...review, selector: "applicant_choice", names: [] },
          optionalManager.routeNodes[1],
        ],
        approverNodes: [review, ...optionalManager.approverNodes],
        templateCc: [alex, alex],
        additionalCc: additionalCcAccountIds.map(() => alex),
        candidates: [alex],
      });
    } else if (event === "save") options?.onResult?.(response.save);
  });
  await chooseOption(user, control("Request template"), "Purchase");
  await chooseOption(
    user,
    await screen.findByLabelText("Select approvers for Review"),
    "Alex · alex",
  );
  await chooseOption(user, control("Add approver to Review"), "Alex · alex");
  await chooseOption(user, control("Add approver to Review"), "Alex · alex");
  const clear = () =>
    screen.getAllByRole("button", {
      name: "Clear Select approvers for Review",
    });
  expect(clear()).toHaveLength(3);
  await user.click(clear()[1]);
  expect(clear()).toHaveLength(2);
  await chooseOption(
    user,
    control("Choose one approver for Manager"),
    "Alex · alex",
  );
  await waitFor(() => expect(button("Add CC recipient")).toBeEnabled());
  await user.click(button("Add CC recipient"));
  await chooseOption(user, control("Choose a CC recipient"), "Alex · alex");
  await chooseOption(
    user,
    control("Choose another CC recipient"),
    "Alex · alex",
  );
  await user.click(button("Confirm recipients"));
  const copies = within(screen.getByRole("region", { name: "CC recipients" }));
  await waitFor(() => expect(copies.getAllByText("Alex")).toHaveLength(4));
  expect(copies.getAllByText("Template")).toHaveLength(2);
  expect(copies.getAllByText("Added by you")).toHaveLength(2);
  expect(button("Preview route")).toBeEnabled();
  await user.click(button("Save draft"));
  expect(
    emit.mock.calls.find(([event]) => event === "save")?.[1],
  ).toMatchObject({
    approverChoices: [
      { nodeId: "lead", accountIds: [7, 7] },
      { nodeId: "missing-manager", accountIds: [7] },
    ],
    additionalCcAccountIds: [7, 7],
  });
});

it("skips an unassigned manager by default and allows one removable replacement", async () => {
  const { user, emit } = setup({
    ...response,
    evaluate: {
      ...optionalManager,
      candidates: [{ id: 7, label: "Alex", code: "alex" }],
    },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  const picker = await screen.findByLabelText(
    "Choose one approver for Manager",
  );
  expect(screen.getByText(i18n.t("approval:route.skipped"))).toBeVisible();
  expect(button("Preview route")).toBeEnabled();
  await chooseOption(user, picker, "Alex · alex");
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  expect(screen.getByText(i18n.t("approval:route.manual"))).toBeVisible();
  expect(screen.queryByLabelText("Add approver to Manager")).toBeNull();
  await user.click(button("Save draft"));
  expect(
    emit.mock.calls.find(([event]) => event === "save")?.[1],
  ).toMatchObject({
    approverChoices: [{ nodeId: "missing-manager", accountIds: [7] }],
  });
  await user.click(button("Clear Choose one approver for Manager"));
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  expect(screen.getByText(i18n.t("approval:route.skipped"))).toBeVisible();
  await user.click(button("Preview route"));
  await screen.findByText("Alex, Kim");
  const saved = emit.mock.calls.filter(([event]) => event === "save");
  expect(saved).toHaveLength(2);
  expect(saved[1][1]).not.toHaveProperty("approverChoices");
});

it("requires an approver when the unassigned manager is the only step", async () => {
  const { user } = setup({
    evaluate: {
      ...optionalManager,
      routeNodes: optionalManager.routeNodes.slice(1),
      candidates: [{ id: 7, label: "Alex", code: "alex" }],
    },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("approval:route.needsApprover"),
  );
  expect(button("Preview route")).toBeDisabled();
  await chooseOption(
    user,
    control("Choose one approver for Manager"),
    "Alex · alex",
  );
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  expect(screen.queryByRole("alert")).toBeNull();
});

it("places invalid copies only in the CC area and keeps them blocking preview", async () => {
  const { user } = setup({
    evaluate: { ...route, templateCc: [], ccIssue: "inactiveParticipant" },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  const flow = within(
    await screen.findByRole("region", { name: "Approval flow" }),
  );
  const copies = within(
    await screen.findByRole("region", { name: "CC recipients" }),
  );
  expect(flow.getAllByRole("listitem")).toHaveLength(4);
  expect(flow.queryByRole("alert")).toBeNull();
  expect(copies.getByRole("alert")).toHaveTextContent(
    i18n.t("approval:route.inactiveCopy"),
  );
  expect(copies.queryByText("No CC recipients")).toBeNull();
  expect(button("Preview route")).toBeDisabled();
});

it("explains a reporting cycle on the relevant step and still allows a draft", async () => {
  const { user, emit } = setup({
    ...response,
    evaluate: {
      ...route,
      routeNodes: [
        route.routeNodes[0],
        {
          ...route.routeNodes[1],
          names: [],
          issue: "supervisorCycle",
          issueDetail: "2",
        },
      ],
    },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("admin:errors.issue.supervisorCycle", { constraint: "2" }),
  );
  expect(screen.getByText("Lee")).toBeVisible();
  expect(screen.getByText("Chris")).toBeVisible();
  expect(button("Preview route")).toBeDisabled();
  await user.click(button("Save draft"));
  expect(
    emit.mock.calls.find(([event]) => event === "save")?.[1],
  ).toMatchObject({ departmentId: 101 });
});
it("resolves a template selected via AI and replaces the conditional path after an edit", async () => {
  api.permissions.push("assistant:use");
  const { user, emit } = setup({
    suggest: {
      templateCode: "purchase",
      version: 3,
      values: { purpose: "Parts" },
    },
    evaluate: {
      ...route,
      routeNodes: [
        {
          name: "Director",
          selector: "account",
          names: ["Casey"],
          mode: "single",
          conditional: true,
        },
      ],
    },
  });
  await user.type(control("Describe your request"), "Equipment");
  await user.click(button("Suggest template and values"));
  await user.click(button("Fill empty fields only"));
  expect(await screen.findByText("Casey")).toBeVisible();
  expect(screen.getByText(i18n.t("approval:rule.matched"))).toBeVisible();
  expect(control("Applicant department")).toHaveTextContent("R&D");
  expect(emit.mock.calls.at(-1)?.[1]).toMatchObject({
    departmentId: 101,
    values: { purpose: "Parts" },
  });
  emit.mockImplementation((event, _, options) => {
    if (event === "evaluate")
      options?.onResult?.({
        ...route,
        routeNodes: [],
        templateCc: [],
        routeIssue: "noMatchingBranch",
      });
  });
  await user.clear(control("Purpose"));
  expect(button("Preview route")).toBeDisabled();
  expect(button("Add CC recipient")).toBeDisabled();
  expect(
    await screen.findByText(i18n.t("approval:route.complete")),
  ).toBeVisible();
  expect(screen.queryByText("Casey")).toBeNull();
  expect(button("Preview route")).toBeDisabled();
  expect(button("Add CC recipient")).toBeDisabled();
  expect(screen.queryByText("Chris")).toBeNull();
});
it("selects several authorized approvers for a matching step and clears the preview when the choice changes", async () => {
  const { user, emit } = setup(response, false, false, {
    ...template,
    conditional: true,
    hasApproverChoices: true,
    departments: [...template.departments, { id: 102, label: "Design" }],
  });
  const candidates = [
    { id: 7, label: "Alex", code: "alex" },
    { id: 9, label: "Kim", code: "kim" },
  ];
  emit.mockImplementation((event, payload, options) => {
    if (event === "evaluate") {
      const input = payload as { nodeId?: string; ids?: number[] };
      options?.onResult?.({
        ...route,
        routeNodes: [
          route.routeNodes[0],
          {
            nodeId: "lead",
            name: "Review",
            mode: "all",
            selector: "applicant_choice",
            names: [],
          },
        ],
        approverNodes: [
          { nodeId: "lead", name: "Review", mode: "all", step: 2 },
        ],
        ...(input.nodeId
          ? {
              candidates: candidates.filter(
                (c) => !input.ids?.length || input.ids.includes(c.id),
              ),
            }
          : {}),
      });
    } else if (event === "save" || event === "preview")
      options?.onResult?.(response[event]);
  });
  await chooseOption(user, control("Request template"), "Purchase");
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "R&D" }));
  const first = await screen.findByLabelText("Select approvers for Review");
  expect(button("Preview route")).toBeDisabled();
  await chooseOption(user, first, "Alex · alex");
  await chooseOption(
    user,
    await screen.findByLabelText("Add approver to Review"),
    "Kim · kim",
  );
  expect(await screen.findByDisplayValue("Kim · kim")).toBeVisible();
  await chooseOption(
    user,
    screen.getByDisplayValue("Alex · alex"),
    "Kim · kim",
  );
  await waitFor(() =>
    expect(screen.getAllByDisplayValue("Kim · kim")).toHaveLength(2),
  );
  await chooseOption(
    user,
    screen.getAllByDisplayValue("Kim · kim")[0],
    "Alex · alex",
  );
  expect(await screen.findByDisplayValue("Alex · alex")).toBeVisible();
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(
    emit.mock.calls.find(([event]) => event === "save")?.[1],
  ).toMatchObject({
    departmentId: 101,
    approverChoices: [{ nodeId: "lead", accountIds: [7, 9] }],
    values: {},
  });
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "Design" }));
  await chooseOption(
    user,
    await screen.findByLabelText("Select approvers for Review"),
    "Alex · alex",
  );
  await chooseOption(
    user,
    await screen.findByLabelText("Add approver to Review"),
    "Kim · kim",
  );
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(
    emit.mock.calls.filter(([event]) => event === "save")[1]?.[1],
  ).toMatchObject({
    draftId: "d",
    expectedRevision: 4,
    departmentId: 102,
    approverChoices: [{ nodeId: "lead", accountIds: [7, 9] }],
  });
  await user.click(
    screen.getAllByRole("button", {
      name: /Clear Select approvers for Review/,
    })[0],
  );
  expect(screen.queryByText("Alex, Kim")).toBeNull();
  expect(emit.mock.calls.some(([event]) => event === "submit")).toBe(false);
});

it("saves exact row values and private files, then submits only the validated preview reference once", async () => {
  const { user, emit } = setup({
    ...response,
    preview: {
      ...response.preview,
      nodes: [
        ...response.preview.nodes,
        {
          name: "Management",
          mode: "single",
          names: ["Lee"],
          part: 1,
          parts: 2,
        },
        {
          name: "Management",
          mode: "single",
          names: ["Ray"],
          part: 2,
          parts: 2,
        },
      ],
      materials: [{ label: "Quote", name: "quote.pdf" }],
    },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(control("Applicant department")).toHaveTextContent("R&D");
  await user.type(control("Purpose"), "Equipment");
  await user.click(button("Add item"));
  await user.type(control("Quantity"), "2");
  await user.type(control("Unit price"), "6800.00");
  await user.upload(control("Quote"), new File(["quote"], "quote.pdf"));
  expect(await screen.findByText("quote.pdf")).toBeVisible();
  expect(emit.mock.calls.find(([name]) => name === "upload")?.[1]).toEqual({
    name: "quote.pdf",
    content: btoa("quote"),
    templateCode: "purchase",
    version: 3,
    fieldKey: "quote",
    requestId: expect.any(String),
  });
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(screen.getByText("Management (1/2)")).toBeVisible();
  expect(screen.getByText("Management (2/2)")).toBeVisible();
  expect(screen.getAllByText("quote.pdf")).toHaveLength(2);
  expect(screen.getByText("Total 13600.00")).toBeVisible();
  const commands = () =>
    emit.mock.calls.filter(([name]) => name !== "evaluate");
  expect(commands()[1][1]).toMatchObject({
    templateCode: "purchase",
    version: 3,
    departmentId: 101,
    values: {
      purpose: "Equipment",
      items: [{ rowId: expect.any(String), quantity: 2, unitPrice: "6800.00" }],
      quote: [501],
    },
  });
  await user.click(button("Submit to WeCom"));
  expect(await screen.findByText(/Receipt is unconfirmed/)).toBeVisible();
  expect(commands().map(([name]) => name)).toEqual([
    "upload",
    "save",
    "preview",
    "submit",
  ]);
  expect(commands()[3][1]).toEqual({
    draftId: "d",
    expectedRevision: 4,
    previewId: "pv",
    requestId: expect.any(String),
  });
  expect(screen.queryByRole("button", { name: "Submit to WeCom" })).toBeNull();
});
it.each(["upload", "save"])(
  "disables uploads if the Runtime projection omits %s",
  async (event) => {
    const { user, emit } = setup(
      response,
      false,
      false,
      template,
      events.filter((e) => e !== event),
    );
    await chooseOption(user, control("Request template"), "Purchase");
    expect(control("Quote")).toBeDisabled();
    expect(emit.mock.calls.every(([name]) => name === "evaluate")).toBe(true);
  },
);
it("requires adoption of AI suggestions, keeps manual data and expires the preview on edit", async () => {
  api.permissions.push("assistant:use");
  const { user, emit } = setup({
    ...response,
    suggest: {
      templateCode: "purchase",
      version: 3,
      values: {
        purpose: "Guess",
        items: [{ rowId: "a", quantity: 2, unitPrice: "6800.00" }],
      },
    },
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(control("Applicant department")).toHaveTextContent("R&D");
  await user.type(control("Purpose"), "Manual");
  await user.type(control("Describe your request"), "Equipment");
  await user.click(button("Suggest template and values"));
  expect(
    emit.mock.calls.map((c) => c[0]).filter((name) => name !== "evaluate"),
  ).toEqual(["suggest"]);
  await user.click(button("Fill empty fields only"));
  expect(control("Purpose")).toHaveValue("Manual");
  expect(control("Quantity")).toHaveValue(2);
  await waitFor(() => expect(button("Preview route")).toBeEnabled());
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(screen.queryByText("Attachments to send")).toBeNull();
  await user.type(control("Purpose"), "!");
  expect(screen.queryByRole("button", { name: "Submit to WeCom" })).toBeNull();
});

const mappedFields = [
  { key: "contact", label: "Contact", type: "phone", required: false },
  { key: "count", label: "Count", type: "number", required: true },
  {
    key: "adjusted",
    label: "Adjusted",
    type: "formula",
    expression: "[count]/3",
    required: false,
  },
  { key: "clock", label: "Correction", type: "punch", required: false },
  {
    key: "lines",
    label: "Changes",
    type: "table",
    required: false,
    children: [
      { key: "schedule", label: "Reschedule", type: "shift", required: false },
      { key: "cost", label: "Cost", type: "money", required: false },
      {
        key: "subtotal",
        label: "Subtotal",
        type: "formula",
        expression: "[cost]*2",
        required: false,
      },
    ],
  },
];
const mappedInputs = {
  count: 5,
  clock: { time: "2026-12-26T08:05" },
  lines: [
    {
      rowId: "a",
      cost: "2.125",
      schedule: { date: "2026-12-27", from: "Day" },
    },
    { rowId: "b", cost: "9" },
  ],
};

it("keeps structured attendance drafts and matches read-only calculations by row ID without posting them", async () => {
  const { user, emit } = setup(
    {
      ...response,
      get: {
        ...response.save,
        templateCode: template.templateCode,
        version: template.version,
        values: mappedInputs,
      },
      evaluate: {
        ...route,
        computedValues: {
          adjusted: "1.67",
          lines: [
            { rowId: "b", subtotal: "18" },
            { rowId: "a", subtotal: "4.25" },
          ],
        },
      },
    },
    false,
    false,
    { ...template, drafts: [response.save], fields: mappedFields },
  );
  await chooseOption(user, control("Request template"), "Purchase");
  await chooseOption(
    user,
    control("Open request draft"),
    "Draft d · revision 4",
  );
  expect(control("Contact")).toHaveAttribute("type", "tel");
  expect(button("Corrected time")).toHaveTextContent("08:05");
  expect(screen.getAllByLabelText("Shift date")[0]).toHaveTextContent(
    "Dec 27, 2026",
  );
  await user.type(control("Contact"), "+1 (555) 012-3456");
  await chooseOption(user, control("Punch type"), "Clock in");
  await user.type(screen.getAllByLabelText("New shift")[0], "Night");
  expect(await screen.findByDisplayValue("1.67")).toHaveAttribute("readonly");
  expect(screen.getAllByLabelText("Subtotal")[0]).toHaveValue("4.25");
  expect(screen.getAllByLabelText("Subtotal")[1]).toHaveValue("18");
  const expected = {
    ...mappedInputs,
    contact: "+1 (555) 012-3456",
    clock: { ...mappedInputs.clock, direction: "in" },
    lines: [
      {
        ...mappedInputs.lines[0],
        schedule: { ...mappedInputs.lines[0].schedule, to: "Night" },
      },
      mappedInputs.lines[1],
    ],
  };
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls.find(([key]) => key === "save")?.[1]).toHaveProperty(
      "values",
      expected,
    ),
  );
  expect(
    emit.mock.calls.filter(([key]) => key === "evaluate").at(-1)?.[1],
  ).toHaveProperty("values", expected);
  await user.click(button("Remove item 1"));
  expect(control("Subtotal")).toHaveValue("");
  expect(await screen.findByDisplayValue("18")).toBe(control("Subtotal"));
  await user.click(button("Clear Correction"));
  await user.type(control("Original shift"), "Late");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(
      emit.mock.calls.filter(([key]) => key === "save")[1]?.[1],
    ).toHaveProperty("values", {
      contact: expected.contact,
      count: 5,
      lines: [{ ...mappedInputs.lines[1], schedule: { from: "Late" } }],
    }),
  );
});

it("reads submitted attendance and computed fields from the saved snapshot including nested entries", async () => {
  await openFlow({
    fields: mappedFields,
    values: {
      contact: "+44 1234",
      adjusted: "1.67",
      clock: {
        time: "2026-12-26T17:32",
        direction: "out",
        reason: "Site visit",
      },
      lines: [
        {
          rowId: "a",
          subtotal: "4.25",
          schedule: {
            date: "2026-12-27",
            from: "Day",
            to: "Night",
            reason: "Coverage",
          },
        },
      ],
    },
    planned: [
      { name: "Review", mode: "single", accountIds: [205], names: ["Lee"] },
    ],
    nodes: [],
  });
  for (const text of [
    "+44 1234",
    "1.67",
    "2026-12-26 17:32",
    "Clock out",
    "Site visit",
    "4.25",
    "2026-12-27",
    "Day",
    "Night",
    "Coverage",
  ])
    expect(screen.getByText(text)).toBeVisible();
});

async function openFlow(detail: Record<string, unknown>) {
  const get = {
    ...instance,
    fields: template.fields,
    values: {},
    ccAccountIds: [],
    comments: [],
    attachments: [],
    ...detail,
  };
  const { user } = setup({ get }, true);
  await user.click(button("View details"));
  return within(await screen.findByRole("region", { name: "Approval flow" }));
}

it("does not label a different participant as a second occurrence of the planned approver", async () => {
  const flow = await openFlow({
    planned: [
      {
        name: "Review",
        mode: "all",
        accountIds: [205, 205],
        names: ["Lee", "Lee"],
      },
    ],
    nodes: [
      {
        id: "n",
        mode: "all",
        participants: [
          { accountId: 205, status: "approved" },
          { accountId: 206, status: "approved", opinion: "Checked" },
        ],
      },
    ],
  });
  expect(flow.getByText(i18n.t("approval:rule.unmatched"))).toBeVisible();
  expect(screen.getAllByText("Review")).toHaveLength(1);
  const record = flow.getByText("Checked").closest("article");
  expect(record).toHaveTextContent("Unidentified member");
  expect(record).not.toHaveTextContent("Lee");
});

it("preserves names on submitted steps and uses the projected labels for actual recipients", async () => {
  const flow = await openFlow({
    participantLabels: [
      { id: 205, label: "Lee (current)" },
      { id: 207, label: "Morgan" },
    ],
    planned: [
      {
        name: "Review",
        mode: "single",
        accountIds: [205],
        names: ["Lee (submitted)"],
      },
    ],
    nodes: [
      {
        id: "first",
        mode: "single",
        participants: [{ accountId: 205, status: "approved" }],
      },
    ],
    ccAccountIds: [205, 207],
  });
  expect(flow.getByRole("article")).toHaveTextContent("Lee (submitted)");
  expect(flow.getByText("Lee (current)")).toBeVisible();
  expect(flow.getByText("Morgan")).toBeVisible();
});
it("pairs reordered opinions by account and preserves repeated approvals and copies", async () => {
  const flow = await openFlow({
    planned: [
      {
        name: "Review",
        mode: "all",
        accountIds: [205, 206, 205],
        names: ["Lee", "Ray", "Lee"],
      },
    ],
    nodes: [
      {
        id: "n",
        mode: "all",
        participants: [
          { accountId: 206, status: "approved", opinion: "Costs" },
          { accountId: 205, status: "approved", opinion: "Quality" },
          { accountId: 205, status: "rejected", opinion: "Delivery" },
        ],
      },
    ],
    ccAccountIds: [206, 206],
  });
  expect(flow.queryByText(i18n.t("approval:rule.unmatched"))).toBeNull();
  const [review, copies] = flow.getAllByRole("listitem");
  expect(within(review).getAllByText("Lee")).toHaveLength(2);
  const record = (text: string) =>
    within(review).getByText(text).closest("article");
  expect(record("Costs")).toHaveTextContent("Ray");
  expect(record("Quality")).toHaveTextContent("Lee");
  expect(record("Delivery")).toHaveTextContent("Lee");
  expect(record("Delivery")).toHaveTextContent("Rejected");
  expect(within(copies).getAllByText("Ray")).toHaveLength(2);
});

it("shows the submitted route without inventing activity before records arrive", async () => {
  const flow = await openFlow({
    planned: [
      { name: "Review", mode: "single", accountIds: [205], names: ["Lee"] },
    ],
    nodes: [],
  });
  expect(flow.getByText("No review activity yet.")).toBeVisible();
  expect(flow.getByRole("listitem")).toHaveTextContent("Lee");
  expect(flow.queryByText("In review")).toBeNull();
});

it("keeps both modes and the recorded time on one step when WeCom reports a single reviewer", async () => {
  const time = "2026-12-26T04:12:00Z";
  const flow = await openFlow({
    planned: [
      { name: "Review", mode: "all", accountIds: [205], names: ["Lee"] },
    ],
    nodes: [
      {
        id: "n1",
        mode: "single",
        participants: [{ accountId: 205, status: "approved", time }],
      },
    ],
  });
  const step = flow.getByRole("listitem");
  expect(step).toHaveTextContent(i18n.t("approval:modes.all"));
  expect(step).toHaveTextContent("WeCom reports Single");
  expect(flow.getByRole("article")).toHaveTextContent("Lee");
  expect(step.querySelector("time")).toHaveAttribute("datetime", time);
});

it("keeps attachment sources distinct and reads the refreshed projection", async () => {
  api.permissions.push("assistant:use");
  const result = {
    ...instance,
    submittedAt: "2026-12-26T03:08:00Z",
    fields: template.fields,
    values: { purpose: "Equipment" },
    total: "13600.00",
    ccAccountIds: [208],
    branchName: "Project",
    planned: [
      {
        name: "Budget review",
        accountIds: [205],
        names: ["Original approver"],
        conditional: true,
        mode: "single",
      },
      {
        name: "Management",
        mode: "single",
        names: ["Lee"],
        accountIds: [206],
        part: 1,
        parts: 2,
      },
      {
        name: "Management",
        mode: "single",
        names: ["Ray"],
        accountIds: [207],
        part: 2,
        parts: 2,
      },
    ],
    nodes: [
      {
        id: "n",
        mode: "single",
        participants: [
          { accountId: 205, status: "approved", opinion: "Approved cost" },
        ],
      },
      {
        id: "n2",
        mode: "single",
        participants: [{ accountId: 206, status: "approved" }],
      },
      {
        id: "n3",
        mode: "single",
        participants: [{ accountId: 207, status: "approved" }],
      },
    ],
    comments: [{ id: "m", authorId: 207, text: "Please archive" }],
    attachments: ["form", "comment", "opinion"].map((origin) => ({
      id: origin,
      origin,
      sourceRef: origin === "opinion" ? "n2/206" : origin,
      name: "quote.pdf",
      available: true,
    })),
  };
  const values = {
    get: result,
    summarize: {
      text: "Awaiting processing",
      evidence: ["status", "nodes[0]"],
    },
    refresh: { instanceId: "i-1", syncStatus: "synced" },
    attachment: {
      name: "quote.pdf",
      mime: "application/pdf",
      contentBase64: "YQ==",
    },
  };
  const { user, emit } = setup(values, true);
  await user.click(button("View details"));
  const flow = within(
    await screen.findByRole("region", { name: "Approval flow" }),
  );
  const definition = (label: string) =>
    screen.getByText(label, { selector: "dt" }).nextElementSibling;
  expect(definition("Approval number")).toHaveTextContent(instance.externalNo);
  expect(definition("Submitted at")?.querySelector("time")).toHaveAttribute(
    "datetime",
    result.submittedAt,
  );
  expect(definition("Purpose")).toHaveTextContent("Equipment");
  expect(flow.getByText("Project")).toBeVisible();
  expect(screen.queryByText(/Route at submission/)).toBeNull();
  const steps = within(flow.getByRole("list")).getAllByRole("listitem");
  expect(steps).toHaveLength(4);
  expect(flow.getByText("Budget review").closest("li")).toBe(steps[0]);
  expect(within(steps[0]).getByText("Original approver")).toBeVisible();
  expect(within(steps[0]).getByText("Approved cost")).toBeVisible();
  expect(within(steps[0]).getByText("Approved")).toBeVisible();
  expect(flow.getByText("Management (1/2)").closest("li")).toBe(steps[1]);
  expect(flow.getByText("Management (2/2)").closest("li")).toBe(steps[2]);
  expect(steps[3]).toHaveTextContent("CC recipients");
  expect(steps[1]).toHaveAttribute("id", "approval-step-1");
  expect(
    screen.getByRole("link", { name: "Management (1/2)" }),
  ).toHaveAttribute("href", "#approval-step-1");
  expect(screen.getByText("Please archive")).toBeVisible();
  expect(screen.getByText("Total 13600.00")).toBeVisible();
  await user.click(
    screen.getAllByRole("button", { name: "Download attachment" })[1],
  );
  expect(emit.mock.calls[1][1]).toEqual({
    instanceId: "i-1",
    attachmentId: "comment",
  });
  await waitFor(() => expect(api.download).toHaveBeenCalledTimes(1));
  result.syncStatus = "synced";
  await user.click(button("Refresh from WeCom"));
  expect(await screen.findByText("Synced")).toBeVisible();
  expect(emit.mock.calls.map((c) => c[0])).toEqual([
    "get",
    "attachment",
    "refresh",
    "get",
    "reload",
  ]);
  await user.click(button("Summarize with AI"));
  expect(await screen.findByRole("link", { name: "Step 1" })).toHaveAttribute(
    "href",
    "#approval-step-0",
  );
});
it("blocks command and AI access when rendered in runtime preview", async () => {
  api.permissions.push("assistant:use");
  const { emit } = setup(response, false, true);
  expect(
    screen.queryByRole("button", { name: "Suggest template and values" }),
  ).toBeNull();
  expect(emit).not.toHaveBeenCalled();
});

it("uses published leave options and keeps instructions out of saved answers", async () => {
  const { user, emit } = setup(response, false, false, {
    ...template,
    departments: [
      { id: 101, label: "R&D", vacations: [{ key: "9", label: "Annual" }] },
    ],
    fields: [
      {
        key: "guide",
        type: "tips",
        label: "Notes",
        required: false,
        hint: "Check dates",
        linkTitle: "More",
        linkURL: "https://example.org/",
      },
      { key: "period", type: "vacation", label: "Leave", required: true },
      { key: "when", type: "datetime", label: "Arrival", required: false },
      { key: "photo", type: "image", label: "Photo", required: false },
    ],
  });
  await chooseOption(user, control("Request template"), "Purchase");
  expect(screen.getByRole("link", { name: "More" })).toHaveAttribute(
    "href",
    "https://example.org/",
  );
  expect(control("Photo")).toHaveAttribute("accept", "image/*");
  expect(button("Arrival")).toHaveAttribute("aria-haspopup", "dialog");
  expect(button("Start time")).toHaveAttribute("aria-haspopup", "dialog");
  expect(button("End time")).toHaveAttribute("aria-haspopup", "dialog");
  await user.click(button("Start time"));
  expect(button("Confirm")).toBeDisabled();
  await user.keyboard("{Escape}");
  expect(control("Applicant department")).toHaveTextContent("R&D");
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Leave category" }),
    "Annual",
  );
  await user.type(control("Duration in seconds"), "3600");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(emit.mock.calls.find(([k]) => k === "save")?.[1]).toMatchObject({
      values: { period: { leaveKey: "9", seconds: 3600 } },
    }),
  );
  expect(emit.mock.calls.find(([k]) => k === "save")?.[1]).not.toHaveProperty(
    "values.guide",
  );
});

it("edits calendar days and wall time in a saved request without shifting zones", async () => {
  const { user, emit } = setup(
    {
      ...response,
      get: {
        ...response.save,
        templateCode: template.templateCode,
        version: template.version,
        values: { day: "2026-12-26", when: "2026-12-26T23:59" },
      },
    },
    false,
    false,
    {
      ...template,
      drafts: [response.save],
      fields: [
        { key: "day", type: "date", label: "Day", required: true },
        { key: "when", type: "datetime", label: "Arrival", required: false },
      ],
    },
  );
  await chooseOption(user, control("Request template"), "Purchase");
  await chooseOption(
    user,
    control("Open request draft"),
    "Draft d · revision 4",
  );
  await user.click(button("Day"));
  await user.click(screen.getByRole("button", { name: /December 27/ }));
  expect(button("Day")).toHaveTextContent("Dec 27, 2026");
  await user.click(button("Arrival"));
  expect(control("Hour")).toHaveTextContent("23");
  expect(control("Minute")).toHaveTextContent("59");
  await user.click(screen.getByRole("button", { name: /December 27/ }));
  await chooseOption(user, control("Hour"), "00");
  await chooseOption(user, control("Minute"), "05");
  await user.click(button("Confirm"));
  expect(button("Arrival")).toHaveTextContent("Dec 27, 2026 00:05");
  await user.click(button("Arrival"));
  await user.click(screen.getByRole("button", { name: /December 28/ }));
  await user.keyboard("{Escape}");
  const saves = () => emit.mock.calls.filter(([event]) => event === "save");
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(saves()[0]?.[1]).toMatchObject({
      values: { day: "2026-12-27", when: "2026-12-27T00:05" },
    }),
  );
  await user.click(button("Arrival"));
  await user.click(button("Clear"));
  await user.click(button("Save draft"));
  await waitFor(() =>
    expect(saves()[1]?.[1]).toHaveProperty("values", { day: "2026-12-27" }),
  );
});
