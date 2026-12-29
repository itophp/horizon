import { useState } from "react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { expect, it, vi } from "vitest";
import { projectTranslations } from "../../translations";
import { emptyDocument, type RequirementDocument } from "../model";
import { Modules } from "./navigation";
import { StoryModules } from "./story-modules";

const en = createInstance();
await en.init({ lng: "en", resources: projectTranslations });
const button = (name: string) => screen.getByRole("button", { name });

function example(): RequirementDocument {
  return {
    ...emptyDocument(),
    apps: [
      { id: "A", name: "Visitors", version: "v3", group: "OA" },
      { id: "B", name: "Recruitment", version: "v1", group: "HR" },
    ],
    stories: ["Invite", "Approve", "Draft"].map((name, index) => ({
      id: name,
      version: "r1",
      name,
      description: "",
      source: "",
      acceptance: "",
      ...(index < 2 ? { appId: "A" } : {}),
    })),
    flows: [
      {
        id: "F",
        appId: "B",
        name: "Apply",
        storyIds: ["Invite", "Draft"],
        version: "1.0",
        featureIds: [],
      },
    ],
  };
}

function mount(initial = example(), readOnly = false) {
  const onSelect = vi.fn<(id?: string) => void>();
  const onChange = vi.fn<(next: RequirementDocument) => void>();
  function Host() {
    const [doc, setDoc] = useState(initial);
    const [appId, setAppId] = useState<string>();
    return (
      <StoryModules
        doc={doc}
        readOnly={readOnly}
        appId={appId}
        onSelect={(id) => {
          onSelect(id);
          setAppId(id);
        }}
        onChange={(next) => {
          onChange(next);
          setDoc(next);
        }}
      />
    );
  }
  render(
    <I18nextProvider i18n={en}>
      <Host />
    </I18nextProvider>,
  );
  return { user: userEvent.setup(), onChange, onSelect };
}

it("counts stories by their own module, offers empty modules and lets readers switch without any process controls", async () => {
  const { user, onSelect, onChange } = mount(example(), true);
  expect(screen.getAllByRole("button")).toHaveLength(4);
  expect(screen.queryByText("Apply")).toBeNull();
  expect(button("All stories")).toHaveAttribute("aria-current", "true");
  for (const [name, count, id] of [
    ["Visitors", "2", "A"],
    ["Recruitment", "0", "B"],
    ["Unassigned", "1", ""],
    ["All stories", "3", undefined],
  ] as const) {
    const row = button(name);
    expect(row).not.toHaveAttribute("aria-expanded");
    expect(within(row).getByText(count)).toBeTruthy();
    await user.click(row);
    expect(onSelect).toHaveBeenLastCalledWith(id);
    expect(row).toHaveAttribute("aria-current", "true");
  }
  expect(onChange).not.toHaveBeenCalled();
});

it("creates and selects a module in an empty project without opening a process editor", async () => {
  const { user, onSelect, onChange } = mount(emptyDocument());
  await user.click(button("New module"));
  await user.type(
    screen.getByRole("textbox", { name: "Module name" }),
    " Front desk ",
  );
  await user.click(button("Create"));
  expect(
    await screen.findByRole("button", { name: "Front desk" }),
  ).toHaveAttribute("aria-current", "true");
  expect(screen.queryByRole("dialog")).toBeNull();
  const doc = onChange.mock.lastCall![0];
  expect(onSelect).toHaveBeenLastCalledWith(doc.apps[0].id);
  expect(doc.apps).toHaveLength(1);
  expect({ ...doc, apps: [] }).toEqual(emptyDocument());
  expect(screen.queryByRole("button", { name: "New process" })).toBeNull();
});

it("uses the existing duplicate-name check and renames without touching stories or process references", async () => {
  const initial = example();
  const { user, onChange } = mount(initial);
  await user.click(button("Visitors"));
  await user.click(screen.getAllByRole("button", { name: "Edit module" })[0]);
  const name = screen.getByRole("textbox", { name: "Module name" });
  await user.clear(name);
  await user.type(name, "Recruitment");
  await user.click(button("Confirm"));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "This name already exists",
  );
  expect(onChange).not.toHaveBeenCalled();
  await user.clear(name);
  await user.type(name, "Guests");
  await user.click(button("Confirm"));
  expect(await screen.findByRole("button", { name: "Guests" })).toHaveAttribute(
    "aria-current",
    "true",
  );
  expect(onChange).toHaveBeenCalledWith({
    ...initial,
    apps: [{ ...initial.apps[0], name: "Guests" }, initial.apps[1]],
  });
});

it("preserves process navigation, collapse and creation in the shared panel", async () => {
  const user = userEvent.setup();
  const go = vi.fn(),
    edit = vi.fn();
  const doc = example();
  render(
    <I18nextProvider i18n={en}>
      <Modules
        doc={doc}
        readOnly={false}
        flow={doc.flows[0]}
        go={go}
        edit={edit}
      />
    </I18nextProvider>,
  );
  await user.click(button("Apply"));
  expect(go).toHaveBeenCalledWith("F");
  await user.click(button("Recruitment"));
  expect(button("Recruitment")).toHaveAttribute("aria-expanded", "false");
  expect(screen.queryByRole("button", { name: "Apply" })).toBeNull();
  await user.click(button("New process in Recruitment"));
  expect(button("Recruitment")).toHaveAttribute("aria-expanded", "true");
  expect(edit).toHaveBeenCalledWith({ kind: "flows", appId: "B" });
});
it("blocks deleting modules used by stories or processes, including outside the selected module", async () => {
  const { user, onChange } = mount();
  for (const [name, reference] of [
    ["Visitors", "Invite"],
    ["Recruitment", "Apply"],
  ]) {
    await user.click(button("Delete module " + name));
    const dialog = screen.getByRole("dialog");
    expect(dialog).toHaveTextContent(reference);
    expect(
      within(dialog).queryByRole("button", { name: "Delete module" }),
    ).toBeNull();
    await user.keyboard("{Escape}");
  }
  expect(onChange).not.toHaveBeenCalled();
  expect(
    screen.queryByRole("button", { name: "Delete module Unassigned" }),
  ).toBeNull();
});
it("returns to All stories after confirming deletion of the selected empty module", async () => {
  const doc = example();
  doc.apps.push({ id: "C", name: "Unused", version: "1", group: "" });
  const { user, onChange } = mount(doc);
  await user.click(button("Unused"));
  await user.click(button("Delete module Unused"));
  await user.click(button("Cancel"));
  expect(onChange).not.toHaveBeenCalled();
  await user.click(button("Delete module Unused"));
  await user.click(button("Delete module"));
  expect(onChange).toHaveBeenCalledWith(example());
  expect(button("All stories")).toHaveAttribute("aria-current", "true");
  expect(screen.queryByRole("button", { name: "Unused" })).toBeNull();
});
