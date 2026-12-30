import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import { WorkspaceHost } from "@/features/application-runtime/workspace";
import { HomePage } from "@/features/identity/home";
import { changeLanguage } from "@/i18n";
import { runtimeRead, runtimeSave } from "@/lib/capabilities";
import type { HomeLayout, HomeSlot, HomeWidget } from "./api";

const session = {
  tenantId: "tenant",
  account: { id: 1 },
  authorizationVersion: "a",
  permissions: ["assistant:use"],
};
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/lib/capabilities", () => ({
  runtimeRead: vi.fn(),
  runtimeSave: vi.fn(),
}));
vi.mock("@/features/identity/console-menus", () => ({
  useMenuCatalog: () => ({
    routes: [],
    links: [{ menuKey: "mail/inbox", to: "/mail" }],
    shortcuts: [],
  }),
}));
vi.mock("@/features/ai/page", () => ({ AiPage: () => null }));
vi.mock("@/features/assistant/provider", () => ({
  useAssistant: () => ({ ready: true, configured: true }),
}));

const mail = { key: "mail/unread", version: "1.0", size: "half" };
const projects = { key: "projects/mine", version: "1.0", size: "half" };
function widget(
  slot: HomeSlot,
  renderer: string,
  en: string,
  zhCN: string,
  menuKey: string,
): HomeWidget {
  return {
    key: slot.key,
    version: slot.version,
    renderer,
    rendererVersion: "1.0",
    menuKey,
    title: { key: slot.key, en, zhCN },
    applicationId: menuKey.split("/")[0],
    sizes: ["half", "full"],
    defaultSize: "half",
    order: 1,
  };
}
const inbox = widget(mail, "count", "Unread", "未读邮件", "mail/inbox");
const mine = widget(
  projects,
  "list",
  "My projects",
  "我的项目",
  "projects/list",
);
let layout: HomeLayout;

beforeEach(async () => {
  await changeLanguage("en", false);
  vi.resetAllMocks();
  session.permissions = ["assistant:use"];
  layout = {
    revision: "r1",
    widgets: [inbox, mine],
    items: [mail, projects],
    defaults: [mail, projects],
  };
  vi.mocked(runtimeRead).mockImplementation(async (name, input) => {
    if (name === "navigation.home.read") return layout;
    if (name === "navigation.home.propose")
      return {
        items: [{ ...projects, size: "full" }],
        clarification: "",
      };
    if (name === "navigation.home.widget") {
      if (input.key === mail.key) return { count: 0 };
      if (input.key === projects.key)
        return {
          rows: [{ title: "Horizon", status: "active", dueDate: "2027-01-01" }],
        };
    }
    throw new Error(name);
  });
  vi.mocked(runtimeSave).mockImplementation(async (_name, input) => {
    layout = { ...layout, revision: "r2", items: input.items as HomeSlot[] };
    return {
      data: { revision: "r2" },
      status: "succeeded",
      replayed: false,
      invocationId: "i",
      eventIds: [],
      errorCode: "",
      traceId: "t",
    };
  });
});

