import { beforeEach, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { changeLanguage, i18n } from "@/i18n";
import { AssistantProvider } from "@/features/assistant/provider";
import type { HomeLayout } from "./api";
import { LayoutSuggestion } from "./layout-suggestion";

const mocks = vi.hoisted(() => ({
  status: vi.fn(),
  agent: vi.fn(),
  propose: vi.fn(),
  permissions: ["assistant:use"],
  active: true,
}));
vi.mock("@/features/application-runtime/workspace", () => ({
  useWorkspaceActive: () => mocks.active,
}));
vi.mock("./api", () => ({ requestHomeProposal: mocks.propose }));
vi.mock("@/api/generated/baseline", () => ({
  assistantStatus: mocks.status,
  assistantAgent: mocks.agent,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "test",
    account: { id: 1 },
    identityBindingId: 4,
    authorizationVersion: "v1",
    permissions: mocks.permissions,
  }),
}));
vi.mock("@/features/webmcp/provider", () => ({
  useWebMcp: () => ({
    toolCount: 0,
    connection: {
      ensureLocalTools: async () => undefined,
      registry: { list: () => [] },
    },
  }),
}));

const layout: HomeLayout = {
  revision: "r1",
  items: [],
  defaults: [],
  widgets: [
    {
      key: "mail.unread",
      applicationId: "mail",
      version: "1.0.0",
      title: { key: "mail:unread", en: "Unread", zhCN: "未读" },
      renderer: "count",
      rendererVersion: "1.0",
      sizes: ["half", "full"],
      defaultSize: "half",
      order: 1,
      menuKey: "mail/inbox",
    },
  ],
};
const proposal = {
  items: [{ key: "mail.unread", version: "1.0.0", size: "full" }],
  clarification: "",
};

beforeEach(async () => {
  await changeLanguage("en", false);
  window.sessionStorage.clear();
  vi.resetAllMocks();
  mocks.permissions = ["assistant:use"];
  mocks.active = true;
  mocks.status.mockResolvedValue({
    status: 200,
    data: { enabled: true, configured: true, agentEnabled: true },
  });
});

function show(initial?: HomeLayout) {
  const client = new QueryClient();
  const user = userEvent.setup();
  const onPropose = vi.fn();
  const view = (current?: HomeLayout, disabled = false) => (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <AssistantProvider>
            <LayoutSuggestion
              layout={current}
              disabled={disabled}
              onPropose={onPropose}
            />
          </AssistantProvider>
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  const { rerender } = render(view(initial));
  return {
    user,
    onPropose,
    update: (next?: HomeLayout, disabled = false) =>
      rerender(view(next, disabled)),
    adjust: async () => {
      await user.click(
        await screen.findByRole("button", { name: "Adjust homepage" }),
      );
      const input = screen.getByRole("textbox");
      await user.type(input, "Show unread mail{Enter}");
      return input;
    },
  };
}

it("only opens a layout prompt on demand with authorized widgets", async () => {
  const { user, update } = show();
  const button = await screen.findByRole("button", { name: "Adjust homepage" });
  expect(button).toBeDisabled();
  update({ ...layout, widgets: [] });
  expect(button).toBeDisabled();
  update(layout);
  expect(button).toBeEnabled();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
  await user.click(button);
  expect(screen.getByRole("dialog", { name: "Adjust homepage" })).toBeVisible();
  const input = screen.getByRole("textbox");
  await user.type(input, "Suggest an arrangement");
  fireEvent.keyDown(input, { key: "Enter", isComposing: true, keyCode: 229 });
  expect(mocks.agent).not.toHaveBeenCalled();
  expect(mocks.propose).not.toHaveBeenCalled();
  await user.keyboard("{Escape}");
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  await waitFor(() => expect(button).toHaveFocus());
});

it("sends only a question and revision, asks for clarification, then offers a draft", async () => {
  mocks.propose
    .mockResolvedValueOnce({ ...proposal, clarification: "How wide?" })
    .mockResolvedValueOnce(proposal);
  const { user, adjust, onPropose } = show(layout);
  const input = await adjust();
  expect(await screen.findByText("How wide?")).toBeVisible();
  expect(mocks.propose).toHaveBeenCalledWith(
    "Show unread mail",
    "r1",
    expect.any(AbortSignal),
  );
  expect(onPropose).not.toHaveBeenCalled();
  expect(input).toHaveValue("Show unread mail");
  await user.type(input, " full width");
  await user.click(screen.getByRole("button", { name: "Preview changes" }));
  expect(onPropose).toHaveBeenCalledWith(proposal.items);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.queryByText("How wide?")).not.toBeInTheDocument();
  expect(mocks.agent).not.toHaveBeenCalled();
});

it.each(["revision", "draft", "permission", "layout", "close", "stop"])(
  "aborts a suggestion after a change to %s, even when the response ignores cancellation",
  async (change) => {
    let finish!: (reply: unknown) => void;
    mocks.propose.mockReturnValue(
      new Promise((resolve) => {
        finish = resolve;
      }),
    );
    const { user, adjust, update, onPropose } = show(layout);
    await adjust();
    const signal = mocks.propose.mock.calls[0][2];
    if (change === "revision") update({ ...layout, revision: "r2" });
    if (change === "draft") update(layout, true);
    if (change === "layout") update();
    if (change === "permission") {
      mocks.permissions = [];
      update(layout);
      expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    }
    if (change === "close")
      await user.click(screen.getByRole("button", { name: "Close" }));
    if (change === "stop")
      await user.click(screen.getByRole("button", { name: "Stop" }));
    expect(signal.aborted).toBe(true);
    await act(async () => finish(proposal));
    expect(onPropose).not.toHaveBeenCalled();
  },
);

it("keeps raw errors out of the page and allows correction", async () => {
  mocks.propose.mockRejectedValueOnce(new Error("private upstream text"));
  const { adjust, onPropose } = show(layout);
  await adjust();
  expect(await screen.findByRole("alert")).not.toHaveTextContent(
    "private upstream text",
  );
  expect(screen.getByRole("button", { name: "Preview changes" })).toBeEnabled();
  expect(onPropose).not.toHaveBeenCalled();
});

it("keeps the prompt and cancels an unfinished layout suggestion on a hidden tab", async () => {
  let finish!: (reply: unknown) => void;
  mocks.propose.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const { adjust, update, onPropose } = show(layout);
  await adjust();
  mocks.active = false;
  update(layout);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(mocks.propose.mock.calls[0][2].aborted).toBe(true);
  await act(async () => finish(proposal));
  mocks.active = true;
  update(layout);
  expect(await screen.findByRole("textbox")).toHaveValue("Show unread mail");
  expect(screen.getByRole("button", { name: "Preview changes" })).toBeEnabled();
  expect(onPropose).not.toHaveBeenCalled();
});

it("does not load the service without the assistant grant", () => {
  mocks.permissions = [];
  show(layout);
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  expect(mocks.status).not.toHaveBeenCalled();
});
