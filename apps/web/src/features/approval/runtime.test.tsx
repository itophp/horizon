import { StrictMode } from "react";
import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { runtimeNavigationFixture } from "@/features/application-runtime/navigation-fixture.test-utils";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { i18n } from "@/i18n";

const api = vi.hoisted(() => ({
  read: vi.fn(),
  execute: vi.fn(),
  permissions: [] as string[],
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 7 },
    permissions: api.permissions,
  }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: async () => definition,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));
const catalog = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const definition = catalog.find((app) => app.id === "approval");
if (!definition) throw new Error("Missing approval application");
const navigation = runtimeNavigationFixture([definition]);
const template = {
  id: 42,
  templateCode: "equipment",
  title: "Equipment",
  revision: 7,
};
const fields = [
  { key: "purpose", type: "text", label: "Purpose", required: true },
];
const request = {
  id: "request-a",
  instanceId: "request-a",
  templateCode: "equipment",
  title: "Equipment",
  version: 3,
  submittedAt: "2026-01-02T12:30:00Z",
  externalNo: "W-211",
  submissionStatus: "accepted",
  businessStatus: "pending",
  syncStatus: "synced",
};

beforeEach(async () => {
  await i18n.changeLanguage("en");
  api.permissions = [
    "approval.template.list",
    "approval.template.create",
    "approval.template.get",
    "approval.template.available",
    "approval.instance.list",
    "approval.instance.get",
  ];
  api.read.mockReset().mockImplementation(async (name: string) => {
    switch (name) {
      case "navigation.menu.read":
        return navigation;
      case "approval.template.list":
        return { items: [template] };
      case "approval.template.available":
        return {
          items: [
            {
              id: 17,
              title: "Equipment",
              templateCode: "equipment",
              version: 3,
              fields,
              departments: [{ id: 18, label: "Research" }],
              drafts: [],
            },
          ],
        };
      case "approval.instance.list":
        return {
          items: [
            request,
            {
              ...request,
              id: "request-b",
              instanceId: "request-b",
              title: "Travel",
              externalNo: "",
              submissionStatus: "failed",
            },
          ],
        };
      case "approval.instance.get":
        return {
          ...request,
          applicantId: 7,
          departmentId: 18,
          channelStatus: 1,
          syncedAt: "",
          values: { purpose: "Laptop" },
          fields,
          ccAccountIds: [],
          total: "",
          comments: [],
          attachments: [],
          nodes: [],
        };
      default:
        throw new Error(name);
    }
  });
  api.execute.mockReset().mockResolvedValue({
    status: "succeeded",
    data: {
      revision: 7,
      design: {
        title: "Equipment",
        templateCode: "equipment",
        organizationIds: [],
        fields,
        branches: [],
      },
    },
  });
});
function open(path: string) {
  render(
    <StrictMode>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider
          client={
            new QueryClient({ defaultOptions: { queries: { retry: false } } })
          }
        >
          <MemoryRouter initialEntries={[path]}>
            <DynamicApplicationRoute />
          </MemoryRouter>
        </QueryClientProvider>
      </I18nextProvider>
    </StrictMode>,
  );
  return userEvent.setup();
}
it("opens a template from the Runtime table and resolves the draft using the authorized code", async () => {
  const user = open("/approval");
  expect(
    await screen.findByRole("columnheader", { name: /Draft revision/ }),
  ).toBeVisible();
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(screen.getByRole("button", { name: "New template" })).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Actions" }));
  await user.click(await screen.findByRole("menuitem", { name: "Open draft" }));
  expect(await screen.findByDisplayValue("Equipment")).toBeVisible();
  expect(api.execute).toHaveBeenCalledTimes(1);
  expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
    "approval.template.get",
    "1.0.0",
    { templateCode: "equipment" },
  ]);
});
it("opens a blank designer from the list without reading a draft", async () => {
  const user = open("/approval");
  await user.click(await screen.findByRole("button", { name: "New template" }));
  expect(await screen.findByLabelText("Template name")).toHaveValue("");
  expect(api.execute).not.toHaveBeenCalled();
});
it("keeps direct publication available without granting draft creation", async () => {
  api.permissions = ["approval.template.list", "approval.template.publish"];
  const user = open("/approval");
  await user.click(await screen.findByRole("button", { name: "New template" }));
  expect(await screen.findByRole("button", { name: "Publish" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Save draft" })).toBeDisabled();
});
it("rejects an unlisted template ID before reading a draft", async () => {
  open("/approval/editor/999");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("approval:templateChanged"),
  );
  expect(api.execute).not.toHaveBeenCalled();
});
it("does not offer creation or draft access to a list-only reader", async () => {
  api.permissions = ["approval.template.list"];
  open("/approval");
  expect(await screen.findByText("Equipment")).toBeVisible();
  expect(screen.queryByRole("button", { name: "New template" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Actions" })).toBeNull();
});
it("binds the selected published version to the dynamic fields without a second template picker", async () => {
  const user = open("/approval/apply");
  await user.click(await screen.findByRole("button", { name: "Equipment" }));
  expect(await screen.findByLabelText("Purpose")).toBeVisible();
  expect(
    screen.queryByRole("combobox", { name: "Request template" }),
  ).toBeNull();
  expect(screen.getByRole("link", { name: "Start approval" })).toBeVisible();
  expect(api.execute).not.toHaveBeenCalled();
});
it("does not silently select another template for an obsolete version", async () => {
  open("/approval/apply/42");
  expect(await screen.findByRole("alert")).toHaveTextContent(
    i18n.t("approval:templateChanged"),
  );
  expect(screen.queryByLabelText("Purpose")).toBeNull();
});
it("distinguishes submission and business status and loads the selected string ID on its detail route", async () => {
  const user = open("/approval/instances");
  expect(await screen.findByText("In review")).toBeVisible();
  expect(screen.getByText(i18n.t("approval:submission.failed"))).toBeVisible();
  await user.type(screen.getByRole("textbox"), "W-211");
  expect(screen.queryByText("Travel")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Actions" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "View details" }),
  );
  expect(await screen.findByText("Laptop")).toBeVisible();
  expect(
    api.read.mock.calls.find(([name]) => name === "approval.instance.get")?.[1],
  ).toEqual({ instanceId: "request-a" });
});
