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
import { changeLanguage, i18n } from "@/i18n";
import { EmployeeAgreements, MyAgreements } from "./agreement";
import type { RuntimeProps } from "./runtime";

const session = vi.hoisted(() => ({
  permissions: [] as string[],
  download: vi.fn(),
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 21 },
    permissions: session.permissions,
  }),
}));
vi.mock("@/features/governance/shared", async (original) => ({
  ...(await original<typeof import("@/features/governance/shared")>()),
  downloadContent: session.download,
}));

const staff = {
  id: "7",
  revision: 4,
  name: "周敏",
  status: "regular",
  employer: "工厂",
};
const contract = {
  id: "signed",
  previousId: "",
  kind: "sign",
  revision: 5,
  agreementNo: "A-100",
  employer: "工厂",
  category: "劳动合同",
  startDate: "2026-03-01",
  endDate: "2027-02-28",
  effectiveDate: "2026-03-01",
  signedDate: "2026-02-28",
  terminatedOn: "",
  note: "HR only",
  status: "active",
  stale: false,
  recoverable: false,
  approval: {},
  documents: [{ id: 44, name: "signed.pdf" }],
};
const emit = vi.fn<RuntimeProps["emit"]>();
function mount(data: unknown, mine = false, readOnly = false) {
  const Component = mine ? MyAgreements : EmployeeAgreements;
  const client = new QueryClient();
  const props = {
    readOnly,
    emit,
    data,
    props: {},
    events: [
      "get",
      "request",
      "preview",
      "submit",
      "apply",
      "cancel",
      "mine",
      "downloadMine",
      "download",
    ],
  };
  render(
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <Component {...props} />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  return userEvent.setup();
}
function respond(row: Record<string, unknown>) {
  emit.mockImplementation((event, _, options) => {
    if (event === "get" || event === "mine")
      options?.onResult?.({ today: "2026-09-01", items: [row] });
    else if (event === "downloadMine")
      options?.onResult?.({
        name: "signed.pdf",
        mime: "application/pdf",
        content: "YWJj",
      });
    else options?.onResult?.({ id: "receipt", revision: 1 });
  });
}
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [
    "hr.agreement.get",
    "hr.agreement.request",
    "hr.agreement.apply",
  ];
  session.download.mockReset();
  emit.mockReset();
  respond(contract);
});

it("links an amendment to the previous version and refreshes after a scoped write", async () => {
  const user = mount(staff);
  await user.click(await screen.findByRole("button", { name: "变更合同" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByLabelText(/合同编号/)).toHaveValue("A-100");
  fireEvent.change(dialog.getByLabelText(/本次生效日/), {
    target: { value: "2026-09-15" },
  });
  await user.clear(dialog.getByLabelText(/签约主体/));
  await user.type(dialog.getByLabelText(/签约主体/), "二厂");
  await user.click(dialog.getByRole("button", { name: "变更合同" }));
  await waitFor(() =>
    expect(emit.mock.calls.map((call) => call[0])).toEqual([
      "get",
      "request",
      "get",
    ]),
  );
  expect(emit.mock.calls[1][1]).toEqual({
    id: "7",
    revision: 4,
    previousId: "signed",
    kind: "amend",
    agreementNo: "A-100",
    employer: "二厂",
    category: "劳动合同",
    startDate: "2026-03-01",
    endDate: "2027-02-28",
    effectiveDate: "2026-09-15",
    requestId: expect.any(String),
  });
  expect(
    screen.queryByRole("button", { name: "下载原件" }),
  ).not.toBeInTheDocument();
});

it("warns on exit and only offers termination of outstanding contracts", async () => {
  mount({ ...staff, status: "departed" });
  expect(await screen.findByText(/仍有未到期合同/)).toBeVisible();
  expect(screen.getByRole("button", { name: "解除合同" })).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: "新签合同" }),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "续签合同" }),
  ).not.toBeInTheDocument();
});

it("keeps a future approved contract pending", async () => {
  respond({ ...contract, status: "ready", effectiveDate: "2027-01-12" });
  mount(staff);
  expect(
    await screen.findByRole("button", { name: "确认签署并生效" }),
  ).toBeDisabled();
});

it("fetches signed originals via the linked account without HR permissions", async () => {
  session.permissions = [];
  const user = mount({ linked: true }, true);
  await user.click(await screen.findByRole("button", { name: "下载原件" }));
  expect(emit.mock.calls[0].slice(0, 2)).toEqual(["mine", {}]);
  expect(emit.mock.calls[1].slice(0, 2)).toEqual([
    "downloadMine",
    { id: "signed", fileId: 44 },
  ]);
  expect(session.download).toHaveBeenCalledWith(
    "signed.pdf",
    Uint8Array.from([97, 98, 99]),
    "application/pdf",
  );
  expect(screen.queryByText("HR only")).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "变更合同" }),
  ).not.toBeInTheDocument();
});

it("does not query originals in design previews, for unlinked members or outside HR scope", () => {
  mount(staff, false, true);
  mount({ linked: false }, true);
  session.permissions = [];
  mount(staff);
  expect(emit).not.toHaveBeenCalled();
});
