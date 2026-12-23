import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { chooseOption } from "@/test/choose-option";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { DepartmentMembershipDialog } from "./department-membership-dialog";

const finance = { id: 31, name: "Finance", code: "FIN" };
const product = { id: 32, name: "Product", code: "PRD" };
const directory = vi.hoisted(() => vi.fn());
vi.mock("@/lib/capabilities", () => ({ identityAccountOptions: directory }));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 12 },
    permissions: ["identity.account.options"],
  }),
}));
const alice = {
  id: 12,
  fullName: "Alice Chen",
  username: "alice",
  memberships: [{ departmentId: finance.id }],
};
const bob = { id: 13, fullName: "Bob Liu", username: "bob", memberships: [] };

beforeEach(() => changeLanguage("en", false));

function mount(
  owner: "account" | "department",
  canAdd = true,
  canRemove = true,
  canSetSupervisor = false,
) {
  const emit = vi.fn().mockResolvedValue(true);
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <DepartmentMembershipDialog
          owner={owner}
          record={owner === "account" ? alice : finance}
          options={owner === "account" ? [finance, product] : [alice, bob]}
          canAdd={canAdd}
          canRemove={canRemove}
          canSetSupervisor={canSetSupervisor}
          supervisors={[
            { accountId: 12, departmentId: 31, supervisorAccountId: 14 },
          ]}
          emit={emit}
          onClose={() => {}}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return emit;
}

it.each([
  ["account", "Product", "Finance", { accountId: 12, departmentId: 32 }],
  ["department", "Bob Liu", "Alice Chen", { accountId: 13, departmentId: 31 }],
] as const)(
  "adds and removes scoped assignments from the %s row",
  async (owner, add, remove, expected) => {
    const emit = mount(owner);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${add}` }));
    expect(emit).toHaveBeenCalledWith(
      "addMembership",
      { ...expected, requestId: expect.any(String) },
      expect.any(Object),
    );
    await user.click(screen.getByRole("button", { name: `Remove ${remove}` }));
    await user.click(screen.getByRole("button", { name: "Confirm removal" }));
    expect(emit).toHaveBeenCalledWith(
      "removeMembership",
      { accountId: 12, departmentId: 31, requestId: expect.any(String) },
      expect.any(Object),
    );
  },
);

it("clears only the selected reporting link", async () => {
  directory.mockResolvedValue({
    data: { items: [{ id: 14, label: "Lisa", code: "lisa" }] },
  });
  const emit = mount("account", false, false, true);
  const user = userEvent.setup();
  await user.click(
    screen.getByRole("button", { name: /Set direct supervisor/ }),
  );
  await screen.findByDisplayValue("Lisa · lisa");
  await user.click(
    screen.getByRole("button", { name: "Clear Direct supervisor" }),
  );
  await user.click(screen.getByRole("button", { name: "Save supervisor" }));
  expect(emit).toHaveBeenCalledWith(
    "setSupervisor",
    {
      accountId: 12,
      departmentId: 31,
      supervisorAccountId: 0,
      requestId: expect.any(String),
    },
    expect.any(Object),
  );
});

it("shows authorized assignments without write controls or unassigned accounts", () => {
  mount("department", false, false);
  expect(screen.getByText("Alice Chen")).toBeVisible();
  expect(screen.queryByText("Bob Liu")).toBeNull();
  expect(screen.queryByRole("button", { name: /supervisor/ })).toBeNull();
  expect(screen.queryByRole("button", { name: /^(Add|Remove) / })).toBeNull();
});

it.each(["account", "department"] as const)(
  "updates supervisor on the selected %s assignment",
  async (owner) => {
    directory.mockImplementation(async ({ ids }) => ({
      data: {
        items:
          ids[0] === 14
            ? [{ id: 14, label: "Lisa", code: "lisa" }]
            : [{ id: 13, label: "Bob Liu", code: "bob" }],
      },
    }));
    const emit = mount(owner, false, false, true);
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", { name: /Set direct supervisor/ }),
    );
    const input = await screen.findByDisplayValue("Lisa · lisa");
    const save = screen.getByRole("button", { name: "Save supervisor" });
    expect(save).toBeDisabled();
    await chooseOption(user, input, /Bob Liu/);
    await user.click(save);
    expect(emit).toHaveBeenCalledWith(
      "setSupervisor",
      {
        accountId: 12,
        departmentId: 31,
        supervisorAccountId: 13,
        requestId: expect.any(String),
      },
      expect.any(Object),
    );
  },
);
