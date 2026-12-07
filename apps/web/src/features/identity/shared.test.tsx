import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { it, expect, vi } from "vitest";
import { DataTable, ErrorBanner, type AdminColumn } from "./shared";
import { validateInput } from "@/features/application-runtime/expression";
import { runtimeRead } from "@/lib/capabilities";
import { changeLanguage } from "@/i18n";

it("shows the failed field and rule from a Gateway business failure delivered over HTTP 200", async () => {
  await changeLanguage("zh-CN", false);
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(
      Response.json({
        status: "failed",
        errorCode: "invalid",
        invocationId: "inv-42",
        issue: {
          reason: "minimum",
          field: "input.rows[0].quantity",
          constraint: "1",
        },
      }),
    ),
  );
  try {
    const error = await runtimeRead("example.order.list", {}).catch(
      (cause: unknown) => cause,
    );
    render(<ErrorBanner error={error} />);
    expect(screen.getByRole("alert")).toHaveTextContent(
      "字段 input.rows[0].quantity 的值不能小于 1。",
    );
  } finally {
    vi.unstubAllGlobals();
  }
});

it("identifies a local schema failure without displaying undeclared input keys or values", async () => {
  await changeLanguage("en", false);
  let error: unknown;
  try {
    validateInput(
      [{ privateKey: "privateValue" }],
      JSON.stringify({
        type: "array",
        items: { type: "object", additionalProperties: false },
      }),
    );
  } catch (cause) {
    error = cause;
  }
  render(<ErrorBanner error={error} />);
  expect(screen.getByRole("alert")).toHaveTextContent(
    "input[0] contains a field that this operation does not accept.",
  );
  expect(screen.getByRole("alert")).not.toHaveTextContent(/private/);
});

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
