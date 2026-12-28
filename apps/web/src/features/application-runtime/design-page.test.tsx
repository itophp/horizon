import { readFileSync } from "node:fs";
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter, Route, Routes } from "react-router";
import { changeLanguage, i18n } from "@/i18n";
import { ApiError } from "@/api/client/request";
import { chooseOption } from "@/test/choose-option";
import type {
  RuntimeApplicationV2,
  RuntimeDefinitionView,
} from "@/api/generated/runtime";
import { ApplicationDesignPage } from "./design-page";
import { DesignContracts } from "./design-contracts";
import { runtimeUIContracts } from "@/api/generated/runtime";

const api = vi.hoisted(() => ({ read: vi.fn(), execute: vi.fn() }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },

    authorizationVersion: 1,
    // Reading definitions, proposing, validating and publishing are separate
    // grants of the application definition.
    permissions: [
      "application.runtime.definition.list",
      "application.runtime.definition.get",
      "application.runtime.definition.validate",
      "application.runtime.definition.propose",
      "application.runtime.definition.publish",
      "assistant:use",
      "orchestration.workflow.run",
    ],
  }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

const applications = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];

beforeEach(async () => {
  vi.resetAllMocks();
  await changeLanguage("en", false);
});

it("discovers a versioned layout and clears its detail when switching to components", async () => {
  const user = userEvent.setup();
  api.read.mockImplementation(async (_name, input) => {
    const contracts = runtimeUIContracts.filter(
      (item) => item.category === input.kind,
    );
    if (input.name) {
      return {
        contract: contracts.find(
          (item) => item.name + "@" + item.version === input.name,
        ),
      };
    }
    return {
      names: contracts
        .slice(0, 50)
        .map((item) => item.name + "@" + item.version),
      hasMore: false,
      nextOffset: 0,
    };
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <DesignContracts identity="test" />
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const kind = screen.getByRole("combobox", { name: "Contract type" });
  await user.selectOptions(kind, "layout");
  await user.click(await screen.findByRole("button", { name: "stack@1.1" }));
  expect(
    await screen.findByRole("heading", { name: "stack@1.1" }),
  ).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Properties" }));
  expect(screen.getByText(/"space-evenly"/)).toBeVisible();
  await user.selectOptions(kind, "element");
  expect(screen.queryByRole("heading", { name: "stack@1.1" })).toBeNull();
});

it("opens design for the application selected from its row", async () => {
  let revoked = false;
  const application = applications.find((app) => app.id === "projects")!;
  const view: RuntimeDefinitionView = {
    application,
    enabled: true,
    version: "2.0.0.1",
    digest: "a".repeat(64),
    revision: 2,
    publishedVersion: "2.0.0.0",
    proposalVersion: "2.0.0.1",
    readOnly: false,
  };
  api.read.mockImplementation(async (name: string) => {
    switch (name) {
      case "application.runtime.definition.list":
        return {
          items: [
            {
              applicationId: "projects",
              labelKey: "projects:heading",
              labelEn: "Projects",
              labelZhCN: "项目协作",
              version: "2.0.0.1",
              digest: "a",
              revision: 2,
            },
          ],
        };
      case "application.runtime.definition.get":
        if (revoked) throw new ApiError("forbidden", 403);
        return view;
      case "application.runtime.installation.get":
        return {
          installation: {
            pluginId: application.source,
            version: application.pluginVersion,
            status: "enabled",
            revision: 2,
            digest: "d",
            previousVersion: "",
            versionPolicy: "fixed",
          },
        };
      case "application.runtime.definition.validate":
        return { valid: true, code: "" };
      default:
        throw new Error(name);
    }
  });
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <MemoryRouter initialEntries={["/applications/design/projects"]}>
          <Routes>
            <Route
              path="/applications/design/:applicationId"
              element={<ApplicationDesignPage />}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  expect(
    await screen.findByRole("heading", { name: "Projects" }),
  ).toBeVisible();
  expect(screen.getByRole("link", { name: "Applications" })).toBeVisible();
  expect(
    screen.getByRole("tab", { name: "Candidate & publish" }),
  ).toBeVisible();
  const generate = screen.getByRole("button", { name: "Generate proposal" });
  expect(generate).toBeVisible();
  await userEvent.click(generate);
  expect(
    await screen.findByText("Describe the change is required."),
  ).toBeVisible();
  expect(
    await screen.findByRole("button", { name: "Publish candidate" }),
  ).toBeVisible();
  expect(screen.getByText("Application overview")).toBeVisible();
  expect(screen.queryByRole("combobox", { name: "Application" })).toBeNull();
  const user = userEvent.setup();
  await chooseOption(
    user,
    screen.getByRole("combobox", { name: "Design workflow" }),
    /Controlled change/,
  );
  expect(screen.getByText(/Parent 2\.0\.0\.1/)).toBeVisible();
  // Only the list grant remains effective. A failed refresh must invalidate
  // the old overview, activation controls and the reviewed parent.
  revoked = true;
  await user.click(screen.getByRole("button", { name: "Refresh version" }));
  await waitFor(() =>
    expect(
      screen.queryByRole("tab", { name: "Candidate & publish" }),
    ).toBeNull(),
  );
  expect(screen.queryByText("Application overview")).toBeNull();
  expect(screen.queryByText(/Parent 2\.0\.0\.1/)).toBeNull();
  expect(generate).toBeDisabled();
  expect(api.execute).not.toHaveBeenCalled();
});
