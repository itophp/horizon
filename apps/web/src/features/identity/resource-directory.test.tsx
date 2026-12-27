import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import { ResourceDirectory } from "./resource-directory";

afterEach(() => vi.unstubAllGlobals());

function response(resource: string) {
  return Response.json({
    status: "succeeded",
    data: {
      items: [{ resource, enabled: true, actions: [] }],
      nextAfter: "cursor-1",
    },
  });
}

async function setup() {
  await changeLanguage("en");
  const fetch = vi.fn(async (_url: string, init?: RequestInit) => {
    const input = JSON.parse(String(init?.body)).input;
    return response(input.search || "initial.resource");
  });
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const view = render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ResourceDirectory queryKey={["iam.resources", "scope-a"]} />
        </MemoryRouter>
      </QueryClientProvider>
    </I18nextProvider>,
  );
  await screen.findByText("initial.resource");
  return { user: userEvent.setup(), fetch, client, view };
}

it("keeps the search field and table mounted, cancels a superseded search and ignores repeat submits", async () => {
  const { user, fetch, client, view } = await setup();
  const input = screen.getByRole("textbox", { name: "Search resources" });
  const table = screen.getByRole("table");
  fetch.mockImplementationOnce(
    (_url, init) =>
      new Promise<Response>((_, reject) =>
        init?.signal?.addEventListener("abort", () =>
          reject(init.signal?.reason),
        ),
      ),
  );
  await user.type(input, "old{Enter}{Enter}");
  expect(input).toHaveFocus();
  expect(screen.getByRole("table")).toBe(table);
  expect(table).toHaveAttribute("aria-busy", "true");
  expect(screen.queryByText("initial.resource")).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
  expect(fetch).toHaveBeenCalledTimes(2);
  const signal = fetch.mock.calls[1][1]?.signal;
  await user.clear(input);
  await user.type(input, "new.resource{Enter}");
  await screen.findByText("new.resource");
  expect(signal?.aborted).toBe(true);
  expect(fetch).toHaveBeenCalledTimes(3);
  expect(screen.getByRole("table")).toBe(table);
  view.unmount();
  client.clear();
});

it("keeps only read-only rows on a temporary failure and clears them if access is revoked", async () => {
  const { user, fetch, client, view } = await setup();
  fetch.mockResolvedValueOnce(
    Response.json({ status: "failed", errorCode: "unavailable" }),
  );
  await user.click(screen.getByRole("button", { name: "Refresh" }));
  const retry = await screen.findByRole("button", { name: "Try again" });
  expect(screen.getByText("initial.resource")).toBeVisible();
  expect(
    screen.queryByRole("button", { name: "Actions" }),
  ).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
  fetch.mockResolvedValueOnce(
    Response.json({ status: "failed", errorCode: "forbidden" }),
  );
  await user.click(retry);
  await waitFor(() =>
    expect(screen.queryByText("initial.resource")).not.toBeInTheDocument(),
  );
  fetch.mockResolvedValueOnce(
    Response.json({ status: "failed", errorCode: "unavailable" }),
  );
  await user.click(await screen.findByRole("button", { name: "Try again" }));
  await screen.findByRole("button", { name: "Try again" });
  expect(screen.queryByText("initial.resource")).not.toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: "Try again" }));
  await screen.findByText("initial.resource");
  expect(screen.getByRole("button", { name: "Actions" })).toBeEnabled();
  view.unmount();
  client.clear();
});
