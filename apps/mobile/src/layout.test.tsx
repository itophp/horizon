import { useEffect } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { RuntimeRoute } from "@/api/generated/runtime";
import { ThemeProvider } from "@/app/providers/theme";
import { runtimeNavigationOptions } from "@/features/application-runtime/catalog";
import { changeLanguage, i18n } from "@/i18n";
import "./i18n";
import { mobileRoutes } from "./router";
import { ApprovalRequestFeed } from "@/features/approval/request-feed";
import en from "./locales/en.json";
import zh from "./locales/zh-CN.json";

const session = {
  tenantId: "tenant",
  actingOrganizationName: "Team East",
  account: { id: 1, username: "demo", isAdmin: false, status: "active" },
  permissions: [],
  csrfToken: "test",
};
const signOut = vi.fn();
vi.mock("@/features/identity/auth", () => ({
  useSession: () => session,
  useAuth: () => ({ profile: session, signOut }),
}));

function page(pageId: string, route: string): RuntimeRoute {
  return {
    applicationId: "approval",
    pageId,
    route,
    titleKey: "approval:heading",
  };
}
const pending = page("approval.inbox-pending", "/approval/inbox/pending");
const reviewed = page("approval.inbox-processed", "/approval/inbox/processed");
const cc = page("approval.inbox-cc", "/approval/inbox/cc");
const sent = page("approval.request-list", "/approval/instances");
const available = page("approval.available", "/approval/apply");
const designer = page("approval.template-list", "/approval/templates");
const routes = [pending, reviewed, cc, sent, available, designer];

function renderLayout(
  path: string,
  catalog: RuntimeRoute[] = routes,
  feed?: React.ReactNode,
) {
  const client = new QueryClient();
  client.setQueryData(runtimeNavigationOptions(session).queryKey, {
    items: [
      {
        key: "approval",
        applicationId: "approval",
        applicationLabelKey: "mobile:title",
        labelKey: "mobile:title",
        icon: "file-text",
        sort: 1,
        route: "/approval",
      },
      {
        key: "other",
        applicationId: "other",
        applicationLabelKey: "Other",
        labelKey: "Other",
        icon: "box",
        sort: 2,
        route: "/other",
      },
    ],
    routes: catalog,
  });
  // The real page starts its data queries on mount. Capture even a transient
  // mount of a disallowed destination before a redirect finishes.
  const opened = vi.fn();
  function Page() {
    const { pathname } = useLocation();
    useEffect(() => {
      opened(pathname);
    }, [pathname]);
    return feed ?? <p>{pathname}</p>;
  }
  const router = createMemoryRouter(
    [
      { path: "/login", element: <p>Login</p> },
      ...mobileRoutes.map((route) =>
        route.children
          ? {
              ...route,
              children: route.children.map((page) => ({
                ...page,
                element: <Page />,
              })),
            }
          : route,
      ),
    ],
    { initialEntries: [path] },
  );
  render(
    <I18nextProvider i18n={i18n}>
      <ThemeProvider>
        <QueryClientProvider client={client}>
          <RouterProvider router={router} />
        </QueryClientProvider>
      </ThemeProvider>
    </I18nextProvider>,
  );
  return { router, opened, client };
}

beforeEach(async () => {
  signOut.mockReset();
  await changeLanguage("en", false);
});

