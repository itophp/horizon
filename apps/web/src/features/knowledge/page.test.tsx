import { readFileSync } from "node:fs";
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { ApiError } from "@/api/client/request";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";
import { DynamicApplicationRoute } from "@/features/application-runtime/route";
import { changeLanguage, i18n } from "@/i18n";

const api = vi.hoisted(() => ({
  application: vi.fn(),
  read: vi.fn(),
  execute: vi.fn(),
  query: vi.fn(),
  document: vi.fn(),
  permissions: [] as string[],
}));

vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeApplication: api.application,
  runtimeRead: api.read,
  runtimeExecute: api.execute,
}));

vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "tenant-a",
    permissions: api.permissions,
    account: { id: 4, fullName: "Ada", memberships: [] },
  }),
}));

vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_key: string, fallback: unknown) => fallback,
  }),
}));

const applications = JSON.parse(
  readFileSync("../../docs/generated/runtime/applications.json", "utf8"),
) as RuntimeApplicationV2[];
const application = applications.find(({ id }) => id === "knowledge")!;

const document = {
  id: 7,
  title: "Remote access policy",
  source: "manual",
  chunks: 3,
  createdAt: "2026-10-31T09:00:00Z",
};

function show(path = "/knowledge") {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <MemoryRouter initialEntries={[path]}>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <DynamicApplicationRoute />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>,
  );
  return client;
}

beforeEach(async () => {
  await changeLanguage("en", false);
  api.permissions = [
    "knowledge.query",
    "knowledge.read",
    "knowledge.create",
    "knowledge.delete",
    "knowledge.reindex",
  ];
  api.query.mockReset().mockResolvedValue({ documents: [document] });
  api.document.mockReset().mockResolvedValue({
    ...document,
    content: "Staff must use the VPN.",
    version: "current-version",
  });
  api.execute.mockReset().mockResolvedValue({ status: "succeeded" });
  api.application.mockReset().mockResolvedValue(application);
  api.read.mockReset().mockImplementation((name, input, ...rest) => {
    switch (name) {
      case "application.runtime.list":
        return Promise.resolve({ items: [application] });
      case "knowledge.query":
        return api.query(input, ...rest);
      case "knowledge.read":
        return api.document(input, ...rest);
      default:
        return Promise.reject(new Error(name));
    }
  });
});

