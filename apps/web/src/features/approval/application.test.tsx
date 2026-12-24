import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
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
const instance = {
  instanceId: "i-1",
  title: "Purchase",
  templateCode: "purchase",
  version: 3,
  externalNo: "202612220001",
  submissionStatus: "accepted",
  businessStatus: "pending",
  syncStatus: "pending",
};
const events = [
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
  api.permissions = [
    "assistant:use",
    "file.upload",
    ...[
      "draft.save",
      "draft.get",
      "draft.suggest",
      "instance.preview",
      "instance.submit",
      "instance.list",
      "instance.get",
      "instance.refresh",
      "instance.summarize",
      "attachment.get",
      "attachment.upload",
    ].map((k) => "approval." + k),
  ];
});
function setup(
  values: Record<string, unknown>,
  list = false,
  readOnly = false,
  form: unknown = template,
) {
  const Component = list ? ApprovalInstanceList : ApprovalApplicationForm;
  const emit = vi.fn<RuntimeProps["emit"]>((event, _, options) =>
    options?.onResult?.(values[event]),
  );
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <Component
          readOnly={readOnly}
          props={{}}
          events={[...events, "evaluate"]}
          emit={emit}
          data={{ items: [list ? instance : form] }}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { user: userEvent.setup(), emit };
}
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
  api.permissions.push("approval.draft.evaluate");
  const options = [
    { key: "a", label: "Travel" },
    { key: "b", label: "Shift" },
  ];
  const { user, emit } = setup(
    { evaluate: { requiredKeys: ["proof"] } },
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
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "R&D" }));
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
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "R&D" }));
  await user.type(control("Purpose"), "Equipment");
  await user.click(button("Add item"));
  await user.type(control("Quantity"), "2");
  await user.type(control("Unit price"), "6800.00");
  await user.upload(control("Quote"), new File(["quote"], "quote.pdf"));
  expect(await screen.findByText("quote.pdf")).toBeVisible();
  expect(emit.mock.calls[0][0]).toBe("upload");
  expect(emit.mock.calls[0][1]).toEqual({
    name: "quote.pdf",
    content: btoa("quote"),
    templateCode: "purchase",
    version: 3,
    fieldKey: "quote",
    requestId: expect.any(String),
  });
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(screen.getByText("Management (1/2)")).toBeVisible();
  expect(screen.getByText("Management (2/2)")).toBeVisible();
  expect(screen.getAllByText("quote.pdf")).toHaveLength(2);
  expect(screen.getByText("Total 13600.00")).toBeVisible();
  expect(emit.mock.calls[1][1]).toMatchObject({
    templateCode: "purchase",
    version: 3,
    values: {
      purpose: "Equipment",
      items: [{ rowId: expect.any(String), quantity: 2, unitPrice: "6800.00" }],
      quote: [501],
    },
  });
  await user.click(button("Submit to WeCom"));
  expect(await screen.findByText(/Receipt is unconfirmed/)).toBeVisible();
  expect(emit.mock.calls[3][1]).toEqual({
    draftId: "d",
    expectedRevision: 4,
    previewId: "pv",
    requestId: expect.any(String),
  });
  expect(screen.queryByRole("button", { name: "Submit to WeCom" })).toBeNull();
});
it.each(["file.upload", "approval.attachment.upload"])(
  "disables uploads without %s",
  async (permission) => {
    api.permissions = api.permissions.filter((p) => p !== permission);
    const { user, emit } = setup(response);
    await chooseOption(user, control("Request template"), "Purchase");
    expect(control("Quote")).toBeDisabled();
    expect(emit).not.toHaveBeenCalled();
  },
);
it("requires adoption of AI suggestions, keeps manual data and expires the preview on edit", async () => {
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
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "R&D" }));
  await user.type(control("Purpose"), "Manual");
  await user.type(control("Describe your request"), "Equipment");
  await user.click(button("Suggest template and values"));
  expect(emit.mock.calls.map((c) => c[0])).toEqual(["suggest"]);
  await user.click(button("Fill empty fields only"));
  expect(control("Purpose")).toHaveValue("Manual");
  expect(control("Quantity")).toHaveValue(2);
  await user.click(button("Preview route"));
  expect(await screen.findByText("Alex, Kim")).toBeVisible();
  expect(screen.queryByText("Attachments to send")).toBeNull();
  await user.type(control("Purpose"), "!");
  expect(screen.queryByRole("button", { name: "Submit to WeCom" })).toBeNull();
});
it("keeps attachment sources distinct and reads the refreshed projection", async () => {
  const result = {
    ...instance,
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
    attachments: ["form", "comment"].map((origin) => ({
      id: origin,
      origin,
      sourceRef: origin,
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
  expect(await screen.findByText("Approved cost")).toBeVisible();
  expect(screen.getByText("Please archive")).toBeVisible();
  expect(screen.getByText("Original approver")).toBeVisible();
  expect(screen.getAllByText("Management (1/2)").length).toBeGreaterThan(1);
  expect(screen.getAllByText("Management (2/2)").length).toBeGreaterThan(1);
  expect(screen.getAllByText("Budget review").length).toBeGreaterThan(1);
  expect(screen.getByText(/Route at submission.*Project/)).toBeVisible();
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
  expect(control("Arrival")).toHaveAttribute("type", "datetime-local");
  await user.click(control("Applicant department"));
  await user.click(await screen.findByRole("treeitem", { name: "R&D" }));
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
