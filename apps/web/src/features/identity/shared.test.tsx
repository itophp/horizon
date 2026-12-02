import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { it, expect } from "vitest";
import { DataTable, type AdminColumn } from "./shared";
import { changeLanguage } from "@/i18n";

it("paginates local rows using keyboard-accessible controls", async () => {
  await changeLanguage("en");
  const user = userEvent.setup();
  const rows = Array.from({ length: 9 }, (_, index) => ({ id: index + 1 }));
  render(
    <DataTable
      rows={rows}
      columns={[
        { id: "name", header: "Record", cell: (row) => `Record ${row.id}` },
      ]}
    />,
  );

  expect(screen.getByRole("navigation", { name: "Pagination" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();
  expect(screen.getByText("Page 1 of 2")).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(screen.queryByText("Record 9")).toBeNull();

  screen.getByRole("button", { name: "Next" }).focus();
  await user.keyboard("{Enter}");

  expect(screen.getByText("Record 9")).toBeVisible();
  expect(screen.queryByText("Record 1")).toBeNull();
  expect(screen.getByText("Page 2 of 2")).toHaveAttribute(
    "aria-current",
    "page",
  );
  expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
});

function ActionProbe() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button onClick={() => setOpen((value) => !value)}>Row actions</button>
      {open && <div role="menu">Delete record</div>}
    </>
  );
}
it("preserves an open row action when query consumers rerender columns", async () => {
  await changeLanguage("en");
  const rows = [{ id: 42 }];
  const columns = (): AdminColumn<{ id: number }>[] => [
    { id: "actions", header: "Actions", cell: () => <ActionProbe /> },
  ];
  const { rerender } = render(<DataTable rows={rows} columns={columns()} />);
  await userEvent.click(screen.getByRole("button", { name: "Row actions" }));
  expect(screen.getByRole("menu")).toBeVisible();
  rerender(<DataTable rows={[...rows]} columns={columns()} />);
  expect(screen.getByRole("menu")).toBeVisible();
});
