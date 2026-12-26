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
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { i18n } from "@/i18n";
import { DossierEditor } from "./forms";
import { OnboardingActions } from "./actions";
import { AccountSetup } from "./access";
import type { RuntimeProps } from "./runtime";
import { applySuggestions } from "./contract";

const session = vi.hoisted(() => ({ permissions: [] as string[] }));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant-a",
    account: { id: 23 },
    permissions: session.permissions,
  }),
}));
const events = [
  "create",
  "open",
  "reload",
  "preview",
  "submit",
  "confirm",
  "provision",
  "prepare",
  "extract",
  "options",
  "save",
  "review",
  "download",
  "inspect",
  "upload",
];
function record(status = "ready") {
  return {
    id: "example-hire",
    revision: 7,
    status,
    stage: status === "ready" || status === "approval" ? "submitted" : status,
    profile: {
      name: "Manual name",
      mobile: "13800000000",
      employeeNo: "EMP-001",
      job: "Operator",
      departmentId: 4,
      supervisorId: 5,
    },
    department: "Production",
    supervisor: "Supervisor",
    duplicate: false,
    history: [],
    appointments: [],
    issues: [],
    employee: {
      id: 0,
      accountId: 0,
      state: "none",
      employeeNo: "",
      actualDate: "",
      issue: "",
      activation: 0,
      externalDepartment: 6,
      preflight: "",
    },
    approval: {
      externalNo: "",
      businessStatus: "",
      syncStatus: "",
      reason: "",
      instanceId: "",
    },
    registration: {
      groups: [
        { key: "personal", fields: ["name", "mobile"] },
        { key: "education", multiple: true, fields: ["school", "specialty"] },
      ],
      materials: ["resume"],
      approvalFields: ["name", "job"],
      arrivalFields: ["mobile", "employeeNo"],
    },
    assignments: [{ id: 2, label: "Human resources", code: "HR", main: true }],
    documents: [
      {
        id: 9,
        name: "test.docx",
        category: "resume",
        size: 200,
        verification: "pending",
        uploadedAt: "2026-01-10",
      },
    ],
  };
}
const setup = (
  data: ReturnType<typeof record>,
  emit: RuntimeProps["emit"],
  surface: "dossier" | "intake" | "access" = "dossier",
) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const props = { props: {}, data, events, emit, readOnly: false };
  return render(
    <MemoryRouter>
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          {surface === "intake" ? (
            <OnboardingActions {...props} />
          ) : surface === "access" ? (
            <AccountSetup {...props} />
          ) : (
            <DossierEditor {...props} />
          )}
        </I18nextProvider>
      </QueryClientProvider>
    </MemoryRouter>,
  );
};
beforeEach(async () => {
  await i18n.changeLanguage("en");
  session.permissions = [
    "hr.onboarding.get",
    "hr.onboarding.confirm",
    "hr.provisioning.run",
  ];
});
it("waits for the committed arrival and provisions with the new revision only", async () => {
  const user = userEvent.setup();
  let finish: () => void = () => {
    throw new Error("arrival not started");
  };
  const emit = vi.fn<RuntimeProps["emit"]>(async (name, _, options) => {
    if (name === "confirm")
      await new Promise<void>((done) => {
        finish = () => {
          options?.onResult?.({ id: "example-hire", revision: 8 });
          done();
        };
      });
    if (name === "provision")
      options?.onResult?.({
        id: "example-hire",
        revision: 10,
        state: "complete",
        issue: "",
      });
    return true;
  });
  setup(record(), emit);
  expect(emit).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Confirm arrival" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText("EMP-001")).toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("Actual start date"), {
    target: { value: "2026-02-15" },
  });
  await user.click(dialog.getByRole("button", { name: "Confirm arrival" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(1));
  expect(emit.mock.calls[0][0]).toBe("confirm");
  expect(emit.mock.calls[0][1]).toMatchObject({
    id: "example-hire",
    revision: 7,
    actualDate: "2026-02-15",
  });
  finish();
  await waitFor(() =>
    expect(emit.mock.calls.map((v) => v[0])).toEqual([
      "confirm",
      "provision",
      "reload",
    ]),
  );
  expect(emit.mock.calls[1][1]).toEqual({
    id: "example-hire",
    revision: 8,
    requestId: expect.any(String),
  });
  expect(emit.mock.calls[1][2]?.ephemeral).toBe(true);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});
