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
  "recognize",
  "issueSupplement",
  "open",
  "reload",
  "preview",
  "submit",
  "cancel",
  "confirm",
  "provision",
  "prepare",
  "extract",
  "options",
  "jobOptions",
  "gradeOptions",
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
    history: [] as { event: string; at: string; revision: number }[],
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
it("keeps manual job titles until the user chooses a catalog entry and saves its authorized name and key", async () => {
  const data = record("draft");
  data.registration.groups.push({
    key: "appointment",
    fields: ["job", "grade"],
  });
  session.permissions.push(
    "hr.onboarding.save",
    "hr.job.options",
    "hr.grade.options",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((event, _, options) => {
    if (event === "jobOptions" || event === "gradeOptions") {
      options?.onResult?.({
        items: [
          event === "gradeOptions"
            ? { id: 21, code: "P2", label: "Intermediate", active: true }
            : { id: 32, code: "OPS02", label: "Technician", active: true },
        ],
      });
    }
    if (event === "save") options?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(data, emit);
  await user.click(screen.getByRole("tab", { name: "Assignment and arrival" }));
  expect(await screen.findByLabelText(/Job \(approval required\)/)).toHaveValue(
    "Operator",
  );
  await user.click(
    screen.getByRole("button", { name: "Choose Job from catalog" }),
  );
  expect(screen.getByText(/Keeps “Operator”/)).toBeVisible();
  const job = screen.getByRole("combobox", {
    name: /Job \(approval required\)/,
  });
  await user.type(job, "Tech");
  await waitFor(() =>
    expect(emit).toHaveBeenCalledWith(
      "jobOptions",
      { search: "Tech", ids: [] },
      expect.any(Object),
    ),
  );
  await user.click(
    await screen.findByRole("option", { name: "Technician · OPS02" }),
  );
  await user.click(screen.getByRole("combobox", { name: "Grade" }));
  await user.click(
    await screen.findByRole("option", { name: "Intermediate · P2" }),
  );
  expect(emit).toHaveBeenCalledWith(
    "gradeOptions",
    { search: "", ids: [] },
    expect.any(Object),
  );
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "save")?.[1],
    ).toMatchObject({
      profile: {
        job: "Technician",
        jobId: 32,
        grade: "Intermediate",
        gradeId: 21,
      },
    }),
  );
});

it("selects a job and types a grade without sending a grade lookup when only job lookup is granted", async () => {
  const user = userEvent.setup();
  const data = record("draft");
  data.registration.groups.push({
    key: "appointment",
    fields: ["job", "grade"],
  });
  Object.assign(data.profile, { gradeId: 21, grade: "Intermediate" });
  session.permissions.push("hr.onboarding.save", "hr.job.options");
  const emit = vi.fn<RuntimeProps["emit"]>((event, _, options) => {
    if (event === "jobOptions")
      options?.onResult?.({
        items: [{ id: 32, code: "OPS02", label: "Technician", active: true }],
      });
    if (event === "save") options?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(data, emit);
  await user.click(screen.getByRole("tab", { name: "Assignment and arrival" }));
  await user.click(
    screen.getByRole("button", { name: "Choose Job from catalog" }),
  );
  await user.click(screen.getByRole("combobox", { name: /Job/ }));
  await user.click(
    await screen.findByRole("option", { name: "Technician · OPS02" }),
  );
  expect(
    screen.queryByRole("button", { name: "Choose Grade from catalog" }),
  ).toBeNull();
  const grade = screen.getByRole("textbox", { name: "Grade" });
  expect(grade).toHaveValue("Intermediate");
  await user.clear(grade);
  await user.type(grade, "Senior");
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([name]) => name === "save")?.[1],
    ).toMatchObject({
      profile: { job: "Technician", jobId: 32, grade: "Senior" },
    }),
  );
  expect(
    emit.mock.calls.find(([name]) => name === "save")?.[1],
  ).not.toHaveProperty("profile.gradeId");
  expect(emit.mock.calls.map(([name]) => name)).not.toContain("gradeOptions");
});

