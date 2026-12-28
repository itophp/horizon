import { StrictMode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { PageHeading } from "@/components/shared/page-heading";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { runtimeNavigationOptions } from "@/features/application-runtime/catalog";
import { recordMenuVisit } from "@/lib/capabilities";
import { MenuActivated } from "./menu-activation";
import { MenuVisitTracker } from "./menu-visit-tracker";

const session = {
  tenantId: "t",
  account: { id: 1, username: "demo", isAdmin: false, status: "active" },
  permissions: [],
  csrfToken: "test",
};
let directoryOpen = false;
vi.mock("./auth", () => ({ useSession: () => session }));
vi.mock("@/lib/capabilities", () => ({
  recordMenuVisit: vi.fn(async () => {}),
}));
vi.mock("./console-menus", async (original) => ({
  ...(await original<typeof import("./console-menus")>()),
  useMenuCatalog: () => ({
    directoryOpen,
    links: [
      {
        to: "/projects",
        menuKey: "projects/list",
        label: "Projects",
        domainLabel: "Office",
        groupLabel: "Work",
      },
      { to: "/mail", menuKey: "mail/inbox" },
    ],
    routes: [],
  }),
}));

afterEach(() => {
  directoryOpen = false;
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});

function mount(initial: string, client = new QueryClient()) {
  const router = createMemoryRouter(
    [
      {
        element: (
          <MenuVisitTracker>
            <WorkspaceHost />
          </MenuVisitTracker>
        ),
        children: [
          { path: "/home", element: <div>Home</div> },
          { path: "/projects", element: <MenuActivated /> },
          {
            path: "/projects/:id",
            element: (
              <>
                <PageHeading title="Details" />
                <MenuActivated />
              </>
            ),
          },
          { path: "/mail", element: <div>Denied</div> },
        ],
      },
    ],
    { initialEntries: [initial] },
  );
  render(
    <StrictMode>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
  return (path: string) =>
    act(async () => {
      await router.navigate(path);
    });
}

it("counts one successful activation, including a return to a preserved tab", async () => {
  const navigate = mount("/projects");
  await waitFor(() => expect(recordMenuVisit).toHaveBeenCalledTimes(1));
  await navigate("/projects?filter=1");
  await navigate("/projects/7");
  expect(screen.getByText("Office")).toBeVisible();
  expect(screen.getByText("Work")).toBeVisible();
  expect(screen.getByRole("link", { name: "Projects" })).toHaveAttribute(
    "href",
    "/projects",
  );
  await navigate("/mail");
  expect(recordMenuVisit).toHaveBeenCalledTimes(1);
  await navigate("/projects");
  const calls = vi.mocked(recordMenuVisit).mock.calls;
  expect(calls.map(([key]) => key)).toEqual(["projects/list", "projects/list"]);
  expect(calls[1][1]).not.toBe(calls[0][1]);
  expect(calls[1][2].aborted).toBe(false);
});

it("coalesces visits until shortcuts are visible and skips already refreshed rankings", async () => {
  const client = new QueryClient();
  const invalidate = vi.spyOn(client, "invalidateQueries");
  const { queryKey } = runtimeNavigationOptions(session);
  client.setQueryData(queryKey, { items: [], routes: [] });
  const navigate = mount("/projects", client);
  await waitFor(() => expect(recordMenuVisit).toHaveBeenCalledOnce());
  await navigate("/projects/7");
  await navigate("/projects");
  expect(recordMenuVisit).toHaveBeenCalledTimes(2);
  expect(invalidate).not.toHaveBeenCalled();
  await navigate("/home");
  expect(invalidate).toHaveBeenCalledExactlyOnceWith({ queryKey, exact: true });
  await navigate("/projects");
  expect(recordMenuVisit).toHaveBeenCalledTimes(3);
  client.setQueryData(queryKey, { items: [], routes: [] });
  await navigate("/home");
  expect(invalidate).toHaveBeenCalledOnce();
});

it("refreshes the ranking if a visit completes after the user has returned home", async () => {
  const client = new QueryClient();
  const invalidate = vi.spyOn(client, "invalidateQueries");
  let finish!: () => void;
  vi.mocked(recordMenuVisit).mockReturnValueOnce(
    new Promise<void>((resolve) => {
      finish = resolve;
    }),
  );
  const navigate = mount("/projects", client);
  await waitFor(() => expect(recordMenuVisit).toHaveBeenCalledOnce());
  await navigate("/home");
  expect(invalidate).not.toHaveBeenCalled();
  await act(async () => finish());
  expect(invalidate).toHaveBeenCalledOnce();
});

it("refreshes rankings once on opening the all-menu directory", async () => {
  const client = new QueryClient();
  const invalidate = vi.spyOn(client, "invalidateQueries");
  const navigate = mount("/projects", client);
  await waitFor(() => expect(recordMenuVisit).toHaveBeenCalledOnce());
  expect(invalidate).not.toHaveBeenCalled();
  directoryOpen = true;
  await navigate("/projects?filter=1");
  await navigate("/projects?filter=2");
  expect(invalidate).toHaveBeenCalledOnce();
  expect(recordMenuVisit).toHaveBeenCalledOnce();
});

it("skips a document reload without suppressing the next visit", async () => {
  vi.stubGlobal(
    "performance",
    Object.assign(Object.create(performance), {
      getEntriesByType: () => [{ type: "reload" }],
    }),
  );
  const previous = window.location.pathname + window.location.search;
  window.history.replaceState(null, "", "/projects");
  try {
    const navigate = mount("/projects");
    await navigate("/mail");
    expect(recordMenuVisit).not.toHaveBeenCalled();
    await navigate("/projects");
    expect(recordMenuVisit).toHaveBeenCalledTimes(1);
  } finally {
    window.history.replaceState(null, "", previous);
  }
});