it("does not provision when confirmation is rejected", async () => {
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((_, __, options) =>
    options?.onError?.("conflict"),
  );
  setup(record(), emit);
  await user.click(screen.getByRole("button", { name: "Confirm arrival" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Actual start date"), {
    target: { value: "2026-02-15" },
  });
  await user.click(dialog.getByRole("button", { name: "Confirm arrival" }));
  await waitFor(() => expect(emit).toHaveBeenCalledTimes(1));
  expect(emit.mock.calls[0][0]).toBe("confirm");
  expect(await dialog.findByRole("alert")).toBeInTheDocument();
});
it.each(["approval", "unknown", "returned", "unverified", "cancelled"])(
  "does not offer arrival while %s",
  (status) => {
    const emit = vi.fn<RuntimeProps["emit"]>();
    setup(record(status), emit);
    expect(
      screen.queryByRole("button", { name: "Confirm arrival" }),
    ).not.toBeInTheDocument();
    expect(emit).not.toHaveBeenCalled();
  },
);
it.each([23, 24])(
  "links only the applicant's own approval without a separate approval grant (applicant %i)",
  (applicantId) => {
    const item = record("approval");
    const approval = {
      ...item.approval,
      instanceId: "hire-1",
      applicantId,
      nodes: [{ name: "HR", names: ["Alex"] }],
    };
    setup({ ...item, approval }, vi.fn());
    expect(screen.getByText("Alex")).toBeVisible();
    const link = screen.queryByRole("link", {
      name: "Open request and comments",
    });
    if (applicantId === 23)
      expect(link).toHaveAttribute("href", "/approval/instances/hire-1");
    else expect(link).toBeNull();
  },
);
it("allows an empty draft followed by working on the private case", async () => {
  session.permissions.push("hr.onboarding.create");
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "create") o?.onResult?.({ id: "created", revision: 1 });
  });
  setup(record(), emit, "intake");
  await user.click(screen.getByRole("button", { name: "New hire" }));
  await user.click(
    await screen.findByRole("button", { name: "Create dossier" }),
  );
  await waitFor(() => expect(emit.mock.calls[1]?.[0]).toBe("open"));
  expect(emit.mock.calls[0][1]).toMatchObject({ profile: {} });
  expect(emit.mock.calls[1][1]).toEqual({ id: "created" });
});
it.each([
  ["ai_attachment_invalid", "The original is still on file."],
  ["ai_pdf_unavailable", "Ask an administrator to check Poppler"],
])("keeps a failed resume preview manual for %s", async (code, message) => {
  session.permissions.push(
    "assistant:use",
    "hr.onboarding.save",
    "hr.resume.prepare",
    "hr.resume.extract",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((_, __, o) => o?.onError?.(code));
  const data = record("draft");
  data.documents[0].name = "demo.pdf";
  setup(data, emit);
  await user.click(screen.getByRole("tab", { name: "Resume and documents" }));
  await user.click(
    screen.getByRole("button", { name: "Extract resume with AI" }),
  );
  const preview = await screen.findByRole("button", {
    name: "Preview resume text",
  });
  await user.click(preview);
  expect(await screen.findByText(message, { exact: false })).toBeVisible();
  expect(preview).toBeEnabled();
  expect(emit.mock.calls.map((v) => v[0])).toEqual(["prepare"]);
});
it("previews selected lines, preserves manual values and writes only on save", async () => {
  session.permissions.push(
    "assistant:use",
    "hr.onboarding.save",
    "hr.resume.prepare",
    "hr.resume.extract",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "prepare")
      o?.onResult?.({
        lines: ["Model name", "School A", "Omit this line"],
        contacts: {},
      });
    if (name === "extract")
      o?.onResult?.({
        items: [
          {
            group: "personal",
            values: { name: "Model name" },
            evidence: "Model name",
          },
          {
            group: "education",
            values: { school: "School A" },
            evidence: "School A",
          },
        ],
      });
    if (name === "save") o?.onResult?.({ id: "example-hire", revision: 8 });
  });
  setup(record("draft"), emit);
  await user.click(screen.getByRole("tab", { name: "Resume and documents" }));
  await user.click(
    screen.getByRole("button", { name: "Extract resume with AI" }),
  );
  await user.click(
    await screen.findByRole("button", { name: "Preview resume text" }),
  );
  await user.click(await screen.findByText("Omit this line"));
  await user.click(
    screen.getByRole("button", { name: "Send selection and extract" }),
  );
  expect(emit.mock.calls[1][1]).toEqual({
    id: "example-hire",
    revision: 7,
    fileId: 9,
    lines: [1, 2],
  });
  await user.click(await screen.findByText("Select all suggestions"));
  await user.click(screen.getByRole("button", { name: "Apply selected (2)" }));
  expect(emit.mock.calls.map((v) => v[0])).toEqual(["prepare", "extract"]);
  await user.click(screen.getByRole("tab", { name: "Background" }));
  expect(screen.getByDisplayValue("School A")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() => expect(emit.mock.calls[2]?.[0]).toBe("save"));
  expect(emit.mock.calls[2][1]).toMatchObject({
    profile: { name: "Manual name", education: [{ school: "School A" }] },
  });
});
it("records arrival without a directory request when setup is blocked", async () => {
  const user = userEvent.setup();
  const data = record();
  data.employee.preflight = "configuration";
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, options) => {
    if (name === "confirm") options?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(data, emit);
  await user.click(screen.getByRole("button", { name: "Confirm arrival" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/pending setup task/)).toBeInTheDocument();
  fireEvent.change(dialog.getByLabelText("Actual start date"), {
    target: { value: "2026-03-29" },
  });
  await user.click(dialog.getByRole("button", { name: "Confirm arrival" }));
  await waitFor(() =>
    expect(emit.mock.calls.map((c) => c[0])).toEqual(["confirm", "reload"]),
  );
});
it("requires verification of ownership before recovering an uncertain member", async () => {
  session.permissions = ["hr.provisioning.get", "hr.provisioning.run"];
  const user = userEvent.setup();
  const data = record("confirmed");
  data.employee.state = "unknown";
  data.employee.issue = "verifyOwner";
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, options) => {
    if (name === "provision")
      options?.onResult?.({
        id: data.id,
        revision: 8,
        state: "complete",
        issue: "",
      });
  });
  setup(data, emit, "access");
  expect(screen.queryByRole("tab")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Verify WeCom member" }));
  const dialog = within(await screen.findByRole("dialog"));
  const approve = dialog.getByRole("button", { name: "Verify WeCom member" });
  expect(approve).toBeDisabled();
  expect(emit).not.toHaveBeenCalled();
  await user.click(dialog.getByRole("checkbox"));
  await user.click(approve);
  await waitFor(() =>
    expect(emit.mock.calls.map((v) => v[0])).toEqual(["provision", "reload"]),
  );
  expect(emit.mock.calls[0][1]).toMatchObject({
    id: data.id,
    revision: 7,
    verifiedOwnership: true,
  });
});
it("keeps separate education and work rows and skips exact duplicates", () => {
  const result = applySuggestions(
    { name: "Manual", education: [{ school: "One" }] },
    [
      { group: "education", values: { school: "One" }, evidence: "One" },
      { group: "education", values: { school: "Two" }, evidence: "Two" },
      { group: "experience", values: { employer: "Acme" }, evidence: "Acme" },
    ],
  );
  expect(result).toEqual({
    name: "Manual",
    education: [{ school: "One" }, { school: "Two" }],
    experience: [{ employer: "Acme" }],
  });
});
