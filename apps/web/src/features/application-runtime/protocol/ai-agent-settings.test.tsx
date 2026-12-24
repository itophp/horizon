import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeRead } from "@/lib/capabilities";
import { AIAgentBindings } from "./ai-agent-bindings";
import { AIAgentSettings } from "./ai-agent-settings";
import { PresentationPermissions } from "./component-registry";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "workspace",
    account: { id: 1 },
    identityBindingId: "binding",
  }),
}));
vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));

const agent = {
  id: "agent-generated",
  name: "Review Agent",
  version: 1,
  instruction: "Look for blockers",
  tools: [],
  modelProfile: "",
  maxIterations: 5,
};

function mount(element: React.ReactNode, path = "/ai-settings?tab=agents") {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={i18n}>
        <MemoryRouter initialEntries={[path]}>{element}</MemoryRouter>
      </I18nextProvider>
    </QueryClientProvider>,
  );
}

it("publishes long instructions and more than 24 capabilities selected by module", async () => {
  await changeLanguage("en", false);
  const emit = vi.fn().mockResolvedValue(true);
  const records = Array.from({ length: 31 }, (_, index) => ({
    name: "example.record.list" + index,
    version: "1.0.0",
    title: "List records",
    application: "example",
    applicationLabelKey: "admin:permissions.modules.record",
    module: "record",
  }));
  const tasks = ["list", "read"].map((action) => ({
    name: "project.task." + action,
    version: "1.0.0",
    title: action === "list" ? "List tasks" : "Read tasks",
    application: "project",
    applicationLabelKey: "admin:permissions.modules.project",
    module: "task",
  }));
  vi.mocked(runtimeRead).mockResolvedValue({
    agentToolOptions: [...records, ...tasks],
    agentToolLimit: 256,
  });
  const user = userEvent.setup();
  mount(
    <AIAgentSettings
      props={{ canPublish: true }}
      readOnly={false}
      emit={emit}
      data={{
        entries: [],
        revision: 9,
        agents: [agent, { ...agent, version: 2 }],
      }}
    />,
  );

  const list = screen.getByRole("table");
  expect(within(list).getAllByText("Review Agent")).toHaveLength(1);
  expect(within(list).getByText("Version 2")).toBeVisible();
  expect(screen.queryByText("Scene bindings")).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "New Agent" }));
  const dialog = screen.getByRole("dialog");
  expect(within(dialog).queryByLabelText("Agent ID")).not.toBeInTheDocument();
  await user.type(within(dialog).getByLabelText("Agent name"), "Blockers");
  const instruction = "查".repeat(4000) + "结尾";
  await user.click(within(dialog).getByLabelText("Instructions"));
  await user.paste(instruction);
  await user.click(
    within(dialog).getByRole("radio", { name: "Select capabilities" }),
  );
  await user.type(within(dialog).getByRole("searchbox"), "tasks");
  await user.click(
    await within(dialog).findByRole("checkbox", { name: /select all.*task/i }),
  );
  await user.clear(within(dialog).getByRole("searchbox"));
  expect(
    within(dialog).getByRole("checkbox", { name: /list tasks/i }),
  ).toBeChecked();
  await user.click(
    within(dialog).getByRole("checkbox", { name: /select all.*record/i }),
  );
  expect(within(dialog).getByText("33 of 256 selected")).toBeVisible();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.config.read",
    { toolSearch: {} },
    expect.any(AbortSignal),
  );
  await user.click(
    within(dialog).getByRole("checkbox", { name: "Workspace identity" }),
  );
  await user.click(
    within(dialog).getByRole("button", { name: "Publish version" }),
  );
  expect(emit).toHaveBeenCalledWith(
    "publish",
    {
      baseRevision: 9,
      name: "Blockers",
      instruction,
      tools: expect.arrayContaining(
        [...tasks, ...records].map((item) => item.name + "@" + item.version),
      ),
      allTools: false,
      sceneOnly: false,
      contextSources: ["workspace"],
      modelProfile: "",
      maxIterations: 5,
    },
    { onError: expect.any(Function) },
  );
});

