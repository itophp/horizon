import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import type { ApplicationRuntimeTableColumnsReadOutput } from "@/api/generated/capability-table-columns";
import { changeLanguage, i18n } from "@/i18n";
import { ProtocolRuntimeContext } from "./runtime-context";
import { tableColumnFormula } from "./table-column-formula";
import { useRuntimeTableColumns } from "./table-columns";
import type { ApplicationV3 } from "./types";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  save: vi.fn(),
  execute: vi.fn(),
  feedback: vi.fn(),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeSave: api.save,
  runtimeExecute: api.execute,
  invokeCapability: api.feedback,
}));

const deployed = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as { id: string; protocol: ApplicationV3; metadataVersion: string }[];

const project = deployed.find((item) => item.id === "projects");
if (!project) throw new Error("Project application fixture missing");

const target = {
  applicationId: "projects",
  pageId: "project.detail",
  componentId: "project-tasks",
  metadataVersion: project.metadataVersion,
};
const row = {
  id: 27,
  title: "Prepare release",
  updatedAt: "2026-11-27T00:00:00Z",
};
const base = [{ name: "title", labelKey: "projects:title" }];
const policy = {
  hideable: ["title"],
  formula: { id: "integer" },
  ai: {
    fields: ["title"],
    rowProvider: "task",
    rowInput: "id",
    parent: "$project",
    parentRoute: "id",
    parentField: "projectId",
  },
};

function Fixture({ explicit = true }: { explicit?: boolean }) {
  const state = useRuntimeTableColumns({
    componentId: target.componentId,
    policy: explicit ? policy : undefined,
    readOnly: false,
    route: { id: "8" },
  });
  return (
    <>
      {state.editor(base)}
      {!state.hidden.has("title") && <span>{row.title}</span>}
      {state.grid(new Set([27, 28])).map((column) => (
        <div key={column.id}>
          <strong>
            {column.renderHeader?.([row, { ...row, id: 28 }]) ?? column.header}
          </strong>
          {column.cell?.(row)}
        </div>
      ))}
    </>
  );
}

function show(
  canManageGlobal: boolean,
  explicit = true,
  servedPolicy: ApplicationRuntimeTableColumnsReadOutput["policy"] = policy,
  canSuggest = true,
) {
  const snapshot: ApplicationRuntimeTableColumnsReadOutput = {
    canManageGlobal,
    canGenerate: true,
    canSuggest,
    policy: servedPolicy,
    global: {
      revision: 3,
      hidden: ["title"],
      columns: [
        {
          id: "global/risk",
          name: "Risk",
          kind: "ai",
          output: "label",
          prompt: "Evaluate risk",
          labels: ["High", "Low"],
          unavailable: false,
        },
      ],
    },
    personal: {
      revision: 5,
      hidden: [],
      columns: [
        {
          id: "personal/doubled",
          name: "Doubled ID",
          kind: "formula",
          output: "number",
          formula: "[id] * 2",
          unavailable: false,
          program: [
            { op: "field", value: '"id"' },
            { op: "literal", value: "2" },
            { op: "*", arity: 2 },
          ],
        },
      ],
    },
  };
  api.read.mockResolvedValue(snapshot);
  api.execute.mockResolvedValue({
    status: "succeeded",
    data: { value: "High" },
    invocationId: "generated-column",
  });
  api.feedback.mockResolvedValue({ status: "succeeded" });
  const query = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={query}>
        <ProtocolRuntimeContext.Provider
          value={{
            application: project!.protocol,
            pageId: target.pageId,
            identity: "workspace:account",
            correlationId: "test",
            readOnly: false,
            invocation: { ...target, installationRevision: 1 },
          }}
        >
          <Fixture explicit={explicit} />
        </ProtocolRuntimeContext.Provider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
}