it("shows an inactive historical selection and removes its reference when changing to a manual title", async () => {
  const user = userEvent.setup();
  const data = record("draft");
  data.registration.groups.push({ key: "appointment", fields: ["job"] });
  Object.assign(data.profile, { jobId: 11 });
  session.permissions.push("hr.onboarding.save", "hr.job.options");
  const emit = vi.fn<RuntimeProps["emit"]>((event, _, options) => {
    if (event === "jobOptions")
      options?.onResult?.({
        items: [
          { id: 11, code: "OPS01", label: "Senior operator", active: false },
        ],
      });
    if (event === "save") options?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(data, emit);
  await user.click(screen.getByRole("tab", { name: "Assignment and arrival" }));
  expect(
    await screen.findByDisplayValue("Senior operator (inactive) · OPS01"),
  ).toBeVisible();
  expect(screen.getByText("Saves as “Operator”")).toBeVisible();
  expect(emit.mock.calls[0]?.[1]).toEqual({
    ids: [11],
    search: "",
  });
  await user.click(screen.getByRole("button", { name: "Type Job manually" }));
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() =>
    expect(
      emit.mock.calls.find(([event]) => event === "save")?.[1],
    ).toMatchObject({ profile: { job: "Operator" } }),
  );
  expect(
    emit.mock.calls.find(([event]) => event === "save")?.[1],
  ).not.toHaveProperty("profile.jobId");
});

it("allows free text without requesting job references when the catalog grant is missing", async () => {
  const data = record("draft");
  data.registration.groups.push({
    key: "appointment",
    fields: ["job", "grade"],
  });
  session.permissions.push("hr.onboarding.save");
  const emit = vi.fn<RuntimeProps["emit"]>();
  setup(data, emit);
  const user = userEvent.setup();
  await user.click(screen.getByRole("tab", { name: "Assignment and arrival" }));
  expect(await screen.findByLabelText("Grade")).toBeEnabled();
  expect(screen.queryByRole("combobox")).not.toBeInTheDocument();
  expect(emit).not.toHaveBeenCalled();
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
it("keeps the cancellation reason in the dossier when the record has changed", async () => {
  session.permissions.push("hr.onboarding.cancel");
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((_, __, options) =>
    options?.onError?.("conflict"),
  );
  setup(record("draft"), emit);
  await user.click(screen.getByRole("tab", { name: "Approval and arrival" }));
  await user.click(screen.getByRole("button", { name: "Cancel onboarding" }));
  const dialog = within(await screen.findByRole("dialog"));
  const reason = dialog.getByRole("textbox", { name: "Reason" });
  await user.type(reason, "Declined");
  await user.click(dialog.getByRole("button", { name: "Cancel onboarding" }));
  expect(await dialog.findByRole("alert")).toBeVisible();
  expect(reason).toHaveValue("Declined");
  expect(emit).toHaveBeenCalledTimes(1);
  expect(emit.mock.calls[0][0]).toBe("cancel");
  expect(emit.mock.calls[0][1]).toEqual({
    id: "example-hire",
    revision: 7,
    reason: "Declined",
    requestId: expect.any(String),
  });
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
it("fills editable fields before creation, never takes the department from AI and shows a local code", async () => {
  session.permissions.push(
    "hr.onboarding.create",
    "hr.directory.options",
    "hr.resume.recognize",
    "hr.document.upload",
    "file.upload",
    "assistant:use",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "recognize")
      o?.onResult?.({
        contacts: { mobile: "13900000000" },
        items: [
          {
            group: "personal",
            values: { name: "Name from resume", departmentId: "5" },
            evidence: "Resume name",
            page: 1,
          },
          {
            group: "education",
            values: { school: "School A" },
            evidence: "School A",
            page: 2,
          },
        ],
      });
    if (name === "options")
      o?.onResult?.({ items: [{ id: 4, label: "Production", code: "OPS" }] });
    if (name === "create")
      o?.onResult?.({
        id: "created",
        revision: 1,
        supplementExpiresAt: "2027-01-01T00:00:00Z",
      });
  });
  setup(record(), emit, "intake");
  await user.click(screen.getByRole("button", { name: "New hire" }));
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByText(/Each PDF page is sent as an image/)).toBeVisible();
  await user.upload(
    await screen.findByLabelText("Upload resume"),
    new File(["test"], "resume.pdf", { type: "application/pdf" }),
  );
  const name = await screen.findByDisplayValue("Name from resume");
  expect(screen.getByDisplayValue("13900000000")).toBeVisible();
  await user.click(
    screen.getByRole("button", { name: "View extraction sources" }),
  );
  expect(
    await screen.findByText(/Page 2 · AI transcription School A/),
  ).toBeVisible();
  const submit = screen.getByRole("button", { name: "Create hire" });
  expect(submit).toBeDisabled();
  expect(emit.mock.calls.map(([event]) => event)).toEqual(["recognize"]);
  await user.clear(name);
  await user.type(name, "Edited name");
  await user.click(screen.getByRole("combobox", { name: "Hiring department" }));
  await user.click(await screen.findByRole("option", { name: /Production/ }));
  await user.click(submit);
  const code = await screen.findByRole("img", { name: "Onboarding QR code" });
  const payload = emit.mock.calls.find(([event]) => event === "create")?.[1];
  expect(payload).toMatchObject({
    profile: {
      name: "Edited name",
      departmentId: 4,
      mobile: "13900000000",
      education: [{ school: "School A" }],
    },
    resume: { name: "resume.pdf", content: btoa("test") },
    supplementToken: expect.stringMatching(/^[0-9a-f]{64}$/),
  });
  const { toString } = await import("qrcode");
  const svg = await toString(
    window.location.origin +
      "/onboarding/supplement#" +
      (payload as { supplementToken: string }).supplementToken,
    { type: "svg", margin: 4 },
  );
  expect(code).toHaveAttribute(
    "src",
    "data:image/svg+xml," + encodeURIComponent(svg),
  );
  await user.click(
    screen.getByRole("button", { name: "View onboarding details" }),
  );
  expect(emit.mock.calls.at(-1)?.slice(0, 2)).toEqual([
    "open",
    { id: "created" },
  ]);
});
it("leaves the resume unsaved on recognition failure and allows manual entry", async () => {
  session.permissions.push(
    "hr.onboarding.create",
    "hr.directory.options",
    "hr.resume.recognize",
    "hr.document.upload",
    "file.upload",
    "assistant:use",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "recognize") o?.onError?.("ai_attachment_invalid");
    if (name === "options")
      o?.onResult?.({ items: [{ id: 4, label: "Production", code: "OPS" }] });
    if (name === "create")
      o?.onResult?.({
        id: "manual",
        revision: 1,
        supplementExpiresAt: "2027-01-01T00:00:00Z",
      });
  });
  setup(record(), emit, "intake");
  await user.click(screen.getByRole("button", { name: "New hire" }));
  await user.upload(
    await screen.findByLabelText("Upload resume"),
    new File(["scan"], "scan.pdf", { type: "application/pdf" }),
  );
  expect(await screen.findByText(/No record was created/)).toBeVisible();
  expect(emit.mock.calls.map(([event]) => event)).toEqual(["recognize"]);
  await user.click(screen.getByRole("button", { name: "Enter manually" }));
  await user.click(screen.getByRole("combobox", { name: "Hiring department" }));
  await user.click(await screen.findByRole("option", { name: /Production/ }));
  await user.click(screen.getByRole("button", { name: "Create hire" }));
  expect(
    await screen.findByRole("img", { name: "Onboarding QR code" }),
  ).toBeVisible();
  expect(emit.mock.calls.at(-1)?.[1]).toMatchObject({
    profile: { departmentId: 4 },
  });
  expect(emit.mock.calls.at(-1)?.[1]).not.toHaveProperty("resume");
});
it("automatically reviews the employee submission once and requires confirmation to replace the code", async () => {
  session.permissions.push(
    "hr.onboarding.save",
    "hr.onboarding.review",
    "assistant:use",
    "hr.onboarding.issueSupplement",
  );
  const user = userEvent.setup();
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "review")
      o?.onResult?.({
        summary: "Check mobile details",
        reminders: ["Missing certificate"],
      });
    if (name === "issueSupplement")
      o?.onResult?.({
        id: "example-hire",
        revision: 8,
        supplementExpiresAt: "2027-01-01T00:00:00Z",
      });
  });
  const data = record("draft");
  data.history.push({
    event: "hr.onboarding.supplemented",
    at: "2026-12-22T00:00:00Z",
    revision: 7,
  });
  setup(data, emit);
  expect(await screen.findByText("Missing certificate")).toBeVisible();
  expect(emit.mock.calls[0].slice(0, 2)).toEqual([
    "review",
    { id: "example-hire", revision: 7, locale: "en" },
  ]);
  await user.click(
    screen.getByRole("button", { name: "Generate new QR code" }),
  );
  expect(emit).toHaveBeenCalledTimes(1);
  await user.click(
    within(screen.getByRole("dialog")).getByRole("button", {
      name: "Generate new QR code",
    }),
  );
  expect(
    await screen.findByRole("img", { name: "Onboarding QR code" }),
  ).toBeVisible();
  expect(emit.mock.calls[1][1]).toMatchObject({
    id: "example-hire",
    revision: 7,
    supplementToken: expect.stringMatching(/^[0-9a-f]{64}$/),
  });
  expect(emit.mock.calls.map(([event]) => event)).toEqual([
    "review",
    "issueSupplement",
  ]);
});
it("does not send an employee submission to AI without assistant permission", async () => {
  session.permissions.push("hr.onboarding.save", "hr.onboarding.review");
  const data = record("draft");
  data.history.push({
    event: "hr.onboarding.supplemented",
    at: "2026-12-22T00:00:00Z",
    revision: 7,
  });
  const emit = vi.fn<RuntimeProps["emit"]>();
  setup(data, emit);
  expect(await screen.findByText(/AI review is unavailable/)).toBeVisible();
  expect(emit).not.toHaveBeenCalled();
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
    name: "Preview PDF pages",
  });
  await user.click(preview);
  expect(await screen.findByText(message, { exact: false })).toBeVisible();
  expect(preview).toBeEnabled();
  expect(emit.mock.calls.map((v) => v[0])).toEqual(["prepare"]);
});
it("previews PDF pages privately and sends only selected page numbers for extraction", async () => {
  session.permissions.push(
    "assistant:use",
    "hr.onboarding.save",
    "hr.resume.prepare",
    "hr.resume.extract",
  );
  const user = userEvent.setup();
  const data = record("draft");
  data.documents[0].name = "scan.PDF";
  data.registration.groups.push(
    {
      key: "experience",
      multiple: true,
      fields: ["employer", "responsibility"],
    },
    {
      key: "projects",
      multiple: true,
      fields: ["projectName", "role", "description"],
    },
  );
  const job = {
    employer: "Acme",
    responsibility: "Design fixtures\nInspect parts",
  };
  const project = {
    projectName: "New tooling",
    role: "Lead",
    description: "Design the prototype",
  };
  const pages = [
    btoa("front"),
    btoa("private"),
    btoa("back"),
    btoa("continued"),
  ];
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "prepare") o?.onResult?.({ pages, contacts: {} });
    if (name === "extract")
      o?.onResult?.({
        items: [
          {
            group: "personal",
            values: { mobile: "13900000000" },
            evidence: "13900000000",
            page: 1,
          },
          {
            group: "education",
            values: { school: "School B" },
            evidence: "School B",
            page: 3,
          },
          {
            group: "experience",
            values: job,
            evidence: Object.values(job).join("\n"),
            page: 3,
            endPage: 4,
          },
          {
            group: "projects",
            values: project,
            evidence: Object.values(project).join("\n"),
            page: 3,
          },
        ],
      });
    if (name === "save") o?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(data, emit);
  await user.click(screen.getByRole("tab", { name: "Resume and documents" }));
  await user.click(
    screen.getByRole("button", { name: "Extract resume with AI" }),
  );
  await user.click(
    await screen.findByRole("button", { name: "Preview PDF pages" }),
  );
  expect(
    await screen.findByText(/full images of selected pages/),
  ).toBeVisible();
  expect(screen.queryByText(/Only selected text/)).toBeNull();
  expect(
    screen.getByRole("img", { name: "Preview of page 3" }),
  ).toHaveAttribute("src", "data:image/jpeg;base64," + pages[2]);
  await user.click(screen.getByRole("button", { name: "Preview of page 3" }));
  const expanded = await screen.findByRole("dialog", {
    name: "Preview of page 3",
  });
  expect(within(expanded).getByRole("img")).toHaveAttribute(
    "src",
    "data:image/jpeg;base64," + pages[2],
  );
  await user.keyboard("{Escape}");
  await waitFor(() => expect(expanded).not.toBeInTheDocument());
  const send = screen.getByRole("button", {
    name: "Send selected pages and extract",
  });
  const all = screen.getByRole("checkbox", { name: /Select all pages/ });
  await user.click(all);
  expect(send).toBeDisabled();
  await user.click(all);
  await user.click(screen.getByRole("checkbox", { name: "Page 2" }));
  expect(emit.mock.calls.map(([event]) => event)).toEqual(["prepare"]);
  await user.click(send);
  expect(emit.mock.calls[1].slice(0, 2)).toEqual([
    "extract",
    { id: "example-hire", revision: 7, fileId: 9, lines: [1, 3, 4] },
  ]);
  expect(
    await screen.findByText("Page 3 · AI transcription School B"),
  ).toBeVisible();
  expect(screen.getByText(/Pages 3–4 · AI transcription Acme/)).toBeVisible();
  expect(screen.getByText("Keeping current value")).toBeVisible();
  await user.click(screen.getByText("Select all suggestions"));
  await user.click(screen.getByRole("button", { name: "Apply selected (4)" }));
  await user.click(screen.getByRole("tab", { name: "Background" }));
  expect(screen.getByDisplayValue("School B")).toBeVisible();
  expect(screen.getByLabelText("Responsibilities")).toHaveValue(
    job.responsibility,
  );
  expect(screen.getByLabelText("Project name")).toHaveValue(
    project.projectName,
  );
  expect(screen.getByLabelText("Project description")).toHaveValue(
    project.description,
  );
  expect(emit.mock.calls.map(([event]) => event)).toEqual([
    "prepare",
    "extract",
  ]);
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() => expect(emit.mock.calls[2]?.[0]).toBe("save"));
  expect(emit.mock.calls[2][1]).toMatchObject({
    profile: {
      experience: [job],
      projects: [project],
      mobile: data.profile.mobile,
    },
  });
});
it("retains HR projects while editing a supplemented dossier", async () => {
  session.permissions.push("hr.onboarding.save");
  const user = userEvent.setup();
  const data = record("draft");
  data.history.push({
    event: "hr.onboarding.supplemented",
    at: "2026-12-22T00:00:00Z",
    revision: 7,
  });
  data.registration.groups.push({
    key: "projects",
    multiple: true,
    fields: ["start", "end", "projectName", "role", "description"],
  });
  const project = {
    start: "2023-02",
    end: "2023-10",
    projectName: "Pilot",
    role: "Lead",
    description: "Plan\nBuild",
  };
  const saved = { ...data, profile: { ...data.profile, projects: [project] } };
  const emit = vi.fn<RuntimeProps["emit"]>((name, _, o) => {
    if (name === "save") o?.onResult?.({ id: data.id, revision: 8 });
  });
  setup(saved, emit);
  await user.click(screen.getByRole("tab", { name: "Background" }));
  expect(screen.getByLabelText("Project description")).toHaveValue(
    project.description,
  );
  await user.click(
    screen.getByRole("button", { name: "Add Project experience" }),
  );
  await user.type(screen.getAllByLabelText("Project name")[1], "New design");
  await user.click(screen.getByRole("button", { name: "Save details" }));
  await waitFor(() => expect(emit.mock.calls[0]?.[0]).toBe("save"));
  expect(emit.mock.calls[0][1]).toMatchObject({
    profile: { projects: [project, { projectName: "New design" }] },
  });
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
