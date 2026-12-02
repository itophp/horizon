import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, useLocation } from "react-router";
import { createInstance } from "i18next";
import en from "@/i18n/locales/en/showcase.json";
import enGovernance from "@/i18n/locales/en/governance.json";
import { ProjectForm } from "./form";
import { InteractionLab } from "./interaction-lab";
import { Records } from "./records";
import { projects } from "./catalog";
import { expect, it, onTestFinished, vi } from "vitest";
function LocationProbe() {
  const location = useLocation();
  return <output data-testid="showcase-location">{location.search}</output>;
}
async function language() {
  const i = createInstance();
  await i.init({
    lng: "en",
    resources: { en: { showcase: en, governance: enGovernance } },
  });
  return i;
}
it("preserves input after failed submission and allows a successful retry", async () => {
  const user = userEvent.setup();
  const saved = vi.fn();
  render(
    <I18nextProvider i18n={await language()}>
      <ProjectForm onSaved={saved} />
    </I18nextProvider>,
  );
  await user.click(screen.getByRole("button", { name: "Continue" }));
  expect(screen.getByRole("alert")).toHaveTextContent(en.valid);
  await user.type(
    screen.getByRole("textbox", { name: en.name }),
    "Quarterly launch",
  );
  await user.click(screen.getByRole("button", { name: "Continue" }));
  await user.click(screen.getByRole("button", { name: "Continue" }));
  await user.click(screen.getByRole("checkbox", { name: en.simulate }));
  await user.click(screen.getByRole("button", { name: en.save }));
  expect(screen.getByRole("alert")).toHaveTextContent(en.failed);
  expect(saved).not.toHaveBeenCalled();
  await user.click(screen.getByRole("checkbox", { name: en.simulate }));
  await user.click(screen.getByRole("button", { name: en.save }));
  expect(saved).toHaveBeenCalledWith(en.saved, "Quarterly launch");
});
it("filters records and applies a bulk state change", async () => {
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={await language()}>
      <MemoryRouter initialEntries={["/?engine=6"]}>
        <Records state="normal" onNew={vi.fn()} />
      </MemoryRouter>
    </I18nextProvider>,
  );
  await user.type(screen.getByRole("textbox", { name: en.search }), "Atlas");
  expect(screen.getAllByRole("row")).toHaveLength(3);
  await user.click(screen.getByRole("checkbox", { name: "2 selected" }));
  await user.click(screen.getByRole("button", { name: en.batch }));
  expect(screen.getAllByText(en.done)).toHaveLength(2);
});

it("combines the organization scope with status tabs and clears both", async () => {
  const { ListPatterns } = await import("./list-patterns");
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={await language()}>
      <MemoryRouter initialEntries={["/?pattern=listing"]}>
        <ListPatterns created={[]} renamed={{}} onNew={vi.fn()} />
      </MemoryRouter>
    </I18nextProvider>,
  );
  await user.click(screen.getByRole("button", { name: en.platformTeam }));
  expect(screen.getByText("8 records", { exact: true })).toBeVisible();
  await user.click(screen.getByRole("tab", { name: en.review }));
  expect(screen.getByRole("heading", { name: en.empty })).toBeVisible();
  await user.click(screen.getByRole("button", { name: en.clear }));
  expect(screen.getByText("24 records", { exact: true })).toBeVisible();
});

it("filters ERP inventory by warehouse and opens purchase line items", async () => {
  const { ErpWorkspace } = await import("./erp-workspace");
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={await language()}>
      <MemoryRouter useTransitions={false}>
        <ErpWorkspace />
      </MemoryRouter>
    </I18nextProvider>,
  );
  await user.click(screen.getByRole("tab", { name: en.erpProcurement }));
  await user.type(
    screen.getByRole("textbox", { name: en.search }),
    "PO-202611-018",
  );
  expect(screen.getAllByRole("row")).toHaveLength(2);
  await user.click(screen.getByRole("button", { name: "PO-202611-018" }));
  expect(screen.getByRole("dialog")).toBeVisible();
  expect(screen.getByRole("tab", { name: en.erpLines })).toBeVisible();
});