it("shows Manage columns while loading and uses the default server policy without table props", async () => {
  const user = userEvent.setup();
  show(false, false);
  const loadingButton = screen.getByRole("button", { name: "Manage columns" });
  expect(loadingButton).not.toHaveTextContent(/\S/);
  expect(loadingButton).toHaveAttribute("title", "Manage columns");
  expect(await screen.findByText("54")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = await screen.findByRole("dialog");
  expect(
    within(dialog).getByRole("button", { name: "Add formula column" }),
  ).toBeEnabled();
  await user.click(
    within(dialog).getByRole("button", { name: "Add AI column" }),
  );
  expect(within(dialog).getByRole("textbox", { name: "Prompt" })).toBeVisible();
  await user.click(
    within(dialog).getByRole("button", { name: "Remove AI column" }),
  );
  await user.click(within(dialog).getByRole("checkbox", { name: "Risk" }));
  await user.click(
    within(dialog).getByRole("button", { name: "Save columns" }),
  );
  expect(api.save).toHaveBeenCalledWith(
    "application.runtime.tableColumns.savePersonal",
    expect.objectContaining({ ...target, hidden: ["global/risk"] }),
    expect.any(String),
  );
});

it("adds and saves an Agent column without a configured single-record source", async () => {
  const user = userEvent.setup();
  show(false, false, { hideable: ["title"], formula: { id: "integer" } });
  await screen.findByText("54");
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(
    dialog.getByRole("button", { name: "Add formula column" }),
  ).toBeEnabled();
  const addAI = dialog.getByRole("button", { name: "Add AI column" });
  expect(addAI).toBeEnabled();
  await user.click(addAI);
  expect(dialog.getByRole("combobox", { name: "Agent" })).toBeEnabled();
  await user.type(
    dialog.getByRole("textbox", { name: "Column name" }),
    "Health",
  );
  await user.type(
    dialog.getByRole("textbox", { name: "Prompt" }),
    "Check progress",
  );
  await user.click(dialog.getByRole("button", { name: "Save columns" }));
  const saved = JSON.parse(JSON.stringify(api.save.mock.calls[0][1].columns));
  expect(saved.at(-1)).toEqual({
    id: expect.any(String),
    kind: "ai",
    name: "Health",
    output: "text",
    prompt: "Check progress",
  });
});

beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en");
});

const columnDraft = {
  status: "succeeded",
  invocationId: "column-draft",
  data: {
    suggestions: [
      { field: "name", value: "Delivery risk" },
      { field: "output", value: "label" },
      { field: "prompt", value: "Assess risk from status" },
      { field: "labels", value: "High\nLow" },
    ],
  },
};

async function startDraft() {
  const user = userEvent.setup();
  await screen.findByText("54");
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("button", { name: "Add AI column" }));
  await user.click(
    dialog.getByRole("button", { name: "Fill column settings with AI" }),
  );
  const generate = dialog.getByRole("button", { name: "Generate with AI" });
  expect(generate).toBeDisabled();
  await user.type(
    dialog.getByRole("textbox", {
      name: "Describe what this column should show",
    }),
    "Classify delivery risk",
  );
  await user.click(generate);
  return { user, dialog };
}

it("fills only the active AI draft and saves the reviewed settings on demand", async () => {
  show(false);
  api.execute.mockResolvedValueOnce(columnDraft);
  const { user, dialog } = await startDraft();
  expect(api.execute).toHaveBeenCalledWith(
    "application.runtime.tableColumns.suggest",
    "1.0.0",
    { ...target, sourceText: "Classify delivery risk", locale: "en" },
    expect.any(String),
    expect.any(String),
  );
  expect(await dialog.findByDisplayValue("Delivery risk")).toBeVisible();
  expect(
    dialog.getByRole("combobox", { name: "Output type" }),
  ).toHaveTextContent("Label");
  expect(dialog.getByRole("textbox", { name: /Allowed labels/ })).toHaveValue(
    "High\nLow",
  );
  expect(api.save).not.toHaveBeenCalled();
  await user.type(dialog.getByRole("textbox", { name: "Prompt" }), " only");
  await user.click(dialog.getByRole("button", { name: "Save columns" }));
  expect(api.save.mock.calls[0][1].columns.at(-1)).toEqual({
    id: expect.any(String),
    kind: "ai",
    name: "Delivery risk",
    output: "label",
    prompt: "Assess risk from status only",
    labels: ["High", "Low"],
  });
});

