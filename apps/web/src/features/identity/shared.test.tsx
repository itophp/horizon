import { useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { it, expect, vi } from "vitest";
import { DataTable, ErrorBanner, ListSearch, type AdminColumn } from "./shared";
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

it("keeps the table header and hides actions and selection while replacing rows", async () => {
  await changeLanguage("en");
  const select = vi.fn();
  const open = vi.fn();
  const cell = vi.fn(() => <ActionProbe />);
  const rows = [{ id: 4 }, { id: 5 }];
  const table = (loading: boolean, data = rows) => (
    <DataTable
      rows={data}
      columns={[{ id: "actions", header: "Actions", cell }]}
      selectable
      onSelectionChange={select}
      onRowClick={open}
      loading={loading}
      emptyMessage="No matches"
    />
  );
  const { rerender, container } = render(table(false));
  const header = screen.getByRole("columnheader", { name: "Actions" });
  cell.mockClear();
  rerender(table(true));
  expect(screen.getByRole("table")).toHaveAttribute("aria-busy", "true");
  expect(screen.getByRole("columnheader", { name: "Actions" })).toBe(header);
  expect(screen.queryByText("Row actions")).toBeNull();
  expect(container.querySelectorAll("tbody tr")).toHaveLength(rows.length);
  expect(cell).not.toHaveBeenCalled();
  const selectAll = screen.getByRole("checkbox");
  expect(selectAll).toHaveAttribute("aria-disabled", "true");
  await userEvent.click(selectAll);
  expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
  await userEvent.click(container.querySelector("tbody td")!);
  expect(select).not.toHaveBeenCalled();
  expect(open).not.toHaveBeenCalled();
  rerender(table(true, []));
  expect(container.querySelectorAll("tbody tr")).toHaveLength(rows.length);
  expect(screen.queryByText("Page 1 of 1")).toBeNull();
  expect(screen.queryByText("No matches")).toBeNull();
  rerender(table(false, []));
  expect(screen.getByText("No matches")).toBeVisible();
});

it("only debounces server searches and discards pending input when the URL changes", () => {
  vi.useFakeTimers();
  try {
    const change = vi.fn();
    const search = (value: string, serverSearch = true) => (
      <ListSearch value={value} serverSearch={serverSearch} onChange={change} />
    );
    const { rerender } = render(search(""));
    const input = screen.getByRole("textbox");
    input.focus();
    fireEvent.change(input, { target: { value: "s" } });
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: "shang" } });
    act(() => {
      vi.advanceTimersByTime(500);
    });
    expect(change).not.toHaveBeenCalled();
    fireEvent.compositionEnd(input, { target: { value: "上" } });
    fireEvent.change(input, { target: { value: "上海" } });
    act(() => {
      vi.advanceTimersByTime(250);
    });
    expect(change).toHaveBeenCalledExactlyOnceWith("上海");
    rerender(search("上海"));
    fireEvent.change(input, { target: { value: "上海市" } });
    rerender(search("北京"));
    act(() => {
      vi.advanceTimersByTime(500);
    });
    expect(input).toHaveFocus();
    expect(input).toHaveValue("北京");
    expect(change).toHaveBeenCalledTimes(1);
    rerender(search("", false));
    fireEvent.change(input, { target: { value: "本地" } });
    expect(change).toHaveBeenLastCalledWith("本地");
  } finally {
    vi.useRealTimers();
  }
});
