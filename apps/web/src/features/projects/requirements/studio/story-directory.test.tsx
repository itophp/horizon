import { FormProvider } from "react-hook-form";
import { MemoryRouter } from "react-router";
import { useStoryEntry } from "./story-entry";
import { useState } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { expect, it, vi } from "vitest";
import { projectTranslations } from "../../translations";
import { emptyDocument, type RequirementDocument } from "../model";
import { StoryDirectory } from "./story-directory";
import { appendStories } from "./story-rows";

const en = createInstance();
await en.init({ lng: "en", resources: projectTranslations });

function Directory(
  props: Pick<
    React.ComponentProps<typeof StoryDirectory>,
    "doc" | "readOnly" | "onChange"
  >,
) {
  const [selectedModule, onSelect] = useState<string>();
  return (
    <MemoryRouter>
      <StoryDirectory
        {...props}
        selectedModule={selectedModule}
        onSelect={onSelect}
      />
    </MemoryRouter>
  );
}
function mount(initial = emptyDocument(), readOnly = false) {
  const onChange = vi.fn<(next: RequirementDocument) => void>();
  function Host() {
    const [doc, setDoc] = useState(initial);
    const entry = useStoryEntry();
    return (
      <FormProvider {...entry}>
        <Directory
          doc={doc}
          readOnly={readOnly}
          onChange={(next) => {
            onChange(next);
            setDoc(next);
          }}
        />
      </FormProvider>
    );
  }
  render(
    <I18nextProvider i18n={en}>
      <Host />
    </I18nextProvider>,
  );
  return {
    user: userEvent.setup(),
    onChange,
    latest: () => onChange.mock.lastCall![0],
  };
}

const textbox = (name: string) => screen.getByRole("textbox", { name });
const button = (name: string) => screen.getByRole("button", { name });
const select = (name: string) => screen.getByRole("combobox", { name });