it.each(["/", "/ai", "/home"])(
  "starts on the platform home from %s",
  async (path) => {
    const { router, opened } = renderLayout(path);
    expect(await screen.findByRole("heading", { name: en.apps })).toBeVisible();
    expect(router.state.location.pathname).toBe("/home");
    expect(screen.getByRole("link", { name: en.title })).toHaveAttribute(
      "href",
      "/approval",
    );
    expect(screen.queryByRole("link", { name: "Other" })).toBeNull();
    expect(screen.getByRole("link", { name: en.home })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(opened).not.toHaveBeenCalled();
  },
);
it("returns to the platform from both the app and the direct request shortcut", async () => {
  const user = userEvent.setup();
  renderLayout("/home");
  await user.click(await screen.findByRole("link", { name: en.title }));
  expect(await screen.findByText(pending.route)).toBeVisible();
  await user.click(screen.getByRole("link", { name: en.home }));
  await user.click(await screen.findByRole("link", { name: en.available }));
  expect(await screen.findByText(available.route)).toBeVisible();
  await user.click(screen.getByRole("button", { name: en.back }));
  expect(await screen.findByRole("heading", { name: en.apps })).toBeVisible();
});
it("filters platform search to permitted shortcuts and opens the matching feed", async () => {
  const user = userEvent.setup();
  renderLayout("/home", [cc]);
  await user.click(await screen.findByRole("button", { name: en.find }));
  const sheet = within(await screen.findByRole("dialog", { name: en.find }));
  expect(sheet.queryByRole("link", { name: en.available })).toBeNull();
  expect(sheet.queryByRole("link", { name: en.todo })).toBeNull();
  await user.type(sheet.getByRole("searchbox"), "not a match");
  expect(sheet.getByText(en.emptySearch)).toBeVisible();
  await user.clear(sheet.getByRole("searchbox"));
  await user.type(sheet.getByRole("searchbox"), "cc");
  await user.click(sheet.getByRole("link", { name: en.copied }));
  expect(await screen.findByText(cc.route)).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
});
it.each([designer.route, "/approval"])(
  "opens the approval inbox from %s without mounting a desktop page",
  async (path) => {
    const { router, opened } = renderLayout(path);
    expect(await screen.findByText(pending.route)).toBeVisible();
    expect(router.state.location.pathname).toBe(pending.route);
    expect(opened).not.toHaveBeenCalledWith(path);
    expect(screen.getByRole("link", { name: en.pending })).toHaveAttribute(
      "aria-current",
      "page",
    );
  },
);

it("never mounts an unavailable detail or offers ungranted approval routes", async () => {
  const otherApp = { ...pending, applicationId: "other" };
  const { opened } = renderLayout("/approval/inbox/pending/42", [otherApp]);
  expect(await screen.findByText(en.noAccess)).toBeVisible();
  expect(opened).not.toHaveBeenCalled();
  expect(screen.getByRole("link")).toHaveAttribute("href", "/home");
});

it("restricts the dock to the approved destinations in the current catalog", async () => {
  renderLayout(cc.route, [cc]);
  expect(await screen.findByText(cc.route)).toBeVisible();
  expect(screen.getByRole("link", { name: en.cc })).toHaveAttribute(
    "aria-current",
    "page",
  );
  for (const name of [en.inbox, en.sent, en.available, en.processed]) {
    expect(screen.queryByRole("link", { name })).toBeNull();
  }
});

it("switches approval feeds and enters the new request picker", async () => {
  const user = userEvent.setup();
  const { router } = renderLayout(pending.route);
  const go = async (name: string, target: RuntimeRoute) => {
    await user.click(await screen.findByRole("link", { name }));
    await waitFor(() =>
      expect(router.state.location.pathname).toBe(target.route),
    );
    expect(screen.getByText(target.route)).toBeVisible();
  };
  await go(en.processed, reviewed);
  await go(en.pending, pending);
  await go(en.cc, cc);
  await go(en.sent, sent);
  await go(en.available, available);
  await user.click(screen.getByRole("button", { name: en.back }));
  await waitFor(() => expect(router.state.location.pathname).toBe(sent.route));
});

it("swipes between authorized feeds and restores the previous search", async () => {
  const search = "?q=travel";
  const { router } = renderLayout(pending.route + search, [pending, cc]);
  function swipe(from: number, to: number) {
    const item = screen.getByText(router.state.location.pathname);
    fireEvent.touchStart(item, { touches: [{ clientX: from, clientY: 140 }] });
    fireEvent.touchEnd(item, {
      changedTouches: [{ clientX: to, clientY: 146 }],
    });
  }
  await screen.findByText(pending.route);
  swipe(250, 80);
  await waitFor(() => expect(router.state.location.pathname).toBe(cc.route));
  expect(router.state.location.search).toBe("");
  swipe(80, 250);
  await waitFor(() =>
    expect(router.state.location.pathname).toBe(pending.route),
  );
  expect(router.state.location.search).toBe(search);
  expect(screen.getByRole("button", { name: en.closeSearch })).toHaveAttribute(
    "aria-expanded",
    "true",
  );
});

it("keeps a standalone profile and sign-out available without approvals", async () => {
  const user = userEvent.setup();
  const { router, opened } = renderLayout("/home", []);
  expect(await screen.findByText(en.noApps)).toBeVisible();
  expect(screen.queryByRole("link", { name: en.title })).toBeNull();
  expect(screen.queryByText(en.shortcuts)).toBeNull();
  await user.click(screen.getByRole("link", { name: en.me }));
  expect(
    await screen.findByRole("heading", { name: en.profile }),
  ).toBeVisible();
  expect(router.state.location.pathname).toBe("/me");
  expect(screen.getByText(session.account.username)).toBeVisible();
  expect(screen.getByText(session.actingOrganizationName)).toBeVisible();
  expect(screen.getByRole("combobox", { name: en.language })).toBeVisible();
  await user.click(screen.getByText(en.language));
  const choices = await screen.findByRole("dialog", { name: en.language });
  expect(choices).toHaveAttribute("data-side", "bottom");
  await user.click(within(choices).getByRole("button", { name: "Cancel" }));
  const darkMode = screen.getByRole("switch", { name: en.dark });
  expect(darkMode).toBeVisible();
  const checked = darkMode.getAttribute("aria-checked");
  await user.click(screen.getByText(en.dark));
  expect(darkMode).not.toHaveAttribute("aria-checked", checked);
  await user.click(screen.getByText(en.dark));
  expect(darkMode).toHaveAttribute("aria-checked", checked);
  await user.click(screen.getByRole("button", { name: en.signOut }));
  expect(signOut).toHaveBeenCalledOnce();
  await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
  expect(opened).not.toHaveBeenCalled();
});

it("keeps the current profile available if sign-out fails", async () => {
  signOut.mockRejectedValueOnce(new Error("sign out failed"));
  const { router } = renderLayout("/me", []);
  const button = await screen.findByRole("button", { name: en.signOut });
  await userEvent.click(button);
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(button).toBeEnabled();
  expect(router.state.location.pathname).toBe("/me");
});

it("hides application entries when the menu is withdrawn even with cached routes", async () => {
  const { client, opened } = renderLayout("/home");
  expect(await screen.findByRole("link", { name: en.title })).toBeVisible();
  client.setQueryData(runtimeNavigationOptions(session).queryKey, {
    items: [],
    routes,
  });
  expect(await screen.findByText(en.noApps)).toBeVisible();
  expect(screen.queryByRole("link", { name: en.title })).toBeNull();
  expect(screen.queryByText(en.shortcuts)).toBeNull();
  expect(opened).not.toHaveBeenCalled();
});

it("registers both mobile locales with the same keys", () => {
  expect(Object.keys(zh).sort()).toEqual(Object.keys(en).sort());
  expect(i18n.getResourceBundle("zh-CN", "mobile")).toMatchObject(zh);
  expect(i18n.getResourceBundle("en", "mobile")).toMatchObject(en);
});

const request = {
  instanceId: "test-item",
  title: "差旅报销",
  templateCode: "expense",
  groupName: "财务",
  externalNo: "",
  submittedAt: "2026-10-14T09:00:00Z",
  submissionStatus: "accepted",
  businessStatus: "pending",
  syncStatus: "synced",
  summary: [{ label: "出差地点", value: "上海" }],
  applicantName: "王晨",
  applicantId: 7,
  myStatus: "pending",
  firstSeenAt: "2026-10-14T09:01:00Z",
  processedAt: "",
};
function feed(items: (typeof request)[], emit = vi.fn()) {
  return (
    <div className="protocol-page">
      <div
        className="protocol-layout protocol-grid"
        data-layout-id="approval.inbox-pending-root"
        style={{ gridTemplateColumns: "repeat(12, minmax(0,1fr))" }}
      >
        <div
          className="protocol-layout protocol-component-layout"
          data-layout-id="request-feed-layout"
          style={{ gridColumn: "span 9" }}
        >
          <ApprovalRequestFeed
            readOnly={false}
            props={{ box: "pending" }}
            events={["reload", "open"]}
            data={{ items }}
            emit={emit}
          />
        </div>
      </div>
    </div>
  );
}
it("keeps the empty inbox and WeCom handoff distinct from a filtered list", async () => {
  await changeLanguage("zh-CN", false);
  const user = userEvent.setup();
  renderLayout(pending.route, routes, feed([]));
  expect(await screen.findByText(zh.pendingEmpty)).toBeVisible();
  expect(screen.getByText(zh.wecom)).toBeVisible();
  await user.click(screen.getByRole("button", { name: zh.filters }));
  expect(screen.getByRole("button", { name: zh.filters })).toHaveAttribute(
    "aria-expanded",
    "true",
  );
  await user.click(screen.getByRole("button", { name: zh.search }));
  const search = screen.getByRole("searchbox");
  expect(search).toHaveFocus();
  await user.type(search, "xyz");
  expect(
    await screen.findByText(i18n.t("approval:feed.noMatch")),
  ).toBeVisible();
  expect(screen.queryByText(zh.pendingEmpty)).toBeNull();
  await user.click(screen.getByRole("button", { name: zh.closeSearch }));
  expect(await screen.findByText(zh.pendingEmpty)).toBeVisible();
  expect(search).toHaveValue("");
});
it("opens the selected request via its registered Runtime event", async () => {
  await changeLanguage("zh-CN", false);
  const emit = vi.fn();
  renderLayout(pending.route, routes, feed([request], emit));
  const item = await screen.findByRole("button", {
    name: i18n.t("approval:feed.open", { title: request.title }),
  });
  await userEvent.click(item);
  expect(emit).toHaveBeenCalledWith("open", { instanceId: request.instanceId });
});

it("pulls to refresh only the active approval page and ignores a drag from a text field", async () => {
  const { client } = renderLayout(pending.route, routes, feed([]));
  const refresh = vi.spyOn(client, "refetchQueries");
  const drag = (target: HTMLElement) => {
    fireEvent.touchStart(target, { touches: [{ clientX: 135, clientY: 105 }] });
    fireEvent.touchMove(target, { touches: [{ clientX: 130, clientY: 221 }] });
    fireEvent.touchEnd(target, {
      changedTouches: [{ clientX: 130, clientY: 235 }],
    });
  };
  drag(await screen.findByRole("searchbox"));
  expect(refresh).not.toHaveBeenCalled();
  drag(screen.getByText(en.pendingEmpty));
  await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
  const match = refresh.mock.calls[0][0];
  expect(match?.type).toBe("active");
  expect(match?.queryKey?.[2]).toBe("approval");
  const query = (id: string) => {
    const queryKey: readonly unknown[] = [...match!.queryKey!, "1.7.3", id];
    return client.getQueryCache().build(client, { queryKey });
  };
  expect(match?.predicate?.(query(pending.pageId))).toBe(true);
  expect(match?.predicate?.(query(cc.pageId))).toBe(false);
});