it("uses the Runtime table and shows fragment counts", async () => {
  show();
  const row = await screen.findByRole("row", { name: /Remote access policy/ });
  expect(within(row).getByText("3")).toBeVisible();
  expect(screen.getByRole("button", { name: "Search" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Manage columns" })).toBeVisible();
  expect(api.application).toHaveBeenCalledWith(
    "knowledge",
    expect.any(AbortSignal),
  );
});

it("submits a content query and opens the original text from a result", async () => {
  api.permissions = ["knowledge.query", "knowledge.read"];
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole("button", { name: "Search" }));
  await user.type(
    await screen.findByRole("textbox", { name: "Value for Search" }),
    " VPN ",
  );
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  await waitFor(() =>
    expect(api.query).toHaveBeenLastCalledWith(
      { filters: [{ key: "keyword", condition: "contains", value: "VPN" }] },
      expect.any(AbortSignal),
      "1.0.0",
    ),
  );
  await user.click(await screen.findByRole("link", { name: "View text" }));
  expect(await screen.findByText("Staff must use the VPN.")).toBeVisible();
  expect(api.document).toHaveBeenCalledWith(
    { id: 7 },
    expect.any(AbortSignal),
    "1.0.0",
  );
  expect(
    screen.getByRole("link", { name: "Back to knowledge base" }),
  ).toHaveAttribute("href", "/knowledge");
});

it("moves through cursor pages and resets the cursor for a new search", async () => {
  api.query.mockImplementation(async ({ beforeId }) =>
    beforeId
      ? { documents: [{ ...document, id: 5, title: "Older document" }] }
      : { documents: [document], nextBeforeId: document.id },
  );
  const user = userEvent.setup();
  show();
  await user.click(await screen.findByRole("button", { name: "Next" }));
  expect(await screen.findByText("Older document")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Previous" }));
  expect(await screen.findByText(document.title)).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Next" }));
  expect(await screen.findByText("Older document")).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Search" }));
  await user.type(
    await screen.findByRole("textbox", { name: "Value for Search" }),
    "VPN",
  );
  await user.click(screen.getByRole("button", { name: "Apply filter" }));
  await waitFor(() =>
    expect(api.query).toHaveBeenLastCalledWith(
      { filters: [{ key: "keyword", condition: "contains", value: "VPN" }] },
      expect.any(AbortSignal),
      "1.0.0",
    ),
  );
});

it("blocks a directly opened document for an account without read access", async () => {
  api.permissions = ["knowledge.query"];
  show("/knowledge/7");
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(api.document).not.toHaveBeenCalled();
});

it("edits the document from its details and reloads the saved text", async () => {
  api.permissions.push("knowledge.update");
  api.document
    .mockResolvedValueOnce({
      ...document,
      content: "Original text",
      version: "current-version",
    })
    .mockResolvedValueOnce({
      ...document,
      title: "New title",
      content: "Updated text",
      version: "next-version",
    });
  const user = userEvent.setup();
  show("/knowledge/7");
  await user.click(
    await screen.findByRole("button", { name: "Edit document" }),
  );
  const title = screen.getByLabelText("Title");
  const content = screen.getByLabelText("Content");
  await user.clear(title);
  await user.type(title, "New title");
  await user.clear(content);
  await user.type(content, "Updated text");
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(
    await screen.findByText("Document updated. Its new index is active."),
  ).toBeVisible();
  expect(await screen.findByText("Updated text")).toBeVisible();
  expect(api.execute).toHaveBeenCalledWith(
    "knowledge.update",
    "1.0.0",
    {
      id: 7,
      expectedVersion: "current-version",
      title: "New title",
      content: "Updated text",
    },
    expect.any(String),
    expect.any(String),
    expect.objectContaining({ pageId: "knowledge.detail" }),
  );
});

it("keeps the original revision and draft when a refresh finds a concurrent edit", async () => {
  api.permissions.push("knowledge.update");
  api.execute.mockResolvedValueOnce({
    status: "failed",
    errorCode: "conflict",
  });
  const user = userEvent.setup();
  const client = show("/knowledge/7");
  await user.click(
    await screen.findByRole("button", { name: "Edit document" }),
  );
  const content = screen.getByLabelText("Content");
  await user.clear(content);
  await user.type(content, "My draft");
  api.document.mockResolvedValue({
    ...document,
    content: "Someone else's edit",
    version: "newer-version",
  });
  await client.invalidateQueries({ queryKey: ["protocol-v3"] });
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "This document has changed.",
  );
  expect(content).toHaveValue("My draft");
  expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  expect(api.execute.mock.calls[0]?.[2]).toMatchObject({
    expectedVersion: "current-version",
  });
});

it("indexes a pasted document and clears the form", async () => {
  const user = userEvent.setup();
  show();
  const add = await screen.findByRole("button", { name: "Add a document" });
  await screen.findByText(document.title);
  await user.click(add);
  await user.type(
    await screen.findByRole("textbox", { name: "Title" }),
    "Remote access policy",
  );
  await user.type(screen.getByLabelText("Content"), "Staff must use the VPN.");
  await user.click(screen.getByRole("button", { name: "Index document" }));
  await waitFor(() =>
    expect(api.execute).toHaveBeenCalledWith(
      "knowledge.create",
      "1.0.0",
      { title: "Remote access policy", content: "Staff must use the VPN." },
      expect.any(String),
      expect.any(String),
      expect.objectContaining({ pageId: "knowledge.list" }),
    ),
  );
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await user.click(add);
  expect(await screen.findByLabelText("Content")).toHaveValue("");
});

it("sends only the draft title to the form assistant and keeps indexing manual", async () => {
  api.permissions.push("application.runtime.ai.suggest");
  api.execute.mockResolvedValueOnce({
    status: "succeeded",
    data: { suggestions: [{ field: "title", value: "VPN access policy" }] },
  });
  const user = userEvent.setup();
  show();
  await screen.findByText(document.title);
  await user.click(screen.getByRole("button", { name: "Add a document" }));
  await user.type(
    await screen.findByRole("textbox", { name: "Title" }),
    "VPN policy",
  );
  await user.type(
    screen.getByRole("textbox", { name: "Content" }),
    "Private document text",
  );
  const assistant = screen.getByRole("button", { name: "Suggest a title" });
  await user.click(assistant);
  await user.click(screen.getByRole("button", { name: "Generate with AI" }));
  expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
    "application.runtime.ai.suggest",
    "1.0.0",
    expect.objectContaining({ draft: { title: "VPN policy" }, recordId: 0 }),
  ]);
  expect(JSON.stringify(api.execute.mock.calls[0]?.[2])).not.toContain(
    "Private document text",
  );
  await user.click(assistant);
  await waitFor(() =>
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue(
      "VPN access policy",
    ),
  );
  expect(api.execute).toHaveBeenCalledTimes(1);
});

it("deletes a document only after confirmation", async () => {
  const user = userEvent.setup();
  show();
  const row = await screen.findByRole("row", { name: /Remote access policy/ });
  await user.click(within(row).getByRole("button", { name: /actions/i }));
  await user.click(await screen.findByRole("menuitem", { name: "Delete" }));
  expect(api.execute).not.toHaveBeenCalled();
  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Delete “Remote access policy”");
  await user.click(within(dialog).getByRole("button", { name: "Delete" }));
  await waitFor(() =>
    expect(api.execute.mock.calls[0]?.slice(0, 3)).toEqual([
      "knowledge.delete",
      "1.0.0",
      { id: 7 },
    ]),
  );
});

it("reports the vector store failure and confirms a successful retry", async () => {
  api.permissions.push("ai.config.read");
  api.execute
    .mockRejectedValueOnce(
      new ApiError("knowledge_vector_store_unavailable", 400),
    )
    .mockResolvedValueOnce({ status: "succeeded", data: { documents: 1 } });
  show();
  const user = userEvent.setup();
  const rebuild = await screen.findByRole("button", {
    name: "Rebuild vectors",
  });
  await user.click(rebuild);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "The Redis vector store is unavailable",
  );
  expect(
    screen.getByRole("link", { name: "AI Configuration" }),
  ).toHaveAttribute("href", "/ai-settings?tab=general");
  await user.click(rebuild);
  expect(await screen.findByRole("status")).toHaveTextContent(
    "Rebuilt 1 document",
  );
  expect(screen.queryByRole("alert")).toBeNull();
});

it("hides writing and detail links when only query access is granted", async () => {
  api.permissions = ["knowledge.query"];
  show();
  expect(await screen.findByText(document.title)).toBeVisible();
  expect(screen.queryByRole("button", { name: "Add a document" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Rebuild vectors" })).toBeNull();
  expect(screen.queryByRole("link", { name: "View text" })).toBeNull();
});
