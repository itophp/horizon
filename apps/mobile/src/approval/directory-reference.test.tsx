import { useState } from "react";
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
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import "../i18n";
import { DirectoryReference } from "./directory-reference";
import { PeoplePicker } from "./people-picker";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 10 },
    permissions: [],
  }),
}));
const person = { id: 23, label: "Alex Wang", code: "aw" };
const found = { data: { items: [person] } };
function mount({
  permission = "authenticated",
  source = "approval-chooser",
  id = 0,
  disabled = false,
  people = [] as (typeof person)[],
} = {}) {
  const load = vi.fn().mockResolvedValue({ data: { items: people } });
  const onChange = vi.fn();
  const client = new QueryClient();
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <DirectoryReference
          source={{ source, permission, load }}
          label="Approver"
          onChange={onChange}
          disabled={disabled}
          id={id}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return {
    load,
    onChange,
    user: userEvent.setup(),
    button: screen.getByRole("button", { name: "Approver" }),
  };
}
beforeEach(async () => {
  await changeLanguage("en", false);
});

it("uses scoped remote results in a sheet and submits the person id", async () => {
  const { button, load, user, onChange } = mount();
  expect(load).not.toHaveBeenCalled();
  await user.click(button);
  const sheet = within(await screen.findByRole("dialog", { name: "Approver" }));
  expect(await sheet.findByText("No matches")).toBeVisible();
  const input = sheet.getByRole("searchbox");
  expect(load).toHaveBeenCalledWith(
    { search: "", ids: [] },
    expect.any(AbortSignal),
  );
  load.mockResolvedValue(found);
  fireEvent.compositionStart(input);
  fireEvent.change(input, { target: { value: "王" } });
  expect(load).toHaveBeenCalledTimes(1);
  fireEvent.compositionEnd(input);
  await user.click(await sheet.findByRole("button", { name: /Alex Wang/ }));
  expect(load).toHaveBeenLastCalledWith(
    { search: "王", ids: [] },
    expect.any(AbortSignal),
  );
  expect(onChange).toHaveBeenCalledWith(person.id, person);
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("announces the selected person alongside the field name", async () => {
  const { button } = mount({ id: person.id, people: [person] });
  await screen.findByText(person.label);
  expect(button).toHaveAccessibleDescription(/Alex Wang.*aw/);
});

it("shows a missing selection and allows clearing it", async () => {
  const { load, onChange, user } = mount({ id: person.id });
  expect(
    await screen.findByText(/linked Approver is unavailable/),
  ).toBeVisible();
  expect(load).toHaveBeenCalledWith(
    { search: "", ids: [person.id] },
    expect.any(AbortSignal),
  );
  await user.click(screen.getByRole("button", { name: "Clear Approver" }));
  expect(onChange).toHaveBeenCalledWith(0);
});

it("does not query or allow edits without the source permission", async () => {
  const { button, user, load } = mount({
    permission: "staff.search",
    id: person.id,
  });
  expect(screen.getByText("You cannot search this directory.")).toBeVisible();
  await user.click(button);
  expect(button).toBeDisabled();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByRole("button", { name: "Clear Approver" })).toBeNull();
  expect(load).not.toHaveBeenCalled();
});

it("uses the department search label for department fields", async () => {
  const { user, button } = mount({ source: "departments" });
  await user.click(button);
  expect(
    await screen.findByRole("searchbox", {
      name: "Search by department name or code",
    }),
  ).toBeVisible();
});

function mountCopies({
  permission = "authenticated",
  disabled = false,
  initial = [] as number[],
} = {}) {
  const client = new QueryClient();
  const load = vi.fn().mockResolvedValue(found);
  const onChange = vi.fn();
  function Pending() {
    const [selected, setSelected] = useState(initial);
    return (
      <PeoplePicker
        selected={selected}
        source={{ source: "copies", permission, load }}
        label="Select recipients"
        addLabel="Add another"
        disabled={disabled}
        onChange={(next) => {
          setSelected(next);
          onChange(next);
        }}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <Pending />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  return { load, onChange, user: userEvent.setup() };
}

it("lists copy recipients immediately and keeps selections across searches until removed", async () => {
  const { user, load, onChange } = mountCopies();
  const input = screen.getByRole("searchbox");
  expect(screen.queryByRole("dialog")).toBeNull();
  const alex = await screen.findByRole("button", { name: /Alex Wang/ });
  await user.click(alex);
  expect(alex).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText("1 selected")).toBeVisible();
  expect(onChange).toHaveBeenLastCalledWith([person.id]);
  expect(load).toHaveBeenCalledTimes(1);

  const other = { id: 24, label: "Jun Li", code: "jl" };
  load.mockResolvedValue({ data: { items: [other] } });
  await user.type(input, "jun");
  const jun = await screen.findByRole("button", { name: /Jun Li/ });
  await user.click(jun);
  expect(load).toHaveBeenLastCalledWith(
    { search: "jun", ids: [] },
    expect.any(AbortSignal),
  );
  expect(screen.getByText("2 selected")).toBeVisible();
  expect(onChange).toHaveBeenLastCalledWith([person.id, other.id]);

  await user.click(screen.getByRole("button", { name: "Remove Alex Wang" }));
  expect(onChange).toHaveBeenLastCalledWith([other.id]);
  await user.click(jun);
  expect(jun).toHaveAttribute("aria-pressed", "false");
  expect(onChange).toHaveBeenLastCalledWith([]);
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("resolves restored selections through the scoped directory", async () => {
  const { load, user, onChange } = mountCopies({ initial: [person.id] });
  const remove = await screen.findByRole("button", {
    name: "Remove Alex Wang",
  });
  expect(load).toHaveBeenCalledWith(
    { search: "", ids: [person.id] },
    expect.any(AbortSignal),
  );
  await user.click(remove);
  expect(onChange).toHaveBeenLastCalledWith([]);
});

it.each([
  { permission: "staff.search", disabled: false },
  { permission: "authenticated", disabled: true },
])(
  "does not query or reveal copy recipients when unavailable ($permission)",
  ({ permission, disabled }) => {
    const { load } = mountCopies({
      permission,
      disabled,
      initial: [person.id],
    });
    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(screen.queryByText(person.label)).toBeNull();
    expect(load).not.toHaveBeenCalled();
  },
);
