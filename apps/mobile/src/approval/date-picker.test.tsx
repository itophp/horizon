import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, expect, it, onTestFinished, vi } from "vitest";
import * as governance from "@/features/governance/runtime";
import { changeLanguage, i18n } from "@/i18n";
import "../i18n";
import { ApprovalDatePicker } from "./date-picker";

beforeEach(async () => {
  await changeLanguage("en", false);
});

function mount(type: "date" | "datetime", value?: string) {
  const user = userEvent.setup();
  const onChange = vi.fn();
  const label = type === "datetime" ? "Punch" : "Shift";
  const { container } = render(
    <I18nextProvider i18n={i18n}>
      <ApprovalDatePicker
        type={type}
        label={label}
        hint={type === "date" ? "Choose the shift day" : undefined}
        value={value}
        required={type === "datetime"}
        onChange={onChange}
      />
    </I18nextProvider>,
  );
  expect(
    container.querySelector('input[type="date"], input[type="datetime-local"]'),
  ).toBeNull();
  const field = screen.getByRole("button", { name: label });
  const open = async () => {
    await user.click(field);
    const sheet = within(await screen.findByRole("dialog", { name: label }));
    return {
      wheel: (name: string) => sheet.getByRole("spinbutton", { name }),
      tap: (name: string) => user.click(sheet.getByRole("button", { name })),
    };
  };
  return { field, user, onChange, open };
}

it("commits wall time at minute precision only after confirming the wheels", async () => {
  const { field, user, onChange, open } = mount("datetime", "2026-12-26T23:59");
  expect(field).toHaveAccessibleDescription(/2026-12-26 23:59.*Required/);
  const { wheel, tap } = await open();
  expect(screen.getByText(/Asia\/Shanghai/)).toBeVisible();
  expect(screen.getAllByRole("spinbutton")).toHaveLength(5);
  expect(wheel("Hour")).toHaveValue(23);
  expect(wheel("Minute")).toHaveValue(59);
  await user.click(within(wheel("Day")).getByText("27"));
  fireEvent.keyDown(wheel("Hour"), { key: "Home" });
  fireEvent.scroll(wheel("Minute"), { target: { scrollTop: 5 * 44 } });
  expect(wheel("Minute")).toHaveValue(5);
  expect(onChange).not.toHaveBeenCalled();
  await tap("Confirm");
  expect(onChange).toHaveBeenCalledExactlyOnceWith("2026-12-27T00:05");
});

it("restores the saved day after cancellation and clears it only on request", async () => {
  const { field, onChange, open } = mount("date", "2028-02-29");
  const first = await open();
  fireEvent.keyDown(first.wheel("Year"), { key: "ArrowUp" });
  expect(first.wheel("Day")).toHaveValue(28);
  await first.tap("Cancel");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(field).toHaveTextContent("2028-02-29");
  const second = await open();
  expect(second.wheel("Year")).toHaveValue(2028);
  expect(second.wheel("Day")).toHaveValue(29);
  expect(onChange).not.toHaveBeenCalled();
  await second.tap("Clear");
  expect(onChange).toHaveBeenCalledExactlyOnceWith(undefined);
});

it("keeps the template hint and clamps the day without adding a time", async () => {
  vi.setSystemTime(new Date("2028-01-31T04:00:00Z"));
  onTestFinished(() => {
    vi.useRealTimers();
  });
  const { field, onChange, open } = mount("date");
  expect(field).toHaveAccessibleDescription("Choose the shift day");
  const { wheel, tap } = await open();
  expect(screen.getAllByRole("spinbutton")).toHaveLength(3);
  expect(screen.queryByRole("button", { name: "Clear" })).toBeNull();
  expect(wheel("Day")).toHaveValue(31);
  fireEvent.keyDown(wheel("Month"), { key: "ArrowUp" });
  expect(wheel("Day")).toHaveValue(29);
  expect(wheel("Day")).toHaveAttribute("aria-valuemax", "29");
  expect(onChange).not.toHaveBeenCalled();
  await tap("Confirm");
  expect(onChange).toHaveBeenCalledExactlyOnceWith("2028-02-29");
});

it("uses the configured zone across midnight for an empty picker and Now", async () => {
  const config = vi.spyOn(governance, "useConfiguration").mockReturnValue({
    entries: [],
    value: (key, fallback) =>
      key === "display.timezone" ? "Asia/Kathmandu" : fallback,
  });
  vi.setSystemTime(new Date("2026-12-31T18:16:58Z"));
  onTestFinished(() => {
    config.mockRestore();
    vi.useRealTimers();
  });
  const { onChange, open } = mount("datetime");
  const { wheel, tap } = await open();
  expect(wheel("Year")).toHaveValue(2027);
  expect(wheel("Hour")).toHaveValue(0);
  expect(wheel("Minute")).toHaveValue(1);
  vi.setSystemTime(new Date("2026-12-31T18:20:59Z"));
  await tap("Now");
  expect(wheel("Minute")).toHaveValue(5);
  expect(onChange).not.toHaveBeenCalled();
  await tap("Confirm");
  expect(onChange).toHaveBeenCalledExactlyOnceWith("2027-01-01T00:05");
});
