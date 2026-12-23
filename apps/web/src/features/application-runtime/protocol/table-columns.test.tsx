import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import type { ApplicationRuntimeTableColumnsReadOutput } from "@/api/generated/capability-table-columns";
import { changeLanguage, i18n } from "@/i18n";
import { ProtocolRuntimeContext } from "./protocol-page";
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
) {
  const snapshot: ApplicationRuntimeTableColumnsReadOutput = {
    canManageGlobal,
    canGenerate: true,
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
          fields: ["title"],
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

it("keeps both add actions visible when the server cannot read AI input fields", async () => {
  const user = userEvent.setup();
  show(false, false, { hideable: ["title"], formula: { id: "integer" } });
  await screen.findByText("54");
  await user.click(screen.getByRole("button", { name: "Manage columns" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(
    dialog.getByRole("button", { name: "Add formula column" }),
  ).toBeEnabled();
  expect(dialog.getByRole("button", { name: "Add AI column" })).toBeDisabled();
  expect(
    dialog.getByRole("button", { name: "Add AI column" }),
  ).toHaveAccessibleDescription(
    "AI columns need a table data source that can read each row.",
  );
});

beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en");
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
  await userEvent
    .setup()
    .click(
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
});
