import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { expect, it, vi } from "vitest";
import { RuntimeRouteParams } from "@/features/application-runtime/route-params";
import { i18n } from "@/i18n";
import { chooseOption } from "@/test/choose-option";
import { ApprovalApplicationForm } from "./apply";
import type { RuntimeProps } from "./runtime-actions";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: [
      "approval.draft.evaluate",
      "approval.draft.save",
      "approval.instance.preview",
    ],
  }),
}));

const route = {
  requiredKeys: [],
  applicantName: "Robin",
  routeNodes: [
    {
      nodeId: "lead",
      selector: "applicant_choice",
      mode: "all",
      name: "Review",
      names: [],
    },
  ],
  approverNodes: [{ nodeId: "lead", name: "Review", mode: "all", step: 1 }],
  templateCc: [{ id: 3, label: "Taylor" }],
  additionalCc: [],
};

const people = [
  { id: 7, label: "Alex", code: "alex" },
  { id: 9, label: "Kim", code: "kim" },
];

async function setup() {
  await i18n.changeLanguage("en");
  const evaluate = vi.fn<RuntimeProps["emit"]>((_, payload, options) => {
    const input = payload as { nodeId?: string; ids?: number[] };
    options?.onResult?.({
      ...route,
      ...(input.nodeId && {
        candidates: people.filter(
          (p) => !input.ids?.length || input.ids.includes(p.id),
        ),
      }),
    });
  });
  const template = {
    id: 1,
    templateCode: "purchase",
    version: 3,
    title: "Purchase",
    fields: [{ key: "note", type: "text", label: "Note", required: false }],
    departments: [
      { id: 101, label: "Design" },
      { id: 102, label: "Office" },
    ],
    defaultDepartmentId: 101,
    hasApproverChoices: true,
  };
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <RuntimeRouteParams.Provider value={{ versionId: "1" }}>
          <ApprovalApplicationForm
            props={{}}
            readOnly={false}
            data={{ items: [template] }}
            events={["evaluate", "save", "preview"]}
            emit={evaluate}
          />
        </RuntimeRouteParams.Provider>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const user = userEvent.setup();
  const first = await screen.findByLabelText("Select approvers for Review");
  const preview = screen.getByRole("button", { name: "Preview route" });
  return { user, evaluate, first, preview };
}

it("keeps the timeline, CCs and selected names mounted across selections and field edits", async () => {
  const { user, first, preview, evaluate } = await setup();
  const applicant = screen.getByText("Robin");
  const copy = screen.getByText("Taylor");
  await chooseOption(user, first, "Alex · alex");
  expect(applicant).toBeInTheDocument();
  expect(copy).toBeInTheDocument();
  const alex = await screen.findByDisplayValue("Alex · alex");
  await waitFor(() => expect(preview).toBeEnabled());
  await chooseOption(
    user,
    screen.getByLabelText("Add approver to Review"),
    "Kim · kim",
  );
  expect(alex).toHaveValue("Alex · alex");
  expect(await screen.findByDisplayValue("Kim · kim")).toBeVisible();
  await waitFor(() => expect(preview).toBeEnabled());
  expect(alex).toBeInTheDocument();
  expect(alex).toHaveValue("Alex · alex");
  expect(
    evaluate.mock.calls.filter(([, payload]) =>
      (payload as { ids?: number[] }).ids?.includes(7),
    ),
  ).toHaveLength(1);
  await user.type(screen.getByLabelText("Note"), "X");
  expect(preview).toBeDisabled();
  expect(alex).toHaveAttribute("data-disabled");
  expect(alex).toHaveValue("Alex · alex");
  await waitFor(() => expect(preview).toBeEnabled());
  expect(alex).toHaveValue("Alex · alex");
  expect(applicant).toBeInTheDocument();
  expect(copy).toBeInTheDocument();
});

it("discards a late branch response and clears earlier names on department changes or errors", async () => {
  const { user, first, preview, evaluate } = await setup();
  let complete!: () => void;
  const delayed = new Promise<void>((resolve) => {
    complete = resolve;
  });
  evaluate.mockImplementationOnce(async (_, __, options) => {
    await delayed;
    options?.onResult?.({ ...route, applicantName: "Late result" });
  });
  const note = screen.getByLabelText("Note");
  await user.type(note, "A");
  await waitFor(() => expect(evaluate).toHaveBeenCalledTimes(2));
  await user.type(note, "B");
  expect(evaluate.mock.calls[1][2]?.signal?.aborted).toBe(true);
  expect(first).toHaveAttribute("data-disabled");
  complete();
  await waitFor(() => expect(first).not.toHaveAttribute("data-disabled"));
  expect(screen.queryByText("Late result")).toBeNull();
  expect(screen.getByText("Taylor")).toBeVisible();
  evaluate.mockImplementationOnce((_, __, options) =>
    options?.onError?.("forbidden"),
  );
  await user.click(screen.getByLabelText("Applicant department"));
  await user.click(screen.getByRole("treeitem", { name: "Office" }));
  expect(screen.queryByText("Taylor")).toBeNull();
  expect(first).not.toBeInTheDocument();
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.queryByText("Robin")).toBeNull();
  expect(preview).toBeDisabled();
});
