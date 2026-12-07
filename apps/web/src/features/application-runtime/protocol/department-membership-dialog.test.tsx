import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { DepartmentMembershipDialog } from "./department-membership-dialog";

const finance = { id: 31, name: "Finance", code: "FIN" };
const product = { id: 32, name: "Product", code: "PRD" };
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
) {
  const emit = vi.fn().mockResolvedValue(true);
  render(
    <I18nextProvider i18n={i18n}>
      <DepartmentMembershipDialog
        owner={owner}
        record={owner === "account" ? alice : finance}
        options={owner === "account" ? [finance, product] : [alice, bob]}
        canAdd={canAdd}
        canRemove={canRemove}
        emit={emit}
        onClose={() => {}}
      />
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

it("shows authorized assignments without write controls or unassigned accounts", () => {
  mount("department", false, false);
  expect(screen.getByText("Alice Chen")).toBeVisible();
  expect(screen.queryByText("Bob Liu")).toBeNull();
  expect(screen.queryByRole("button", { name: /^(Add|Remove) / })).toBeNull();
});
