import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { beforeEach, it, expect, vi } from "vitest";
import { i18n, changeLanguage } from "@/i18n";
import type { AIRun } from "@/api/generated/models";
import { MemoryReview, memorySuggestion } from "./memory-review";
import { getPageReference } from "@/features/application-runtime/semantic-store";

const api = vi.hoisted(() => ({
  get: vi.fn(),
  save: vi.fn(),
  archive: vi.fn(),
  sources: vi.fn(),
  list: vi.fn(),
  correct: vi.fn(),
}));
vi.mock("@/lib/capabilities", () => ({
  memoryGet: api.get,
  memoryCreate: api.save,
  memoryArchive: api.archive,
  memorySources: api.sources,
  memoryList: api.list,
  memoryCorrect: api.correct,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    tenantId: "a",
    account: { id: 1 },
    permissions: [
      "memory.item.create",
      "memory.item.get",
      "memory.item.archive",
      "memory.item.sources",
      "memory.item.list",
      "memory.item.correct",
    ],
  }),
}));
const run: AIRun = {
  id: 9,
  question: "请记住：报表金额保留两位小数。",
  answer: "OK",
  status: "completed",
  agent: "workspace_agent",
  model: "glm-test",
  instructionVersion: "test",
  origin: "human-ui",
  errorCode: "",
  toolCalls: 1,
  promptTokens: 12,
  completionTokens: 8,
  durationMs: 900,
  traceId: "trace-1234567890",
  correlationId: "trace-1234567890",
  causationId: "run:9",
  triggerDepth: 0,
  triggerPolicy: "",
  eventId: "",
  createdAt: "2026-10-31T02:00:00Z",
  finishedAt: "2026-10-31T02:00:01Z",
  invocations: [
    {
      invocationId: "inv_1",
      approvalId: 0,
      capability: "memory.item.get",
      version: "1.0.0",
      origin: "agent",
      status: "succeeded",
      input: { id: 7 },
      inputDigest: "digest",
      result: undefined,
      errorCode: "",
      correlationId: "trace-1234567890",
      causationId: "run:9",
      triggerDepth: 0,
      durationMs: 3,
      traceId: "trace-1234567890",
      createdAt: "2026-10-31T02:00:00Z",
      finishedAt: "",
    },
  ],
};
beforeEach(async () => {
  vi.clearAllMocks();
  await changeLanguage("en");
});
it("proposes only explicit instructions and filters sensitive statements", () => {
  expect(memorySuggestion("普通问题")).toBeUndefined();
  expect(memorySuggestion("记住我的密码是 test")).toBeUndefined();
  expect(memorySuggestion("Do not remember that I like lists")).toBeUndefined();
  expect(memorySuggestion("I prefer tables")?.summary).toBe("tables");
  expect(getPageReference("/projects/23/tasks/10")).toMatchObject({
    entity: "project",
    entityId: 23,
  });
  expect(getPageReference("/projects/import")).toBeUndefined();
});
it("reviews actual hits and waits for confirmation before saving a candidate", async () => {
  api.sources.mockResolvedValue({
    data: {
      sources: [
        {
          eventType: "agent.task.completed",
          eventId: "run:2:completed",
          occurredAt: "2026-10-31T00:00:00Z",
        },
      ],
    },
  });
  api.get.mockResolvedValue({
    data: {
      id: 7,
      version: 2,
      title: "Old preference",
      summary: "Old note",
      verificationStatus: "confirmed",
    },
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <MemoryReview run={run} />
      </I18nextProvider>
    </QueryClientProvider>,
  );
  expect(await screen.findByDisplayValue("Old preference")).toBeVisible();
  expect(api.save).not.toHaveBeenCalled();
  expect(api.sources).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Source events" }));
  expect(await screen.findByText(/run:2:completed/)).toBeVisible();
  expect(api.sources).toHaveBeenCalledWith(7);
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  await userEvent.click(
    screen.getByRole("button", { name: "Confirm and save" }),
  );
  expect(await screen.findByRole("status")).toBeVisible();
  expect(api.save).toHaveBeenCalledWith(
    expect.objectContaining({
      summary: "报表金额保留两位小数",
      confirmed: true,
      memoryType: "preference",
      sourceEventId: "run:9:completed",
    }),
  );
  await userEvent.click(screen.getByRole("button", { name: "Archive" }));
  expect(api.archive).toHaveBeenCalledWith(7, 2);
});

it("allows a reviewer to confirm an unverified note without surfacing historical activity", async () => {
  api.list.mockResolvedValue({
    data: {
      items: [
        {
          id: 1,
          title: "Old click",
          summary: "Visit",
          partition: "activity",
          version: 1,
          verificationStatus: "unverified",
        },
        {
          id: 2,
          title: "My report",
          summary: "Monthly",
          partition: "agent",
          version: 3,
          verificationStatus: "unverified",
        },
        {
          id: 3,
          title: "Reviewed",
          summary: "Done",
          partition: "agent",
          version: 1,
          verificationStatus: "confirmed",
        },
      ],
    },
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <MemoryReview run={{ ...run, question: "Hi", invocations: [] }} />
      </I18nextProvider>
    </QueryClientProvider>,
  );
  await userEvent.click(
    screen.getByRole("button", { name: "Manage personal memory" }),
  );
  await userEvent.click(
    screen.getByRole("button", {
      name: "Review unconfirmed personal memories",
    }),
  );
  expect(await screen.findByDisplayValue("My report")).toBeVisible();
  expect(screen.queryByDisplayValue("Old click")).toBeNull();
  expect(screen.queryByDisplayValue("Reviewed")).toBeNull();
  await userEvent.click(
    screen.getByRole("button", { name: "Confirm and save" }),
  );
  expect(api.correct).toHaveBeenCalledWith({
    id: 2,
    version: 3,
    title: "My report",
    summary: "Monthly",
    confirmed: true,
  });
});