it("publishes a new version with the existing ID and the all-eligible policy", async () => {
  await changeLanguage("en", false);
  const emit = vi.fn().mockResolvedValue(true);
  const user = userEvent.setup();
  mount(
    <AIAgentSettings
      props={{ canPublish: true }}
      readOnly={false}
      emit={emit}
      data={{ entries: [], revision: 9, agents: [agent] }}
    />,
  );
  await user.click(screen.getByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Publish new version" }),
  );
  await user.click(screen.getByRole("radio", { name: "All eligible" }));
  await user.click(screen.getByRole("checkbox", { name: "Scenes only" }));
  expect(screen.getByText("Impact preview")).toBeVisible();
  expect(screen.getByText("Current")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Publish version" }));
  expect(emit).toHaveBeenCalledWith(
    "publish",
    expect.objectContaining({
      id: agent.id,
      name: agent.name,
      allTools: true,
      sceneOnly: true,
      tools: [],
    }),
    { onError: expect.any(Function) },
  );
});

it("uses the shared pagination and row menu for the Agent list", async () => {
  await changeLanguage("en", false);
  const user = userEvent.setup();
  mount(
    <PresentationPermissions.Provider value={["ai.usage.summary"]}>
      <AIAgentSettings
        props={{}}
        readOnly={false}
        emit={vi.fn()}
        data={{
          entries: [],
          revision: 9,
          agents: [
            agent,
            ...Array.from({ length: 8 }, (_, index) => ({
              ...agent,
              id: `agent-filler-${index}`,
              name: `Agent ${index}`,
            })),
          ],
        }}
      />
    </PresentationPermissions.Provider>,
    "/ai-settings?tab=agents&agentQuery=Review",
  );
  expect(screen.queryByText("Agent 0")).not.toBeInTheDocument();
  await user.clear(screen.getByRole("textbox", { name: "Search this list…" }));
  expect(screen.queryByText(agent.name)).not.toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Next" }));
  const row = screen.getByRole("row", { name: /Review Agent/ });
  await user.click(within(row).getByRole("button", { name: "Actions" }));
  const history = await screen.findByRole("menuitem", {
    name: "Version history",
  });
  expect(
    screen.queryByRole("menuitem", { name: "Publish new version" }),
  ).not.toBeInTheDocument();
  await user.click(history);
  expect(
    within(screen.getByRole("dialog")).getByRole("link", {
      name: "View usage",
    }),
  ).toHaveAttribute("href", "/ai/usage?agent=agent-generated&agentVersion=1");
});

it("edits existing scene bindings in the separate assignments panel", async () => {
  await changeLanguage("en", false);
  const emit = vi.fn().mockResolvedValue(true);
  vi.mocked(runtimeRead).mockResolvedValue({
    agentOptions: [{ ref: "agent-generated@1", name: agent.name, version: 1 }],
  });
  const user = userEvent.setup();
  mount(
    <AIAgentBindings
      props={{ canBind: true }}
      readOnly={false}
      emit={emit}
      data={{
        entries: [],
        revision: 9,
        agents: [agent],
        agentScenes: [
          {
            slot: "component:project.blockers",
            name: "Project blockers",
            kind: "component",
            required: true,
            ref: "agent-generated@1",
          },
        ],
      }}
    />,
  );
  await user.click(screen.getByRole("button", { name: "Edit binding" }));
  expect(
    screen.getByRole("dialog", { name: "Project blockers" }),
  ).toBeVisible();
  expect(
    screen.queryByText("component:project.blockers"),
  ).not.toBeInTheDocument();
  expect(screen.getByRole("combobox", { name: "Agent version" })).toHaveValue(
    "Review Agent · Version 1",
  );
  await user.click(screen.getByRole("button", { name: "Clear binding" }));
  expect(screen.getByText(/clearing this binding stops/i)).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Save binding" }));
  expect(emit).toHaveBeenCalledExactlyOnceWith(
    "bind",
    { baseRevision: 9, slot: "component:project.blockers", ref: "" },
    { onError: expect.any(Function) },
  );
});

it("searches scenes by display name and rolls back a default to a permitted earlier version", async () => {
  await changeLanguage("en", false);
  const emit = vi.fn().mockResolvedValue(true);
  const versions = [
    agent,
    { ...agent, version: 2, instruction: "Other instructions" },
    { ...agent, version: 3, sceneOnly: true },
  ];
  vi.mocked(runtimeRead).mockResolvedValue({
    agentOptions: versions.map((a) => ({
      ref: a.id + "@" + a.version,
      name: a.name,
      version: a.version,
    })),
  });
  const user = userEvent.setup();
  mount(
    <AIAgentBindings
      props={{ canBind: true }}
      readOnly={false}
      emit={emit}
      data={{
        entries: [],
        revision: 6,
        agents: versions,
        agentScenes: [
          {
            slot: "workbench:default",
            kind: "workbench",
            name: "",
            required: false,
            ref: agent.id + "@2",
          },
          {
            slot: "component:locked",
            name: "Locked analysis",
            kind: "component",
            required: true,
            fixed: true,
            ref: agent.id + "@1",
          },
          {
            slot: "workflow:internal/1/step",
            name: "Task review",
            kind: "workflow",
            required: true,
          },
        ],
      }}
    />,
  );
  expect(screen.getByText("Fixed reference")).toBeVisible();
  expect(screen.getByText("Requires configuration")).toBeVisible();
  expect(screen.getAllByRole("button", { name: "Edit binding" })).toHaveLength(
    2,
  );
  await user.type(
    screen.getByRole("textbox", { name: "Search this list…" }),
    "Workbench",
  );
  await user.click(screen.getByRole("button", { name: "Edit binding" }));
  const picker = screen.getByRole("combobox", { name: "Agent version" });
  await user.click(picker);
  const option = await screen.findByRole("option", {
    name: "Review Agent · Version 1",
  });
  expect(
    screen.queryByRole("option", { name: "Review Agent · Version 3" }),
  ).not.toBeInTheDocument();
  await user.click(option);
  expect(screen.getByText("Other instructions")).toBeVisible();
  expect(screen.getByText("Look for blockers")).toBeVisible();
  await user.click(
    screen.getByRole("button", { name: "Restore previous version" }),
  );
  expect(emit).toHaveBeenCalledExactlyOnceWith(
    "bind",
    { baseRevision: 6, slot: "workbench:default", ref: agent.id + "@1" },
    { onError: expect.any(Function) },
  );
});

it("shows fixed and missing versions without leaking raw references or editing on read only panels", async () => {
  await changeLanguage("en", false);
  mount(
    <AIAgentBindings
      props={{ canBind: true }}
      readOnly
      emit={vi.fn()}
      data={{
        entries: [],
        revision: 1,
        agentScenes: [
          {
            slot: "event:private",
            name: "Daily reminders",
            kind: "event",
            required: true,
            ref: "missing@99",
          },
          {
            slot: "assistant:browser",
            kind: "assistant",
            name: "",
            required: false,
          },
          {
            slot: "assistant:chat",
            kind: "assistant",
            name: "",
            required: false,
          },
          {
            slot: "knowledge:answer",
            kind: "knowledge",
            name: "",
            required: true,
          },
          {
            slot: "workbench:default",
            kind: "workbench",
            name: "",
            required: true,
          },
        ],
      }}
    />,
  );
  expect(screen.getByText("Unavailable version")).toBeVisible();
  expect(screen.getByText("Built-in Agent")).toBeVisible();
  expect(screen.getByText("Direct model call")).toBeVisible();
  expect(screen.getByText("Requires configuration")).toBeVisible();
  expect(screen.getByText("Manual selection")).toBeVisible();
  expect(
    screen.queryByText(/event:private|missing@99/),
  ).not.toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: "Edit binding" }),
  ).not.toBeInTheDocument();
});
