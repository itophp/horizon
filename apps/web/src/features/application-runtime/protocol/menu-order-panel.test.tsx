import { expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { i18n } from "@/i18n";
import { runtimeNavigationQueryKey } from "../catalog";
import { MenuOrderPanel } from "./menu-order-panel";
import type { ComponentRendererProps } from "./component-registry";

const items = [
  {
    key: "alpha/home",
    applicationId: "alpha",
    applicationLabelKey: "alpha:title",
    labelKey: "alpha:nav",
    route: "/alpha",
    sort: 0,
  },
  {
    key: "beta/home",
    applicationId: "beta",
    applicationLabelKey: "beta:title",
    labelKey: "beta:nav",
    route: "/beta",
    sort: 0,
  },
  {
    key: "gamma/home",
    applicationId: "gamma",
    applicationLabelKey: "gamma:title",
    labelKey: "gamma:nav",
    route: "/gamma",
    sort: 1,
  },
];

function renderPanel(overrides?: {
  data?: unknown;
  readOnly?: boolean;
  emit?: ComponentRendererProps["emit"];
}) {
  const emit = (overrides?.emit ??
    vi.fn(async () => true)) as ComponentRendererProps["emit"];
  const client = new QueryClient();
  const invalidate = vi.spyOn(client, "invalidateQueries");
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <MenuOrderPanel
          data={overrides?.data ?? items}
          readOnly={overrides?.readOnly ?? false}
          props={{ saveLabelKey: "menusSave" }}
          emit={emit}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  );
  return { emit, invalidate };
}

it("renders the effective order and localized names", () => {
  renderPanel();
  const rows = screen.getAllByRole("listitem");
  expect(rows).toHaveLength(3);
  expect(rows[0]).toHaveTextContent("nav");
  expect(rows[0]).toHaveTextContent("title");
});

it("shows the empty state when no menus are visible", () => {
  renderPanel({ data: [] });
  expect(
    screen.getByText("No menus are available for your account."),
  ).toBeInTheDocument();
});

it("moves a row and submits identifier and position pairs", async () => {
  const user = userEvent.setup();
  const { emit, invalidate } = renderPanel({
    data: [
      ...items,
      {
        key: "ai-usage/ai-usage.home",
        applicationId: "ai-usage",
        applicationLabelKey: "ai:usage.title",
        labelKey: "ai:usage.title",
        route: "/ai/usage",
        sort: 0,
      },
    ],
  });
  const rows = screen.getAllByRole("listitem");
  expect(rows).toHaveLength(3);
  await user.click(
    withinRow(rows[0]).getByRole("button", { name: "Move down" }),
  );
  await user.click(screen.getByRole("button", { name: "Save order" }));
  expect(emit).toHaveBeenCalledWith("save", {
    orders: [
      { key: "beta/home", sort: 1 },
      { key: "alpha/home", sort: 2 },
      { key: "gamma/home", sort: 3 },
    ],
  });
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: runtimeNavigationQueryKey,
  });
});

it("keeps the projected order in preview mode", async () => {
  const user = userEvent.setup();
  const { emit } = renderPanel({ readOnly: true });
  const rows = screen.getAllByRole("listitem");
  expect(
    withinRow(rows[0]).getByRole("button", { name: "Move down" }),
  ).toBeDisabled();
  expect(screen.getByRole("button", { name: "Save order" })).toBeDisabled();
  await user.click(
    withinRow(rows[0]).getByRole("button", { name: "Move down" }),
  );
  expect(emit).not.toHaveBeenCalled();
});

function withinRow(row: HTMLElement) {
  return within(row);
}
