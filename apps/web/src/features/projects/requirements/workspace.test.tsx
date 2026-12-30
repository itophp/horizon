import { StrictMode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { createInstance } from "i18next";
import { I18nextProvider } from "react-i18next";
import { expect, it, vi } from "vitest";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { projectTranslations } from "../translations";
import { emptyDocument, type RequirementDocument } from "./model";
import { RequirementWorkspace } from "./workspace";

vi.mock("./graph-surface", () => ({ GraphSurface: () => null }));
const en = createInstance();
await en.init({ lng: "en", resources: projectTranslations });
function fixture(name: string): RequirementDocument {
  const row = { name, version: "1.0" };
  return {
    ...emptyDocument(),
    apps: [{ ...row, id: "APP", group: "OA" }],
    flows: [{ ...row, id: "F03", featureIds: ["G02", "G03"] }],
    features: [
      { ...row, id: "G02", status: "retained" },
      { ...row, id: "G03", status: "change" },
    ],
    steps: [
      {
        ...row,
        id: "V2",
        role: "Gate",
        appId: "APP",
        flowId: "F03",
        storyIds: [],
        pageIds: [],
        fieldIds: [],
        edges: [],
      },
    ],
  };
}
function mount(preview = false, conflict = false) {
  const payloads: unknown[] = [];
  const emit = vi.fn<ComponentRendererProps["emit"]>(
    async (event, input, options) => {
      const id = (input as { planId: number }).planId;
      if (event === "plans")
        options?.onResult?.({
          items: [
            { id: 2, title: "P2" },
            { id: 3, title: "P3" },
          ],
        });
      if (event === "load")
        options?.onResult?.({
          revision: conflict && payloads.length ? 3 : 2,
          document: JSON.stringify(fixture(id === 2 ? "Verify" : "Recheck")),
          baselines: [
            {
              id: 7,
              revision: 1,
              document: JSON.stringify(fixture("Original")),
              confirmedBy: 4,
              confirmedAt: "2026-01-01",
            },
          ],
        });
      if (event === "save") {
        payloads.push(input);
        if (conflict) {
          options?.onError?.("conflict");
          return false;
        }
        options?.onResult?.({ revision: 3 });
      }
      return true;
    },
  );
  const permissions = [
    "planSearch",
    "workspaceGet",
    "batchApply",
    "baselineConfirm",
  ].map((n) => "project.requirement." + n);
  const router = createMemoryRouter([
    {
      path: "/",
      element: (
        <PresentationPermissions.Provider value={permissions}>
          <RequirementWorkspace
            data={{ id: 1, status: "active" }}
            readOnly={preview}
            props={{}}
            emit={emit}
          />
        </PresentationPermissions.Provider>
      ),
    },
  ]);
  render(
    <StrictMode>
      <I18nextProvider i18n={en}>
        <QueryClientProvider client={new QueryClient()}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </I18nextProvider>
    </StrictMode>,
  );
  return { emit, payloads, user: userEvent.setup() };
}
const cell = () => screen.findByRole("gridcell", { name: "V2, Step" });
it("keeps the edited value when a concurrent revision invalidates the save", async () => {
  const { user, emit } = mount(false, true);
  await user.dblClick(await cell());
  expect(emit.mock.calls.filter(([event]) => event === "plans")).toHaveLength(
    1,
  );
  const edit = screen.getByRole("textbox", { name: "Step" });
  await user.clear(edit);
  await user.type(edit, "Keep me{Enter}");
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  await screen.findByText(/The server has R3/);
  expect(await cell()).toHaveTextContent("Keep me");
  expect(screen.getByRole("button", { name: "Save draft" })).toBeDisabled();
});
it("does not load project data in preview", () => {
  const { emit } = mount(true);
  expect(emit).not.toHaveBeenCalled();
});
it("retains the local draft when changing plans and saves the selected revision through Runtime", async () => {
  const { user, payloads } = mount();
  await user.dblClick(await cell());
  const edit = screen.getByRole("textbox", { name: "Step" });
  await user.clear(edit);
  await user.type(edit, "Arrive{Enter}");
  expect(await cell()).toHaveTextContent("Arrive");
  async function plan(title: string) {
    await user.click(screen.getByRole("combobox", { name: "Project plan" }));
    await user.click(
      await screen.findByRole("option", { name: new RegExp(title) }),
    );
  }
  await plan("P3");
  expect(await cell()).toHaveTextContent("Recheck");
  await plan("P2");
  expect(await cell()).toHaveTextContent("Arrive");
  await user.click(screen.getByRole("button", { name: "Save draft" }));
  await waitFor(() => expect(payloads).toHaveLength(1));
  expect(payloads[0]).toMatchObject({
    planId: 2,
    expectedRevision: 2,
    operationKey: expect.any(String),
    document: expect.stringContaining("Arrive"),
  });
  await screen.findByText("Draft · R3");
}, 15000);
it("can inspect pinned versions without editing them", async () => {
  const { user } = mount();
  await cell();
  await user.click(screen.getByRole("combobox", { name: "Version" }));
  await user.click(await screen.findByRole("option", { name: /Baseline #7/ }));
  expect(await cell()).toHaveTextContent("Original");
  expect(screen.queryByRole("button", { name: "Save draft" })).toBeNull();
});
it("creates a feature through the library and undoes the draft change", async () => {
  const { user } = mount();
  await cell();
  await user.click(screen.getByRole("button", { name: "Edit features" }));
  await user.click(screen.getByRole("button", { name: /Create Features/ }));
  await user.type(screen.getByRole("textbox", { name: "Name" }), "Onsite");
  await user.click(screen.getByRole("button", { name: "Apply to draft" }));
  await user.keyboard("{Escape}");
  expect(await screen.findByText("Features · 3")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Undo" }));
  expect(screen.getByText("Features · 2")).toBeVisible();
});