function mount() {
  const client = new QueryClient();
  const router = createMemoryRouter(
    [
      {
        element: <WorkspaceHost />,
        children: [
          ...["/home", "/ai"].map((path) => ({
            path,
            element: <HomePage />,
            handle: { keepMounted: true, workspaceKey: "workbench" },
          })),
          { path: "/mail", element: <div>Mail page</div> },
        ],
      },
    ],
    { initialEntries: ["/home"] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { client, router };
}

function widgetCalls() {
  return vi
    .mocked(runtimeRead)
    .mock.calls.filter(([name]) => name === "navigation.home.widget")
    .map(([, input]) => input.key);
}

const button = (name: string) => screen.getByRole("button", { name });

async function suggest(user: ReturnType<typeof userEvent.setup>) {
  await user.click(button("Adjust homepage"));
  await user.type(screen.getByRole("textbox"), "Only show projects{Enter}");
  await screen.findByRole("button", { name: "Apply changes" });
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
}

it("checks an idle layout every minute and rechecks an open edit after 15 seconds", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  try {
    const user = userEvent.setup();
    mount();
    await screen.findByText("Horizon");
    const reads = () =>
      vi
        .mocked(runtimeRead)
        .mock.calls.filter(([name]) => name === "navigation.home.read").length;
    expect(reads()).toBe(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(59_999);
    });
    expect(reads()).toBe(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(reads()).toBe(2);
    await user.click(button("Customize home"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    expect(reads()).toBe(3);
  } finally {
    vi.useRealTimers();
  }
});

it("keeps home accessible without any widget or AI authorization", async () => {
  await changeLanguage("zh-CN", false);
  session.permissions = [];
  layout = { revision: "r1", widgets: [], items: [], defaults: [] };
  mount();
  expect(await screen.findByText("当前账号暂无可用组件。")).toBeVisible();
  expect(screen.queryByRole("button", { name: "调整主页" })).toBeNull();
  expect(screen.queryByRole("button", { name: "自定义主页" })).toBeNull();
  expect(widgetCalls()).toEqual([]);
});

it("keeps manual customization available without the AI grant", async () => {
  session.permissions = [];
  mount();
  expect(
    await screen.findByRole("button", { name: "Customize home" }),
  ).toBeEnabled();
  expect(screen.queryByRole("button", { name: "Adjust homepage" })).toBeNull();
});

it("keeps an explicit empty save after reloading and retries a failed layout read", async () => {
  const user = userEvent.setup();
  vi.mocked(runtimeRead).mockRejectedValueOnce(
    new ApiError("unavailable", 503),
  );
  const { client } = mount();
  await user.click(await screen.findByRole("button", { name: "Try again" }));
  await user.click(
    await screen.findByRole("button", { name: "Customize home" }),
  );
  await user.click(button("Hide Unread"));
  await user.click(button("Hide My projects"));
  await user.click(button("Save layout"));
  await screen.findByText("Home layout saved");
  expect(layout.items).toEqual([]);
  await act(async () => {
    await client.invalidateQueries();
  });
  await waitFor(() => expect(screen.queryByRole("article")).toBeNull());
  expect(screen.getByText(/All widgets are hidden/)).toBeVisible();
});

it("keeps an explicitly empty layout, previews additions and defaults, and cancels without saving", async () => {
  const user = userEvent.setup();
  layout.items = [];
  mount();
  await screen.findByText(/All widgets are hidden/);
  expect(widgetCalls()).toEqual([]);
  await user.click(button("Customize home"));
  expect(button("Adjust homepage")).toBeDisabled();
  await user.click(button("Add Unread"));
  expect(await screen.findByText("0")).toBeVisible();
  expect(widgetCalls()).toEqual([mail.key]);
  await user.click(button("Restore defaults"));
  expect(await screen.findByText("Horizon")).toBeVisible();
  expect(screen.getByText("Active")).toBeVisible();
  await user.click(button("Cancel"));
  expect(screen.queryByRole("article")).toBeNull();
  expect(runtimeSave).not.toHaveBeenCalled();
});

it("retries a failed card independently and only links an authorized menu, then stops reads in the background", async () => {
  const user = userEvent.setup();
  vi.mocked(runtimeRead)
    .mockResolvedValueOnce(layout)
    .mockRejectedValueOnce(new ApiError("unavailable", 503));
  const { client } = mount();
  expect(await screen.findByText("Horizon")).toBeVisible();
  expect(screen.getByText(/Due .*2027/)).toBeVisible();
  expect(screen.queryByRole("link", { name: "My projects" })).toBeNull();
  const card = within(screen.getByRole("article", { name: "Unread" }));
  expect(card.queryByText("0")).toBeNull();
  await user.click(card.getByRole("button", { name: "Try again" }));
  expect(await card.findByText("0")).toBeVisible();
  expect(widgetCalls()).toEqual([mail.key, projects.key, mail.key]);
  await user.click(card.getByRole("link", { name: "Unread" }));
  await screen.findByText("Mail page");
  const calls = vi.mocked(runtimeRead).mock.calls.length;
  await act(async () => {
    await client.invalidateQueries();
  });
  expect(runtimeRead).toHaveBeenCalledTimes(calls);
});

it("keeps an unsaved edit across navigation and pauses home reads until the tab is visible", async () => {
  const user = userEvent.setup();
  const { client, router } = mount();
  await screen.findByText("Horizon");
  await user.click(button("Customize home"));
  await user.click(button("Hide My projects"));
  const save = button("Save layout");
  expect(save).toBeEnabled();
  vi.mocked(runtimeRead).mockReturnValueOnce(new Promise(() => {}));
  await act(async () => {
    void client.invalidateQueries({
      queryKey: ["runtime-home"],
      predicate: (item) => item.queryKey.at(-1) === "layout",
    });
  });
  const pending = vi.mocked(runtimeRead).mock.calls.at(-1)![2];
  await act(async () => {
    await router.navigate("/mail");
  });
  expect(await screen.findByText("Mail page")).toBeVisible();
  expect(pending?.aborted).toBe(true);
  expect(save).not.toBeVisible();
  const calls = vi.mocked(runtimeRead).mock.calls.length;
  await act(async () => {
    await client.invalidateQueries();
  });
  expect(runtimeRead).toHaveBeenCalledTimes(calls);
  await act(async () => {
    await router.navigate("/home");
  });
  expect(button("Save layout")).toBe(save);
  expect(button("Add My projects")).toBeVisible();
  expect(vi.mocked(runtimeRead).mock.calls.length).toBeGreaterThan(calls);
  expect(runtimeSave).not.toHaveBeenCalled();
});

it("finishes a pending layout save while the full workbench is open", async () => {
  let finish!: () => void;
  const pending = new Promise<void>((resolve) => {
    finish = resolve;
  });
  const save = vi.mocked(runtimeSave).getMockImplementation()!;
  vi.mocked(runtimeSave).mockImplementationOnce(async (...args) => {
    await pending;
    return save(...args);
  });
  const user = userEvent.setup();
  const { router, client } = mount();
  await user.click(
    await screen.findByRole("button", { name: "Customize home" }),
  );
  await user.click(button("Hide My projects"));
  await user.click(button("Save layout"));
  await act(async () => {
    await router.navigate("/ai");
  });
  expect(screen.queryByRole("heading", { name: "My widgets" })).toBeNull();
  const reads = vi.mocked(runtimeRead).mock.calls.length;
  await act(async () => {
    finish();
  });
  await waitFor(() => expect(client.isMutating()).toBe(0));
  expect(runtimeRead).toHaveBeenCalledTimes(reads);
  await act(async () => {
    await router.navigate("/home");
  });
  expect(await screen.findByText("Home layout saved")).toBeVisible();
  expect(screen.queryByText("Layout preview")).toBeNull();
  expect(screen.queryByText("Horizon")).toBeNull();
  expect(runtimeSave).toHaveBeenCalledOnce();
});

it("keeps invalid calendar data inside the affected card and shows an empty list on retry", async () => {
  const user = userEvent.setup();
  vi.mocked(runtimeRead)
    .mockResolvedValueOnce(layout)
    .mockResolvedValueOnce({ count: 3 })
    .mockResolvedValueOnce({
      rows: [{ title: "Draft", status: "active", dueDate: "invalid" }],
    })
    .mockResolvedValueOnce({ rows: [] });
  mount();
  expect(
    await screen.findByText("This widget cannot be displayed."),
  ).toBeVisible();
  expect(screen.getByText("3")).toBeVisible();
  await user.click(button("Try again"));
  expect(await screen.findByText("No items to show")).toBeVisible();
  expect(widgetCalls()).toEqual([mail.key, projects.key, projects.key]);
});

it("moves, resizes and hides widgets and retries the exact draft with its original operation key", async () => {
  const user = userEvent.setup();
  vi.mocked(runtimeSave).mockRejectedValueOnce(
    new ApiError("unavailable", 503),
  );
  mount();
  await user.click(
    await screen.findByRole("button", { name: "Customize home" }),
  );
  await user.click(button("Move My projects up"));
  expect(screen.getAllByRole("article")[0]).toHaveAccessibleName("My projects");
  await user.click(
    screen.getByRole("combobox", { name: "Width of My projects" }),
  );
  await user.click(await screen.findByRole("option", { name: "Full width" }));
  expect(screen.getAllByRole("article")[0]).toHaveAttribute(
    "data-width",
    "full",
  );
  await user.click(button("Hide Unread"));
  expect(screen.queryByRole("article", { name: "Unread" })).toBeNull();
  expect(runtimeSave).not.toHaveBeenCalled();
  await user.click(button("Save layout"));
  await screen.findByRole("alert");
  expect(button("Save layout")).toBeEnabled();
  await user.click(button("Save layout"));
  await screen.findByText("Home layout saved");
  expect(runtimeSave).toHaveBeenCalledTimes(2);
  const [first, retry] = vi.mocked(runtimeSave).mock.calls;
  expect(first).toEqual([
    "navigation.home.save",
    { revision: "r1", items: [{ ...projects, size: "full" }] },
    expect.any(String),
  ]);
  expect(retry).toEqual(first);
  expect(screen.queryByText("Layout preview")).toBeNull();
});

it("shows exact AI changes, lets the user cancel, and only applies a confirmed proposal", async () => {
  const user = userEvent.setup();
  mount();
  await screen.findByText("Horizon");
  expect(screen.queryByRole("textbox")).toBeNull();
  await suggest(user);
  expect(screen.getByRole("heading", { name: "My widgets" })).toHaveFocus();
  expect(screen.getByText("Position 1 · Half width → Hidden")).toBeVisible();
  expect(
    screen.getByText("Position 2 · Half width → Position 1 · Full width"),
  ).toBeVisible();
  expect(screen.queryByRole("article", { name: "Unread" })).toBeNull();
  await user.click(button("Cancel"));
  expect(screen.getByRole("article", { name: "Unread" })).toBeVisible();
  await suggest(user);
  expect(runtimeSave).not.toHaveBeenCalled();
  await user.click(button("Apply changes"));
  await screen.findByText("Home layout saved");
  expect(runtimeSave).toHaveBeenCalledWith(
    "navigation.home.save",
    {
      revision: "r1",
      items: [{ ...projects, size: "full" }],
    },
    expect.any(String),
  );
});

it("reports when a suggestion already matches the layout", async () => {
  layout.items = [{ ...projects, size: "full" }];
  mount();
  await screen.findByText("Horizon");
  await suggest(userEvent.setup());
  expect(screen.getByText(/already matches/)).toBeVisible();
  expect(button("Apply changes")).toBeDisabled();
  expect(runtimeSave).not.toHaveBeenCalled();
});

it("discards stale proposals when an update conflicts and a widget has been revoked", async () => {
  const user = userEvent.setup();
  vi.mocked(runtimeSave).mockImplementationOnce(async () => {
    layout = {
      revision: "r2",
      items: [projects],
      widgets: [mine],
      defaults: [projects],
    };
    throw new ApiError("conflict", 409);
  });
  mount();
  await screen.findByText("Horizon");
  await suggest(user);
  await user.click(button("Apply changes"));
  expect(await screen.findByText(/Your home layout has changed/)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Apply changes" })).toBeNull();
  expect(screen.queryByText("Unread")).toBeNull();
  await user.click(button("Discard draft"));
  await user.click(button("Customize home"));
  expect(screen.queryByRole("button", { name: "Add Unread" })).toBeNull();
  expect(runtimeSave).toHaveBeenCalledTimes(1);
});