it("preserves edits made during generation and discards suggestions on column switch", async () => {
  show(false);
  let complete!: (draft: typeof columnDraft) => void;
  api.execute.mockReturnValueOnce(
    new Promise((resolve) => {
      complete = resolve;
    }),
  );
  const { user, dialog } = await startDraft();
  const name = dialog.getByRole("textbox", { name: "Column name" });
  await user.type(name, "My column");
  complete(columnDraft);
  await dialog.findByText(/Suggested.*Delivery risk/i);
  expect(name).toHaveValue("My column");
  await user.click(dialog.getByRole("button", { name: "Add AI column" }));
  expect(dialog.getByRole("textbox", { name: "Column name" })).toHaveValue("");
  expect(
    dialog.queryByText(/Suggested.*Delivery risk/i),
  ).not.toBeInTheDocument();
});

it("leaves manual column editing available without assistant access", async () => {
  show(false, true, policy, false);
  const user = userEvent.setup();
  await screen.findByText("54");
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("button", { name: "Add AI column" }));
  expect(
    dialog.queryByRole("button", { name: "Fill column settings with AI" }),
  ).toBeNull();
  expect(dialog.getByRole("textbox", { name: "Prompt" })).toBeEnabled();
});

it("can retry a failed draft and fill a text column without a row provider", async () => {
  show(false, false, { hideable: ["title"], formula: { title: "string" } });
  api.execute.mockRejectedValueOnce(new Error("unavailable"));
  const { user, dialog } = await startDraft();
  expect(
    await dialog.findByText("AI request failed. Try again."),
  ).toBeVisible();
  expect(dialog.getByRole("textbox", { name: "Column name" })).toHaveValue("");
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    data: {
      suggestions: [
        { field: "name", value: "Risk summary" },
        { field: "output", value: "text" },
        { field: "prompt", value: "Summarize risks in one sentence" },
      ],
    },
  });
  await user.click(dialog.getByRole("button", { name: "Generate with AI" }));
  expect(await dialog.findByDisplayValue("Risk summary")).toBeVisible();
  expect(dialog.queryByRole("textbox", { name: /Allowed labels/ })).toBeNull();
  expect(api.save).not.toHaveBeenCalled();
});

it("evaluates formula columns and sends the selected identifiers for AI generation", async () => {
  const user = userEvent.setup();
  show(false);
  expect(await screen.findByText("54")).toBeInTheDocument();
  expect(screen.queryByText(row.title)).toBeNull();
  await user.click(screen.getByRole("button", { name: "Generate for Risk" }));
  expect(await screen.findByText("High")).toBeInTheDocument();
  expect(api.execute).toHaveBeenCalledWith(
    "application.runtime.tableColumns.generate",
    "1.0.0",
    {
      ...target,
      columnId: "global/risk",
      revision: 3,
      locale: "en",
      parentId: 8,
      recordId: 27,
    },
    expect.any(String),
    expect.any(String),
  );
  expect(api.feedback).toHaveBeenCalledWith(
    "application.runtime.ai.feedback.record",
    { invocationId: "generated-column", signal: "displayed" },
    expect.any(String),
    "1.0.0",
  );
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).queryByLabelText("Configuration scope")).toBeNull();
  await user.click(within(dialog).getByRole("checkbox", { name: "Risk" }));
  await user.click(
    within(dialog).getByRole("button", { name: "Save columns" }),
  );
  expect(api.save).toHaveBeenCalledWith(
    "application.runtime.tableColumns.savePersonal",
    {
      ...target,
      revision: 5,
      hidden: ["global/risk"],
      columns: [
        {
          id: "doubled",
          name: "Doubled ID",
          kind: "formula",
          output: "number",
          formula: "[id] * 2",
        },
      ],
    },
    expect.any(String),
  );
});

