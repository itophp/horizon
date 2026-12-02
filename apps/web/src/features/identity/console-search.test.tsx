import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Users } from "lucide-react";
import { useState } from "react";
import { MemoryRouter } from "react-router";
import { expect, it } from "vitest";
import { changeLanguage } from "@/i18n";
import { ConsoleSearch } from "./console-search";

function SearchFixture() {
  const [value, setValue] = useState("");
  return (
    <ConsoleSearch
      value={value}
      onChange={setValue}
      results={[
        {
          key: "accounts",
          label: "Alice",
          kind: "Account",
          href: "/accounts?q=Alice",
          icon: Users,
        },
      ]}
    />
  );
}

it("moves focus into search results and back to the input with the keyboard", async () => {
  await changeLanguage("en", false);
  const user = userEvent.setup();
  render(
    <MemoryRouter>
      <SearchFixture />
    </MemoryRouter>,
  );
  const input = screen.getByRole("textbox", { name: /search people/i });
  await user.keyboard("{Control>}k{/Control}");
  expect(input).toHaveFocus();
  await user.keyboard("Alice");
  const results = screen.getByRole("dialog", { name: "Search results" });
  const result = within(results).getByRole("link", { name: /Alice/ });
  expect(result).toHaveAttribute("href", "/accounts?q=Alice");
  await user.keyboard("{ArrowDown}");
  expect(result).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(input).toHaveValue("");
  await waitFor(() => expect(input).toHaveFocus());

  await user.keyboard("Alice");
  await user.click(
    within(screen.getByRole("dialog", { name: "Search results" })).getByRole(
      "button",
      { name: "Close" },
    ),
  );
  expect(input).toHaveValue("");
  await waitFor(() => expect(input).toHaveFocus());
});
