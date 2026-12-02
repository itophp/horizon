import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { ApiError } from "@/api/client/request";
import { AssistantMarkdown } from "./assistant-markdown";

const api = vi.hoisted(() => ({ read: vi.fn(), save: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({ runtimeRead: api.read }));
vi.mock("@/features/governance/shared", () => ({
  downloadContent: api.save,
  useGovKey: (...values: unknown[]) => ["test-account", ...values],
}));

const mime =
  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
const oldLink =
  "[http://127.0.0.1:5180/documents/download/1](http://127.0.0.1:5180/documents/download/1)";

function show(content: string) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <AssistantMarkdown content={content} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  api.read.mockReset();
  api.save.mockReset();
});

it("labels old links with the stored filename and downloads in the chat", async () => {
  api.read
    .mockResolvedValueOnce({ filename: "月报.xlsx", mime })
    .mockResolvedValueOnce({ filename: "月报.xlsx", mime, content: "UEs=" });
  show(oldLink);
  const link = await screen.findByRole("link", { name: /月报\.xlsx/ });
  expect(link).toHaveAttribute("href", "/documents/download/1");
  expect(api.read).toHaveBeenNthCalledWith(
    1,
    "document.artifact.download",
    { id: 1, metadataOnly: true },
    expect.any(AbortSignal),
  );
  expect(api.save).not.toHaveBeenCalled();
  const currentURL = window.location.href;
  await userEvent.click(link);
  await waitFor(() =>
    expect(api.save).toHaveBeenCalledWith(
      "月报.xlsx",
      new Uint8Array([80, 75]),
      mime,
    ),
  );
  expect(api.read).toHaveBeenNthCalledWith(
    2,
    "document.artifact.download",
    { id: 1 },
    expect.any(AbortSignal),
  );
  expect(window.location.href).toBe(currentURL);
});

it("shows a download failure inline and preserves external links", async () => {
  api.read.mockRejectedValue(new ApiError("forbidden", 403));
  show(
    `${oldLink}\n\n[External report](https://example.com/documents/download/1)`,
  );
  expect(screen.getByRole("link", { name: "External report" })).toHaveAttribute(
    "href",
    "https://example.com/documents/download/1",
  );
  await userEvent.click(screen.getByRole("link", { name: "Download file" }));
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(api.read).toHaveBeenCalledTimes(2);
  expect(api.save).not.toHaveBeenCalled();
});
