import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";
import { downloadContent } from "@/features/governance/shared";
import { changeLanguage, i18n } from "@/i18n";
import { runtimeRead } from "@/lib/capabilities";
import { AIUsageDashboard } from "./dashboard";
import { UsageRequests } from "./requests";

const session = vi.hoisted(() => ({
  tenantId: "test-workspace",
  account: { id: 1 },
  identityBindingId: "test-binding",
  permissions: ["ai.usage.list", "ai.usage.get"],
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => session,
}));
vi.mock("@/features/governance/shared", () => ({ downloadContent: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({ runtimeRead: vi.fn() }));

it("keeps missing tokens distinct and resolves a request within the selected run", async () => {
  await changeLanguage("en", false);
  const row = {
    id: "3f3cb46e-b81e-4df7-aaf4-bb7f2d5d26e9",
    runRef: "ai:44",
    agent: "test-agent",
    version: "1",
    origin: "workbench",
    scene: "",
    provider: "fixture",
    model: "fixture-model",
    modelConfiguration: "fixture-profile",
    invocationId: "",
    startedAt: "2026-01-19T01:30:00Z",
    inputTokens: 0,
    status: "succeeded",
    usageStatus: "partial",
  };
  vi.mocked(runtimeRead).mockImplementation(async (name) =>
    name === "ai.usage.list" ? { items: [row] } : row,
  );
  const base = {
    from: "2026-01-19",
    to: "2026-01-20",
    zone: "UTC",
    runRef: "ai:44",
  };
  const user = userEvent.setup();
  render(
    <MemoryRouter>
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <UsageRequests
            base={base}
            formatTime={(value) => value}
            format={String}
          />
        </I18nextProvider>
      </QueryClientProvider>
    </MemoryRouter>,
  );
  const button = await screen.findByRole("button", { name: row.startedAt });
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.list",
    expect.objectContaining({ runRef: "ai:44", sort: "sequence" }),
    expect.any(AbortSignal),
  );
  expect(screen.getAllByText("Unknown").length).toBeGreaterThan(0);
  expect(screen.getByText("0")).toBeVisible();
  await user.click(button);
  expect(await screen.findByText(row.id)).toBeVisible();
  expect(runtimeRead).toHaveBeenCalledWith(
    "ai.usage.get",
    expect.objectContaining({ id: row.id, runRef: "ai:44" }),
    expect.any(AbortSignal),
  );
});

it("discards a CSV arriving after the active identity changes", async () => {
  await changeLanguage("en", false);
  const original = { ...session };
  session.permissions = ["ai.usage.summary", "ai.usage.export"];
  try {
    let finishExport!: (result: { csv: string; rows: number }) => void;
    const pending = new Promise<{ csv: string; rows: number }>((resolve) => {
      finishExport = resolve;
    });
    let exportSignal: AbortSignal | undefined;
    vi.mocked(runtimeRead).mockImplementation(async (name, _input, signal) => {
      if (name === "ai.usage.export") {
        exportSignal = signal;
        return pending;
      }
      return { current: { requests: 1, runs: 1, reported: 1 }, items: [] };
    });
    const client = new QueryClient();
    const page = () => (
      <MemoryRouter>
        <QueryClientProvider client={client}>
          <I18nextProvider i18n={i18n}>
            <AIUsageDashboard props={{}} readOnly={false} emit={vi.fn()} />
          </I18nextProvider>
        </QueryClientProvider>
      </MemoryRouter>
    );
    const user = userEvent.setup();
    const view = render(page());
    const button = screen.getByRole("button", { name: "Export CSV" });
    await waitFor(() => expect(button).toBeEnabled());
    await user.click(button);
    expect(exportSignal?.aborted).toBe(false);
    session.identityBindingId = "different-binding";
    view.rerender(page());
    expect(exportSignal?.aborted).toBe(true);
    await act(async () => finishExport({ csv: "usage", rows: 1 }));
    await waitFor(() => expect(button).toBeEnabled());
    expect(downloadContent).not.toHaveBeenCalled();
  } finally {
    Object.assign(session, original);
  }
});