it("lets an authorized editor choose global and restore a hidden base column", async () => {
  const user = userEvent.setup();
  show(true);
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: "Manage columns" }),
    ).toBeEnabled(),
  );
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = await screen.findByRole("dialog");
  const scope = within(dialog).getByRole("combobox", {
    name: "Configuration scope",
  });
  expect(scope).toHaveTextContent("Only me");
  await user.click(scope);
  await user.click(
    await screen.findByRole("option", { name: "Global (workspace)" }),
  );
  expect(scope).toHaveTextContent("Global (workspace)");
  const titleCheckbox = within(dialog).getAllByRole("checkbox")[0];
  expect(titleCheckbox).not.toBeChecked();
  await user.click(titleCheckbox);
  await user.click(
    within(dialog).getByRole("button", { name: "Save columns" }),
  );
  expect(api.save).toHaveBeenCalledWith(
    "application.runtime.tableColumns.saveGlobal",
    expect.objectContaining({ ...target, revision: 3, hidden: [] }),
    expect.any(String),
  );
});

it("evaluates only the selected formula branch and handles empty inputs", () => {
  expect(
    tableColumnFormula(
      [
        { op: "literal", value: "false" },
        { op: "literal", value: "1" },
        { op: "literal", value: "0" },
        { op: "/", arity: 2 },
        { op: "field", value: '"optional"' },
        { op: "literal", value: "3" },
        { op: "COALESCE", arity: 2 },
        { op: "IF", arity: 3 },
      ],
      {},
    ),
  ).toBe(3);
});

it("submits the whole custom column selection once and scopes feedback to the returned cell", async () => {
  show(false);
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    invocationId: "batch",
    data: {
      results: [
        { recordId: 28, status: "succeeded", value: "Low", agentRef: "test@1" },
        {
          recordId: 27,
          status: "succeeded",
          value: "High",
          agentRef: "test@1",
        },
      ],
    },
  });
  await userEvent.setup().click(
    await screen.findByRole("button", {
      name: "Generate for 2 selected rows",
    }),
  );
  expect(await screen.findByText("High")).toBeInTheDocument();
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute).toHaveBeenCalledWith(
    "application.runtime.tableColumns.generate",
    "1.0.0",
    expect.objectContaining({ recordIds: [27, 28] }),
    expect.any(String),
    expect.any(String),
  );
  expect(api.feedback).toHaveBeenCalledWith(
    "application.runtime.ai.feedback.record",
    { invocationId: "batch", recordId: 27, signal: "displayed" },
    expect.any(String),
    "1.0.0",
  );
  const user = userEvent.setup();
  expect(screen.getByText("2 generated · 0 failed · 0 skipped")).toBeVisible();
  api.execute.mockResolvedValueOnce({
    status: "failed",
    errorCode: "forbidden",
  });
  await user.click(
    screen.getByRole("button", { name: "Generate again for Risk" }),
  );
  expect(
    await screen.findByText("1 generated · 1 failed · 0 skipped"),
  ).toBeVisible();
  expect(screen.getByText(i18n.t("admin:errors.forbidden"))).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Generate for Risk" }));
  expect(
    await screen.findByText("2 generated · 0 failed · 0 skipped"),
  ).toBeVisible();
  expect(screen.queryByText(i18n.t("admin:errors.forbidden"))).toBeNull();
});

it("distinguishes an invalid Agent record from a permission failure", async () => {
  show(false);
  api.execute.mockResolvedValueOnce({
    status: "failed",
    errorCode: "invalid",
    issue: { reason: "runtime_ai_tool_record", field: "recordId" },
  });
  await userEvent.setup().click(
    await screen.findByRole("button", {
      name: "Generate for 2 selected rows",
    }),
  );
  expect(
    await screen.findByText(/The Agent must use a record ID/),
  ).toBeVisible();
  expect(screen.getByText("0 generated · 2 failed · 0 skipped")).toBeVisible();
});
