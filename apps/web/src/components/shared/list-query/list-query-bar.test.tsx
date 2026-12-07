import { useState } from "react";
import { expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { changeLanguage } from "@/i18n";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { chooseOption } from "@/test/choose-option";
import { ListQueryBar } from "./list-query-bar";
import { FieldFilter } from "./field-filter";
import type { ListFilter } from "./model";

const fields: RuntimeListFilterField[] = [
  {
    key: "name",
    labelKey: "projects:name",
    valueType: "string",
    defaultVisible: true,
    conditions: ["contains", "eq"],
    defaultCondition: "contains",
  },
  {
    key: "enabled",
    labelKey: "automation:enabled",
    valueType: "boolean",
    defaultVisible: true,
    conditions: ["eq", "ne"],
    defaultCondition: "eq",
    defaultValue: false,
  },
  {
    key: "score",
    labelKey: "projects:detail.taskTotal",
    valueType: "number",
    defaultVisible: false,
    conditions: ["gte", "lte"],
    defaultCondition: "gte",
  },
];

it("shares typed conditions between the toolbar, column and custom editor without a router", async () => {
  await changeLanguage("en", false);
  const applied = vi.fn();
  function List() {
    const [filters, setFilters] = useState<ListFilter[]>([]);
    const state = {
      fields,
      filters,
      apply(next: ListFilter[]) {
        applied(next);
        setFilters(next);
        return true;
      },
    };
    return (
      <>
        <ListQueryBar state={state} readOnly={false} />
        <FieldFilter state={state} field={fields[2]} compact />
      </>
    );
  }
  const user = userEvent.setup();
  render(<List />);
  await user.click(screen.getByRole("button", { name: "Restore defaults" }));
  await user.type(screen.getByRole("textbox", { name: "Name" }), "Ada{Enter}");
  const filterButton = screen.getByRole("button", { name: "Custom filters" });
  expect(filterButton).toHaveTextContent(/^$/);
  expect(filterButton).toHaveAttribute("title", "Custom filters");
  await user.click(filterButton);
  const dialog = await screen.findByRole("dialog", { name: "Custom filters" });
  await user.click(within(dialog).getByRole("button", { name: "Add rule" }));
  await user.click(
    within(dialog).getByRole("button", { name: "Apply filter" }),
  );
  expect(within(dialog).getByRole("alert")).toBeVisible();
  expect(applied).toHaveBeenCalledTimes(2);
  await user.type(
    within(dialog).getByRole("spinbutton", { name: "Value for Total tasks" }),
    "0",
  );
  expect(applied).toHaveBeenCalledTimes(2);
  await user.click(
    within(dialog).getByRole("button", { name: "Apply filter" }),
  );
  expect(applied).toHaveBeenLastCalledWith([
    { key: "enabled", condition: "eq", value: false },
    { key: "name", condition: "contains", value: "Ada" },
    { key: "score", condition: "gte", value: 0 },
  ]);
  await user.click(
    screen.getByRole("button", { name: "Filter by Total tasks" }),
  );
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Condition for Total tasks" }),
    "is at most",
  );
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  expect(screen.getByText("Total tasks is at most 0")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Clear filters" }));
  expect(applied).toHaveBeenLastCalledWith([]);
});

it("edits multiple rules from a column header and preserves the other columns", async () => {
  await changeLanguage("en", false);
  const user = userEvent.setup();
  const name = { key: "name", condition: "contains", value: "Ada" };
  const lower = { key: "score", condition: "gte", value: 0 };
  const upper = { key: "score", condition: "lte", value: 10 };
  const apply = vi.fn(() => true);
  const state = { fields, filters: [name, lower], apply };
  const { rerender } = render(
    <FieldFilter state={state} field={fields[2]} compact />,
  );
  const trigger = screen.getByRole("button", { name: "Filter by Total tasks" });
  await user.click(trigger);
  await user.click(screen.getByRole("button", { name: "Add rule" }));
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  expect(screen.getByRole("alert")).toBeVisible();
  expect(apply).not.toHaveBeenCalled();

  await chooseOption(
    user,
    screen.getAllByRole("combobox", { name: "Condition for Total tasks" })[1],
    "is at most",
  );
  await user.type(screen.getAllByRole("spinbutton")[1], "10");
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  expect(apply).toHaveBeenCalledExactlyOnceWith([name, lower, upper]);

  rerender(
    <FieldFilter
      state={{ ...state, filters: [name, lower, upper] }}
      field={fields[2]}
      compact
    />,
  );
  await user.click(trigger);
  expect(screen.getAllByRole("spinbutton")[1]).toHaveValue(10);
  await user.click(screen.getAllByRole("button", { name: "Remove rule" })[0]);
  await user.keyboard("{Escape}");
  expect(apply).toHaveBeenCalledTimes(1);
  await user.click(trigger);
  expect(screen.getAllByRole("spinbutton")).toHaveLength(2);
  await user.click(screen.getAllByRole("button", { name: "Remove rule" })[0]);
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  expect(apply).toHaveBeenLastCalledWith([name, upper]);
});
