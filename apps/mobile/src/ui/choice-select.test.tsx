import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, vi } from "vitest";
import { ApplicationFields } from "@/features/approval/application-fields";
import { changeLanguage, i18n } from "@/i18n";
import "../i18n";
import { ChoiceSelect } from "./choice-select";

beforeEach(async () => {
  await changeLanguage("en", false);
});

it("searches long lists, keeps disabled choices unavailable, and returns focus on cancel", async () => {
  const user = userEvent.setup();
  const onChange = vi.fn();
  const options = Array.from({ length: 12 }, (_, index) => ({
    value: String(index),
    label: "Shift " + index,
    disabled: index === 0,
  }));
  render(
    <I18nextProvider i18n={i18n}>
      <form aria-label="Application">
        <ChoiceSelect
          aria-label="Schedule"
          name="schedule"
          options={options}
          onChange={onChange}
        />
        <ChoiceSelect aria-label="Locked" options={options} disabled />
      </form>
    </I18nextProvider>,
  );
  const trigger = screen.getByRole("combobox", { name: "Schedule" });
  expect(screen.getByRole("combobox", { name: "Locked" })).toBeDisabled();
  expect(trigger).toHaveAccessibleDescription("Shift 1");
  expect(trigger).toHaveAttribute("aria-haspopup", "dialog");
  await user.click(trigger);
  const panel = within(await screen.findByRole("dialog", { name: "Schedule" }));
  expect(panel.getByRole("button", { name: "Shift 0" })).toBeDisabled();
  expect(
    panel.getByRole("button", { name: "Shift 1", pressed: true }),
  ).toBeVisible();
  const search = panel.getByRole("searchbox");
  await user.type(search, "no match");
  expect(panel.getByRole("status")).toHaveTextContent("No matches");
  await user.click(panel.getByRole("button", { name: "Cancel" }));
  expect(onChange).not.toHaveBeenCalled();
  await waitFor(() => expect(trigger).toHaveFocus());
  await user.keyboard("{Enter}");
  const reopened = within(
    await screen.findByRole("dialog", { name: "Schedule" }),
  );
  expect(reopened.getByRole("searchbox")).toHaveValue("");
  await user.type(reopened.getByRole("searchbox"), "shift 11");
  expect(reopened.queryByRole("button", { name: "Shift 1" })).toBeNull();
  await user.click(reopened.getByRole("button", { name: "Shift 11" }));
  expect(onChange).toHaveBeenCalledExactlyOnceWith("11");
  expect(trigger).toHaveAccessibleDescription("Shift 11");
  const form = screen.getByRole<HTMLFormElement>("form", {
    name: "Application",
  });
  expect(new FormData(form).get("schedule")).toBe("11");
});

it("uses a single mobile list to select and clear ordinary and extended Runtime fields", async () => {
  const user = userEvent.setup();
  const change = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <ApplicationFields
        fields={[
          {
            key: "kind",
            label: "Kind",
            type: "single",
            required: false,
            options: [
              { key: "a", label: "Travel" },
              { key: "b", label: "Shift" },
            ],
          },
          { key: "clock", label: "Correction", type: "punch", required: false },
        ]}
        values={{ kind: "a", clock: { reason: "Training" } }}
        names={{}}
        change={change}
      />
    </I18nextProvider>,
  );
  async function choose(name: string, option: string) {
    await user.click(screen.getByRole("combobox", { name }));
    const panel = within(await screen.findByRole("dialog", { name }));
    expect(panel.queryByRole("searchbox")).toBeNull();
    await user.click(panel.getByRole("button", { name: option }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  }
  await choose("Kind", "Shift");
  expect(change).toHaveBeenLastCalledWith({
    kind: "b",
    clock: { reason: "Training" },
  });
  expect(screen.getByRole("combobox", { name: "Kind" })).toHaveTextContent(
    "Travel",
  );
  await choose("Kind", "No selection");
  expect(change).toHaveBeenLastCalledWith({ clock: { reason: "Training" } });
  await choose("Punch type", "Clock out");
  expect(change).toHaveBeenLastCalledWith({
    kind: "a",
    clock: { reason: "Training", direction: "out" },
  });
});
