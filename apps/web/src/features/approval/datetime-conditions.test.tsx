import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { chooseOption } from "@/test/choose-option";
import { Conditions } from "./conditions";
import type { Rule } from "./design";

function setup(initial?: Rule) {
  const onChange = vi.fn();
  function Editor() {
    const [rule, setRule] = useState(initial);
    return (
      <Conditions
        label="Required when"
        fields={[
          {
            key: "arrival",
            type: "datetime",
            label: "Arrival",
            required: false,
          },
        ]}
        rule={rule}
        disabled={false}
        onChange={(next) => {
          setRule(next);
          onChange(next?.groups[0].conditions[0]);
        }}
      />
    );
  }
  render(
    <I18nextProvider i18n={i18n}>
      <Editor />
    </I18nextProvider>,
  );
  return { user: userEvent.setup(), onChange };
}

it("offers date comparisons and both range operands for a datetime source", async () => {
  await changeLanguage("en", false);
  const { user, onChange } = setup();
  await user.click(screen.getByRole("checkbox", { name: "Required when" }));
  await chooseOption(
    user,
    screen.getByLabelText("Condition source"),
    "Arrival",
  );
  await chooseOption(user, screen.getByLabelText("Operator"), "On or after");
  expect(onChange).toHaveBeenLastCalledWith({
    source: "field",
    field: "arrival",
    op: "gte",
    values: undefined,
  });
  expect(screen.getByRole("button", { name: "Value" })).toBeVisible();
  await chooseOption(
    user,
    screen.getByLabelText("Operator"),
    "Between (inclusive)",
  );
  expect(
    screen.getByRole("button", { name: "Upper bound (inclusive)" }),
  ).toBeVisible();
  await chooseOption(user, screen.getByLabelText("Operator"), "Is empty");
  expect(screen.queryByRole("button", { name: "Value" })).toBeNull();
  expect(
    screen.queryByRole("button", { name: "Upper bound (inclusive)" }),
  ).toBeNull();
});

it("edits a saved datetime range by the minute while keeping the other day intact", async () => {
  await changeLanguage("en", false);
  const start = "2026-12-26T23:59";
  const { user, onChange } = setup({
    match: "any",
    groups: [
      {
        match: "all",
        conditions: [
          {
            source: "field",
            field: "arrival",
            op: "between",
            values: [start, "2026-12-27T00:00"],
          },
        ],
      },
    ],
  });
  await user.click(
    screen.getByRole("button", { name: "Upper bound (inclusive)" }),
  );
  await chooseOption(user, screen.getByLabelText("Minute"), "05");
  await user.click(screen.getByRole("button", { name: "Confirm" }));
  expect(onChange).toHaveBeenLastCalledWith({
    source: "field",
    field: "arrival",
    op: "between",
    values: [start, "2026-12-27T00:05"],
  });
  expect(
    screen.getByText(
      "Arrival Between (inclusive) 2026-12-26 23:59, 2026-12-27 00:05",
    ),
  ).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Value" }));
  await user.click(screen.getByRole("button", { name: "Clear" }));
  expect(onChange).toHaveBeenLastCalledWith(
    expect.objectContaining({ values: ["", "2026-12-27T00:05"] }),
  );
});