it("moves kanban cards by drag and drop and through the card menu", async () => {
  const { WorkViews } = await import("./work-views");
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={await language()}>
      <WorkViews />
    </I18nextProvider>,
  );
  const doing = screen.getByRole("region", { name: en.boardDoing });
  const review = screen.getByRole("region", { name: en.boardReviewStage });
  expect(within(doing).getByText(projects[0])).toBeVisible();
  const atlasCard = within(doing)
    .getByText(projects[0])
    .closest(".sc-board-card");
  expect(atlasCard).not.toBeNull();
  fireEvent.dragStart(atlasCard as HTMLElement);
  fireEvent.drop(review);
  expect(within(review).getByText(projects[0])).toBeVisible();
  expect(screen.getByRole("status")).toHaveTextContent(
    en.boardMoved
      .replace("{{card}}", projects[0])
      .replace("{{column}}", en.boardReviewStage),
  );
  await user.click(
    within(review).getByRole("button", {
      name: en.boardActionsFor.replace("{{card}}", projects[0]),
    }),
  );
  await user.click(
    await screen.findByRole("menuitem", { name: en.boardMoveBack }),
  );
  expect(within(doing).getByText(projects[0])).toBeVisible();
});

it("filters the command palette and navigates with the keyboard", async () => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  const scroll = Object.getOwnPropertyDescriptor(
    HTMLElement.prototype,
    "scrollIntoView",
  );
  Object.defineProperty(HTMLElement.prototype, "scrollIntoView", {
    configurable: true,
    value: vi.fn(),
  });
  onTestFinished(() => {
    vi.unstubAllGlobals();
    if (scroll)
      Object.defineProperty(HTMLElement.prototype, "scrollIntoView", scroll);
    else Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
  });
  render(
    <MemoryRouter initialEntries={["/?pattern=interactionLab"]}>
      <LocationProbe />
      <I18nextProvider i18n={await language()}>
        <QueryClientProvider client={new QueryClient()}>
          <InteractionLab />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByRole("button", { name: en.commandOpen }));
  const palette = await screen.findByRole("dialog", { name: en.commandTitle });
  const search = within(palette).getByRole("combobox", {
    name: en.commandTitle,
  });
  search.focus();
  fireEvent.change(search, { target: { value: "review" } });
  expect(
    await within(palette).findByRole("option", {
      name: new RegExp(en.reviewDesk),
    }),
  ).toBeVisible();
  expect(
    within(palette).queryByRole("option", { name: en.commandTheme }),
  ).toBeNull();
  fireEvent.keyDown(search, { key: "Enter", code: "Enter" });
  expect(screen.getByTestId("showcase-location")).toHaveTextContent(
    "pattern=reviewDesk",
  );
});

it("validates inline edits before saving a row", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/?pattern=interactionLab"]}>
      <I18nextProvider i18n={await language()}>
        <QueryClientProvider client={new QueryClient()}>
          <InteractionLab />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  const row = within(
    screen.getByRole("row", { name: new RegExp(projects[0]) }),
  );
  fireEvent.click(row.getByRole("button", { name: en.inlineEdit }));
  const title = row.getByRole("textbox", { name: en.name });
  const save = row.getByRole("button", { name: en.save });
  fireEvent.change(title, { target: { value: "" } });
  await user.click(save);
  expect(screen.getByRole("alert")).toHaveTextContent(en.inlineValidTitle);
  fireEvent.change(title, { target: { value: "Northstar refresh" } });
  const quantity = row.getByRole("spinbutton", { name: en.inlineQty });
  fireEvent.change(quantity, { target: { value: "" } });
  await user.click(save);
  expect(screen.getByRole("alert")).toHaveTextContent(en.inlineValidQty);
  fireEvent.change(quantity, { target: { value: "32" } });
  await user.click(save);
  expect(row.getByText("Northstar refresh")).toBeVisible();
  expect(row.getByText(en.inlineSaved)).toBeVisible();
});

it("adds, rejects duplicate, and removes tags", async () => {
  const user = userEvent.setup();
  render(
    <MemoryRouter initialEntries={["/?pattern=interactionLab"]}>
      <I18nextProvider i18n={await language()}>
        <QueryClientProvider client={new QueryClient()}>
          <InteractionLab />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  const input = screen.getByRole("textbox", { name: en.tagsTitle });
  await user.type(input, "Delivery{Enter}");
  expect(screen.getByText("Delivery")).toBeVisible();
  await user.type(input, "Delivery{Enter}");
  expect(screen.getByRole("alert")).toHaveTextContent(en.tagsDuplicate);
  await user.click(
    screen.getByRole("button", {
      name: en.tagRemove.replace("{{tag}}", "Design"),
    }),
  );
  expect(screen.queryByText("Design")).toBeNull();
});