it("starts in an empty project and adds, edits, pastes and removes stories directly in the grid", async () => {
  const { user, latest } = mount();
  expect(screen.getAllByRole("columnheader").map((h) => h.textContent)).toEqual(
    [
      "Story title",
      "Role",
      "Business module",
      "Story narrative",
      "Linked processes",
      "Development status",
      "Actions",
    ],
  );
  await user.type(textbox("Story title"), "Visit");
  await user.type(textbox("Role"), "Staff");
  await user.type(
    textbox("Story narrative"),
    "Apply{Shift>}{Enter}{/Shift}Wait{Enter}",
  );
  expect(latest().stories[0]).toMatchObject({
    name: "Visit",
    role: "Staff",
    description: "Apply\nWait",
  });
  await user.click(button("Role for Visit"));
  await user.type(textbox("Role for Visit"), "Guest{Enter}", {
    skipClick: true,
  });
  expect(latest().stories[0].role).toBe("Guest");
  await user.click(textbox("Story title"));
  await user.paste(
    "Approve\tManager\tCheck date\tInterview\tApproved\nNotify\tHR",
  );
  expect(latest().stories).toMatchObject([
    { name: "Visit" },
    {
      name: "Approve",
      role: "Manager",
      source: "Interview",
      acceptance: "Approved",
    },
    { name: "Notify", role: "HR" },
  ]);
  await user.click(button("Delete story Visit"));
  expect(latest().stories.map((s) => s.name)).toEqual(["Approve", "Notify"]);
  expect({ ...latest(), stories: [] }).toEqual(emptyDocument());
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("keeps a draft intact on paste and rejects an invalid batch without partial changes", async () => {
  const { user, onChange } = mount();
  await user.type(textbox("Role"), "HR");
  await user.click(textbox("Story title"));
  await user.paste("Notify\tGuest\nAdmit\tGuard");
  expect(screen.getByRole("alert").textContent).toContain("Add or clear");
  expect(screen.getByDisplayValue("HR")).toBeTruthy();
  await user.keyboard("{Escape}");
  await user.paste("Visit\tGuest\n\tHR");
  expect(screen.getByRole("alert").textContent).toContain("Title is required");
  expect(onChange).not.toHaveBeenCalled();
  await user.type(textbox("Story title"), "Visit");
  await user.click(button("Add"));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(onChange).toHaveBeenCalledTimes(1);
});

function classified() {
  return appendStories(emptyDocument(), [
    {
      name: "Check badge",
      role: "Guard",
      moduleName: "Visitors",
      description: "# Scan\nConfirm identity",
    },
    { name: "Clock in", role: "Guard", moduleName: "Attendance" },
    { name: "Invite", role: "HR", moduleName: "Visitors" },
    { name: "Draft" },
  ]);
}

it("combines role, module and free text in read-only mode, keeping the module when clearing the toolbar", async () => {
  const { user, onChange } = mount(classified(), true);
  const role = select("Filter by role");
  const module = button("Visitors");
  const search = screen.getByRole("searchbox");
  expect(within(role).getAllByRole("option", { name: "Guard" })).toHaveLength(
    1,
  );
  await user.selectOptions(role, "Guard");
  expect(screen.queryByText("Invite")).toBeNull();
  await user.click(module);
  expect(screen.queryByText("Clock in")).toBeNull();
  await user.click(button("View story Check badge"));
  expect(screen.getByRole("heading", { name: "Scan" })).toBeTruthy();
  await user.type(search, "attendance");
  expect(screen.getByText("No matching stories")).toBeTruthy();
  expect(within(screen.getByRole("table")).queryByRole("heading")).toBeNull();
  await user.click(button("Clear filters"));
  expect(module).toHaveAttribute("aria-current", "true");
  expect(
    screen.getAllByRole("button", { name: /^(View|Collapse) story/ }),
  ).toHaveLength(2);
  await user.click(button("All stories"));
  expect(
    screen.getAllByRole("button", { name: /^(View|Collapse) story/ }),
  ).toHaveLength(4);
  await user.type(search, "visitors");
  expect(
    screen.getAllByRole("button", { name: /^(View|Collapse) story/ }),
  ).toHaveLength(2);
  expect(screen.getByText("Invite")).toBeTruthy();
  expect(screen.getByText("Check badge")).toBeTruthy();
  expect(onChange).not.toHaveBeenCalled();
});

it("does not keep filtering by a module that disappeared on undo", async () => {
  const user = userEvent.setup();
  const doc = classified();
  const view = (snapshot: RequirementDocument) => (
    <I18nextProvider i18n={en}>
      <Directory doc={snapshot} readOnly onChange={vi.fn()} />
    </I18nextProvider>
  );
  const { rerender } = render(view(doc));
  await user.click(button("Attendance"));
  expect(screen.queryByText("Draft")).toBeNull();
  rerender(view(appendStories(emptyDocument(), [{ name: "Draft" }])));
  expect(screen.getByText("Draft")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
});

it("filters blank values, assigns the current folder and moves a story in its details", async () => {
  const { user, latest } = mount(classified());
  await user.selectOptions(select("Filter by role"), "No role");
  await user.click(button("Unassigned"));
  expect(button("View story Draft")).toBeTruthy();
  expect(screen.getAllByRole("button", { name: /^View story/ })).toHaveLength(
    1,
  );
  await user.type(textbox("Story title"), "Approve");
  await user.type(textbox("Role"), "HR");
  await user.click(button("Visitors"));
  await user.click(button("Add"));
  const doc = latest();
  expect(doc.stories.at(-1)).toMatchObject({
    name: "Approve",
    role: "HR",
    appId: doc.apps[0].id,
  });
  expect(screen.queryByRole("button", { name: "Clear filters" })).toBeNull();
  await user.click(button("All stories"));
  await user.selectOptions(select("Business module for Approve"), "Attendance");
  expect(latest().stories.at(-1)?.appId).toEqual(doc.apps[1].id);
  await user.selectOptions(select("Business module for Approve"), "");
  expect(latest().stories.at(-1)).not.toHaveProperty("appId");
  expect(latest().flows).toEqual([]);
});

it("pastes a six-column spreadsheet with modules without losing the narrative or acceptance criteria", async () => {
  const { user, latest } = mount(classified());
  await user.click(button("Attendance"));
  await user.click(textbox("Story title"));
  await user.paste(
    "Verify\tGuard\tVisitors\tCheck pass\tWorkshop\tAccepted\nHire\tHR\tRecruiting\tReview CV\tCall\tInvited",
  );
  const doc = latest();
  expect(doc.apps.map((app) => app.name)).toEqual([
    "Visitors",
    "Attendance",
    "Recruiting",
  ]);
  expect(doc.stories.slice(-2)).toMatchObject([
    {
      name: "Verify",
      appId: doc.apps[0].id,
      description: "Check pass",
      source: "Workshop",
      acceptance: "Accepted",
    },
    {
      name: "Hire",
      appId: doc.apps[2].id,
      description: "Review CV",
      source: "Call",
      acceptance: "Invited",
    },
  ]);
  expect(button("View story Hire")).toBeTruthy();
  expect(doc.flows).toEqual([]);
});

function existing() {
  const doc = appendStories(emptyDocument(), [
    {
      name: "Visit",
      role: "Guest",
      description: "# Pass\nRequest\n## Details\nBadge",
      source: "Workshop",
      acceptance: "Issued",
    },
  ]);
  doc.flows.push({
    id: "f1",
    name: "Check-in",
    version: "1",
    featureIds: [],
    storyIds: [doc.stories[0].id],
  });
  return doc;
}

it("searches only story data while preserving deletion protection for existing references", async () => {
  const { user, onChange } = mount(existing());
  const search = screen.getByRole("searchbox");
  expect(screen.getByRole("link", { name: "Check-in" })).toHaveAttribute(
    "href",
    "/?tab=requirements&flowId=f1",
  );
  await user.type(search, "Check-in");
  expect(screen.getByText("No matching stories")).toBeTruthy();
  for (const text of ["Visit", "guest", "badge", "workshop", "issued"]) {
    await user.clear(search);
    await user.type(search, text);
    expect(button("View story Visit")).toBeTruthy();
  }
  await user.click(button("Delete story Visit"));
  expect(screen.getByRole("alert").textContent).toContain("Check-in");
  expect(onChange).not.toHaveBeenCalled();
});

it("filters unlinked stories within the selected module and role without editing data", async () => {
  const doc = classified();
  doc.flows.push({ ...existing().flows[0], storyIds: [doc.stories[0].id] });
  const { user, onChange } = mount(doc, true);
  await user.click(button("Visitors"));
  await user.click(button("Unlinked stories only"));
  expect(screen.queryByText("Check badge")).toBeNull();
  expect(screen.queryByText("Clock in")).toBeNull();
  expect(button("View story Invite")).toBeTruthy();
  await user.selectOptions(select("Filter by role"), "Guard");
  expect(screen.getByText("No matching stories")).toBeTruthy();
  await user.click(button("Clear filters"));
  expect(button("Unlinked stories only")).toHaveAttribute(
    "aria-pressed",
    "false",
  );
  expect(screen.getByRole("link", { name: "Check-in" })).toBeTruthy();
  expect(onChange).not.toHaveBeenCalled();
});
it("shows the complete Markdown inline in read-only mode without any editing controls", async () => {
  const { user, onChange } = mount(existing(), true);
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(within(screen.getByRole("table")).getAllByRole("button")).toHaveLength(
    1,
  );
  await user.click(button("View story Visit"));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.getByRole("heading", { name: "Details" })).toBeTruthy();
  expect(screen.getByText("Badge")).toBeTruthy();
  await user.click(button("Collapse story Visit"));
  expect(within(screen.getByRole("table")).queryByRole("heading")).toBeNull();
  expect(onChange).not.toHaveBeenCalled();
});
it("keeps hidden fields editable in details even without a narrative", async () => {
  const doc = appendStories(emptyDocument(), [
    { name: "Pass", source: "Notes", acceptance: "Valid" },
  ]);
  const { user, latest } = mount(doc);
  const table = within(screen.getByRole("table"));
  expect(table.queryByText("Notes")).toBeNull();
  expect(table.queryByText("Valid")).toBeNull();
  expect(
    table.getByRole("combobox", { name: "Business module for Pass" }),
  ).toHaveDisplayValue("Unassigned");
  await user.click(button("View story Pass"));
  await user.click(button("Research source and excerpt for Pass"));
  await user.type(
    textbox("Research source and excerpt for Pass"),
    "{End} updated{Enter}",
    { skipClick: true },
  );
  expect(latest().stories[0]).toMatchObject({
    source: "Notes updated",
    acceptance: "Valid",
  });
  await user.click(button("Collapse story Pass"));
  expect(table.queryByText("Notes updated")).toBeNull();
});

it("adds three-column Excel rows to the selected module without changing flow associations", async () => {
  const { user, latest } = mount(classified());
  await user.click(button("Attendance"));
  await user.click(textbox("Story title"));
  await user.paste("Start\tStaff\tSwipe in\nFinish\tStaff\tSwipe out");
  const doc = latest();
  expect(doc.stories.slice(-2)).toMatchObject([
    { name: "Start", appId: doc.apps[1].id, description: "Swipe in" },
    { name: "Finish", appId: doc.apps[1].id, description: "Swipe out" },
  ]);
  expect(button("Attendance")).toHaveAttribute("aria-current", "true");
  expect(doc.flows).toEqual([]);
});
it("sets and clears a development status independently and filters untracked stories", async () => {
  const { user, latest } = mount(classified());
  await user.type(textbox("Story title"), "Review");
  await user.selectOptions(select("Development status"), "Testing");
  await user.click(button("Add"));
  expect(latest().stories.at(-1)?.developmentStatus).toBe("testing");
  expect(select("Development status")).toHaveValue("");
  await user.selectOptions(select("Filter by development status"), "Testing");
  expect(screen.queryByText("Draft")).toBeNull();
  await user.selectOptions(select("Development status for Review"), "Not set");
  expect(latest().stories.at(-1)).not.toHaveProperty("developmentStatus");
  await user.selectOptions(select("Filter by development status"), "Not set");
  expect(button("View story Review")).toBeTruthy();
  expect(button("View story Draft")).toBeTruthy();
});
it("chooses the module in the new row and moves an existing story directly from the table", async () => {
  const { user, latest } = mount(classified());
  await user.selectOptions(select("Business module"), "Attendance");
  await user.type(textbox("Story title"), "Off duty{Enter}");
  expect(latest().stories.at(-1)?.appId).toBe(latest().apps[1].id);
  expect(select("Business module")).toHaveDisplayValue("Unassigned");
  await user.click(button("Attendance"));
  await user.selectOptions(select("Business module for Off duty"), "Visitors");
  expect(
    screen.queryByRole("button", { name: "View story Off duty" }),
  ).toBeNull();
  await user.click(button("Visitors"));
  expect(select("Business module for Off duty")).toHaveDisplayValue("Visitors");
  expect(latest().flows).toEqual([]);
});
