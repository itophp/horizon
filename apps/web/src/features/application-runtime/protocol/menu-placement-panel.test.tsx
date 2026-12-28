import { readFileSync } from "node:fs";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { changeLanguage } from "@/i18n";
import { runtimeRead, runtimeApplication } from "@/lib/capabilities";
import { runtimeNavigationFixture } from "../navigation-fixture.test-utils";
import { DynamicApplicationRoute } from "../route";

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant",
    account: { id: 1 },
    permissions: [
      "settings.workspace.read",
      "navigation.menu.read",
      "navigation.menu.order",
    ],
  }),
}));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: vi.fn(),
  runtimeApplication: vi.fn(),
}));

const settings = (
  JSON.parse(
    readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
  ) as RuntimeApplicationV2[]
).find((app) => app.id === "system-settings")!;
const items = ["Projects", "Mail"].map((en, index) => ({
  key: en + "/list",
  applicationId: en,
  applicationLabelKey: "governance:settings",
  labelKey: "governance:settings",
  route: "/" + en,
  icon: "boxes",
  sort: index + 1,
  label: { key: "", en, zhCN: en },
  position: {
    domain: "office",
    domainLabel: { key: "", en: "Office", zhCN: "办公" },
    domainOrder: 1,
    domainIcon: "boxes",
    group: "inbox",
    groupLabel: { key: "", en: "Inbox", zhCN: "收件箱" },
    groupOrder: 1,
    workspace: "applications",
    recommended: false,
  },
}));
const catalog = {
  ...runtimeNavigationFixture([settings]),
  items,
  revision: "7",
};
beforeEach(async () => {
  await changeLanguage("en", false);
  vi.resetAllMocks();
  vi.mocked(runtimeApplication).mockResolvedValue(settings);
  vi.mocked(runtimeRead).mockImplementation(
    async (name, _input, _signal, version) => {
      if (name === "navigation.menu.read")
        return version === "1.0.0"
          ? {
              items: items.map(
                ({
                  key,
                  applicationId,
                  applicationLabelKey,
                  labelKey,
                  route,
                  icon,
                  sort,
                }) => ({
                  key,
                  applicationId,
                  applicationLabelKey,
                  labelKey,
                  route,
                  icon,
                  sort,
                }),
              ),
            }
          : catalog;
      if (name === "settings.workspace.read")
        return {
          target: { kind: "workspace", id: 0 },
          revision: 0,
          definitions: [],
          entries: [],
          drafts: [],
          history: [],
        };
      throw new Error(name);
    },
  );
});

it("retains unsaved settings menu changes on background failures and discards them on denial", async () => {
  const client = new QueryClient();
  const user = userEvent.setup();
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/settings?tab=menus"]}>
        <DynamicApplicationRoute />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await user.click(
    (await screen.findAllByRole("button", { name: "Move down" }))[0],
  );
  const save = screen.getByRole("button", { name: "Save layout" });
  expect(save).toBeEnabled();
  for (const key of [
    "runtime-navigation",
    "runtime-definition",
    "protocol-v3",
  ]) {
    const read =
      key === "runtime-definition" ? runtimeApplication : runtimeRead;
    vi.mocked(read).mockRejectedValueOnce(new ApiError("request_timeout", 0));
    await act(async () =>
      client.invalidateQueries({
        queryKey: [key],
        predicate: (query) =>
          key !== "protocol-v3" || query.queryKey.includes("navigation-menu"),
      }),
    );
    await waitFor(() => expect(save).toBeDisabled());
    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(save).toBeEnabled());
    expect(screen.getByRole("button", { name: "Save layout" })).toBe(save);
  }
  vi.mocked(runtimeRead).mockRejectedValueOnce(new ApiError("forbidden", 403));
  await act(async () =>
    client.invalidateQueries({ queryKey: ["runtime-navigation"] }),
  );
  await waitFor(() => expect(save).not.toBeInTheDocument());
  await user.click(screen.getByRole("button", { name: "Try again" }));
  expect(
    await screen.findByRole("button", { name: "Save layout" }),
  ).toBeDisabled();
});
