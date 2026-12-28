import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import { changeLanguage, i18n } from "@/i18n";
import { ComponentObservations } from "./component-observations";

const api = vi.hoisted(() => ({ read: vi.fn() }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({ tenantId: "tenant", account: { id: 1 } }),
}));

it("keeps the focused filter mounted and replaces results with placeholders until the scoped read completes", async () => {
  await changeLanguage("en", false);
  let finish!: () => void;
  const pending = new Promise<{ items: [] }>((resolve) => {
    finish = () => resolve({ items: [] });
  });
  api.read.mockResolvedValueOnce({ items: [] }).mockReturnValueOnce(pending);
  const user = userEvent.setup();
  const { container } = render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={["/ai?view=components"]}>
        <ComponentObservations />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await screen.findByText("No matching runs.");
  const input = screen.getByRole("textbox", { name: "Application ID" });
  await user.type(input, "projects{Enter}");
  expect(await screen.findByRole("status")).toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: "Application ID" })).toBe(input);
  expect(input).toHaveFocus();
  expect(input).toHaveValue("projects");
  expect(api.read).toHaveBeenLastCalledWith(
    "application.runtime.ai.observations.list",
    { applicationId: "projects" },
    expect.any(AbortSignal),
  );
  expect(screen.queryByText("No matching runs.")).toBeNull();
  expect(screen.queryByText(/Recent runs/)).toBeNull();
  expect(
    container.querySelectorAll('[data-slot="skeleton"]').length,
  ).toBeGreaterThan(1);
  finish();
  expect(await screen.findByText("No matching runs.")).toBeVisible();
});

it("retains the current statistics only for a transient error and clears them after permission denial", async () => {
  await changeLanguage("en", false);
  api.read
    .mockResolvedValueOnce({ items: [] })
    .mockRejectedValueOnce(new ApiError("internal", 500))
    .mockRejectedValueOnce(new ApiError("forbidden", 403))
    .mockRejectedValueOnce(new ApiError("internal", 500));
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ComponentObservations />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  await screen.findByText(/Recent runs/);
  const refresh = () =>
    act(async () => {
      await client.invalidateQueries();
    });
  await refresh();
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.getByText(/Recent runs/)).toBeVisible();
  await refresh();
  await waitFor(() => expect(screen.queryByText(/Recent runs/)).toBeNull());
  expect(screen.getByRole("alert")).toBeVisible();
  await refresh();
  await screen.findByRole("alert");
  expect(screen.queryByText(/Recent runs/)).toBeNull();
});

it("shows a load error without zero totals, then shows the empty state after retry succeeds", async () => {
  await changeLanguage("en");
  api.read
    .mockRejectedValueOnce(new ApiError("internal", 500))
    .mockResolvedValueOnce({ items: [] });
  const user = userEvent.setup();
  const client = new QueryClient();

  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={["/ai?view=components"]}>
          <ComponentObservations />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Could not load AI component runs.",
  );
  expect(screen.queryByText(/Recent runs/)).not.toBeInTheDocument();
  expect(screen.queryByText("No matching runs.")).not.toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Retry" }));

  expect(await screen.findByText("No matching runs.")).toBeInTheDocument();
  expect(screen.getByText(/Recent runs/)).toHaveTextContent("0");
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

it("opens and closes a run's details from the keyboard", async () => {
  await changeLanguage("en", false);
  api.read.mockResolvedValueOnce({
    items: [
      {
        invocationId: "invocation-1",
        traceId: "trace-1",
        applicationId: "projects",
        componentId: "summary",
        componentKind: "detail",
        status: "succeeded",
        outcome: "generated",
        createdAt: "2026-01-01T00:00:00Z",
        durationMs: 25,
      },
    ],
  });
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <ComponentObservations />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  const trigger = await screen.findByRole("button", {
    name: /projects.*summary/,
  });
  expect(trigger).toHaveAttribute("aria-expanded", "false");
  trigger.focus();
  await user.keyboard("{Enter}");
  expect(screen.getByText("trace-1")).toBeVisible();
  await user.keyboard(" ");
  expect(trigger).toHaveAttribute("aria-expanded", "false");
});
