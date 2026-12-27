import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation, useNavigate } from "react-router";
import { expect, it, vi } from "vitest";
import { changeLanguage } from "@/i18n";
import { TablePanelComponent } from "./admin-workbench";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: [],
  }),
}));

function History() {
  const location = useLocation();
  const navigate = useNavigate();
  return (
    <button type="button" onClick={() => void navigate(-1)}>
      {location.search}
    </button>
  );
}

it("preserves search focus and page state across missing results, then restores history", async () => {
  await changeLanguage("en");
  const client = new QueryClient();
  const previous = "?keyword=old&status=open";
  const initial = "?keyword=old&page=2&status=open";
  const renderPanel = (dataRefreshing: boolean, dataUnavailable = false) => (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/" + previous, "/" + initial]}>
        <History />
        <TablePanelComponent
          props={{
            columns: [{ name: "name" }],
            rowsPath: "items",
            serverPage: true,
            serverSearch: true,
            searchParam: "keyword",
            defaultPageSize: 2,
          }}
          data={
            dataRefreshing || dataUnavailable
              ? null
              : {
                  items: [
                    { id: 3, name: "Old row" },
                    { id: 4, name: "Other row" },
                  ],
                  total: 6,
                }
          }
          dataRefreshing={dataRefreshing}
          dataUnavailable={dataUnavailable}
          readOnly={false}
          emit={vi.fn()}
        />
      </MemoryRouter>
    </QueryClientProvider>
  );
  vi.useFakeTimers();
  try {
    const { rerender, container } = render(renderPanel(false));
    const input = screen.getByRole("textbox");
    input.focus();
    expect(screen.getByText("Page 2 of 3")).toBeVisible();
    expect(screen.getByText("Old row")).toBeVisible();
    rerender(renderPanel(true));
    expect(screen.getByRole("textbox")).toBe(input);
    expect(input).toHaveFocus();
    expect(screen.queryByText("Old row")).toBeNull();
    expect(container.querySelectorAll("tbody tr")).toHaveLength(2);
    expect(screen.queryByText(/Page .* of 1/)).toBeNull();
    expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
    rerender(renderPanel(false, true));
    expect(input).toHaveFocus();
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(container.querySelector("tbody tr")).toBeNull();
    expect(container.querySelector('[data-slot="empty"]')).toBeNull();
    expect(screen.queryByText("Old row")).toBeNull();
    rerender(renderPanel(true));
    expect(container.querySelectorAll("tbody tr")).toHaveLength(2);
    expect(screen.getByText(initial)).toBeVisible();
    fireEvent.change(input, { target: { value: "new" } });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(250);
    });
    expect(screen.getByText("?keyword=new&status=open")).toBeVisible();
    fireEvent.change(input, { target: { value: "newer" } });
    fireEvent.click(screen.getByText("?keyword=new&status=open"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(input).toHaveValue("old");
    expect(screen.getByText(initial)).toBeVisible();
    rerender(renderPanel(false));
    expect(screen.getByText("Page 2 of 3")).toBeVisible();
    expect(screen.getByText("Old row")).toBeVisible();
    // Back to another page with the same keyword must cancel a queued search.
    fireEvent.change(input, { target: { value: "unfinished" } });
    fireEvent.click(screen.getByText(initial));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(input).toHaveValue("old");
    expect(screen.getByText(previous)).toBeVisible();
  } finally {
    vi.useRealTimers();
    client.clear();
  }
});
