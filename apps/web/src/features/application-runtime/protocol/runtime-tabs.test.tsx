import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { RuntimeTabs, TabsContent } from "./runtime-tabs";

it("omits the list for a single hidden tab and excludes inactive panels from the visible layout", () => {
  const tabs = [{ id: "current", label: "Current" }];
  function view(hideSingleTab: boolean) {
    return (
      <RuntimeTabs
        tabs={tabs}
        value="current"
        onValueChange={() => {}}
        hideSingleTab={hideSingleTab}
      >
        <TabsContent value="current">Current results</TabsContent>
        <TabsContent value="archived" keepMounted>
          Archived results
        </TabsContent>
      </RuntimeTabs>
    );
  }
  const { rerender } = render(view(true));
  expect(screen.queryByRole("tablist")).toBeNull();
  expect(screen.getByRole("tabpanel")).toHaveTextContent("Current results");
  expect(screen.getByText("Archived results")).not.toBeVisible();
  rerender(view(false));
  expect(screen.getAllByRole("tab")).toHaveLength(1);
  expect(screen.getByRole("tab")).toHaveAttribute("aria-selected", "true");
  expect(screen.getAllByRole("tabpanel")).toHaveLength(1);
});
