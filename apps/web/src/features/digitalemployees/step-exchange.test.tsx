import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import type { AiUsageGetOutput } from "@/api/generated/capability-ai-config";
import { PresentationPermissions } from "@/features/application-runtime/protocol/component-registry";
import { changeLanguage, i18n } from "@/i18n";
import { StepExchange } from "./step-exchange";

const api = vi.hoisted(() => ({ read: vi.fn(), version: "one" }));
vi.mock("@/lib/capabilities", async (original) => ({
  ...(await original<typeof import("@/lib/capabilities")>()),
  runtimeRead: api.read,
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({
    account: { id: 51 },
    tenantId: "test",
    authorizationVersion: api.version,
  }),
}));

const permissions = [
  "digitalEmployee.run.get",
  "assistant:use",
  "ai.usage.list",
  "ai.usage.get",
];
const step = {
  ref: "lead@2",
  name: "Analyst",
  stage: "summary",
  startedAt: "2026-12-29T12:00:00.7125544Z",
  elapsedMs: 287,
  input: "Summary of the evidence",
  output: "Draft",
};
const request: AiUsageGetOutput = {
  id: "783f2057-95ae-4a68-8252-9b2c450a17a5",
  agent: "lead",
  version: "2",
  purpose: "generation",
  startedAt: step.startedAt,
  runRef: "digitalEmployee:10",
  scene: "digitalEmployee.run.summary",
  origin: "component",
  provider: "test",
  model: "test-model",
  modelConfiguration: "",
  invocationId: "",
  status: "failed",
  usageStatus: "unknown",
};
const retry = {
  ...request,
  id: "0561400c-6700-4392-af14-9f59ba005736",
  status: "succeeded",
  purpose: "retry",
} satisfies AiUsageGetOutput;
const range = {
  scope: "own",
  zone: "UTC",
  from: "2026-12-29T12:00:00.000Z",
  to: "2026-12-29T12:00:02.000Z",
  runRef: request.runRef,
  scene: request.scene,
  origin: request.origin,
  agent: request.agent,
  agentVersion: request.version,
};

function mount(allow = permissions) {
  const client = new QueryClient();
  const page = (grants: string[], current = step) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <I18nextProvider i18n={i18n}>
          <PresentationPermissions.Provider value={grants}>
            <StepExchange runId={10} step={current} />
          </PresentationPermissions.Provider>
        </I18nextProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const view = render(page(allow));
  return {
    client,
    user: userEvent.setup(),
    update: (grants = permissions, current = step) =>
      view.rerender(page(grants, current)),
  };
}

beforeEach(async () => {
  await changeLanguage("en", false);
  api.version = "one";
  api.read.mockReset().mockImplementation((action, input) => {
    if (action === "ai.usage.list")
      return input.cursor
        ? { items: [retry] }
        : { items: [request], nextCursor: "next" };
    if (action === "ai.usage.get")
      return input.id === request.id
        ? { ...request, traceStatus: "missing" }
        : ({
            ...retry,
            traceStatus: "available",
            trace: {
              request: [
                { role: "system", redacted: true },
                { role: "user", content: "Sent evidence" },
              ],
              response: [{ role: "assistant", content: "Model response" }],
              capabilityCalls: [
                {
                  capability: "order.update",
                  version: "1.2.0",
                  status: "awaiting_approval",
                  errorCode: "approval_required",
                  approvalId: 507,
                  input: '{"account":"[redacted]"}',
                  output: '{"status":"awaiting_approval"}',
                  durationMs: 43,
                },
              ],
              partial: false,
            },
          } satisfies AiUsageGetOutput);
    throw new Error(action);
  });
});

it("loads the selected step on demand and reads only the selected request, including retries", async () => {
  const { user, client } = mount();
  expect(api.read).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Model exchange" }));
  expect(
    await screen.findByText("No message record is available for this request."),
  ).toBeVisible();
  expect(api.read.mock.calls.map(([action, input]) => [action, input])).toEqual(
    [
      ["ai.usage.list", { ...range, sort: "sequence", limit: 100 }],
      [
        "ai.usage.list",
        { ...range, sort: "sequence", limit: 100, cursor: "next" },
      ],
      ["ai.usage.get", { ...range, id: request.id }],
    ],
  );
  await user.click(screen.getByRole("button", { name: "Next request" }));
  expect(await screen.findByText("Sent evidence")).toBeVisible();
  expect(screen.getByText("Model response")).toBeVisible();
  expect(screen.getByText("Approval #507")).toBeVisible();
  expect(screen.getByText("Lead synthesis")).toBeVisible();
  expect(screen.getByText("Protected content is hidden.")).toBeVisible();
  expect(screen.getByText(retry.id)).toBeVisible();
  expect(api.read.mock.calls.at(-1)?.[1]).toEqual({ ...range, id: retry.id });
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() =>
    expect(
      client
        .getQueryCache()
        .getAll()
        .some((item) => item.queryKey.includes(retry.id)),
    ).toBe(false),
  );
});

it("loads every request for the step only on demand and groups receipts without showing model messages", async () => {
  const { user, client } = mount();
  expect(api.read).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Capability calls" }));
  expect(await screen.findByText("Approval #507")).toBeVisible();
  expect(screen.getByText("Request 1")).toBeVisible();
  expect(
    screen.getByText(
      "No capability call record is available for this request.",
    ),
  ).toBeVisible();
  expect(screen.getByText("Request 2")).toBeVisible();
  expect(screen.getByText("order.update@1.2.0")).toBeVisible();
  expect(screen.getByText("43 ms")).toBeVisible();
  expect(screen.getByText("Awaiting approval")).toBeVisible();
  expect(screen.getByText(/The write had not run/)).toBeVisible();
  expect(screen.getByText(/Only fields that the capability/)).toBeVisible();
  expect(screen.queryByText("Error code approval_required")).toBeNull();
  expect(screen.getByText('{"account":"[redacted]"}')).toBeVisible();
  expect(screen.getByText('{"status":"awaiting_approval"}')).toBeVisible();
  expect(screen.queryByText("Sent evidence")).toBeNull();
  expect(screen.queryByText("Model response")).toBeNull();
  expect(
    api.read.mock.calls
      .filter(([action]) => action === "ai.usage.get")
      .map(([, input]) => input),
  ).toEqual([
    { ...range, id: request.id },
    { ...range, id: retry.id },
  ]);
  await user.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() =>
    expect(
      client
        .getQueryCache()
        .getAll()
        .some(
          (query) =>
            query.queryKey.includes(request.id) ||
            query.queryKey.includes(retry.id),
        ),
    ).toBe(false),
  );
});

it("retries a single unreadable receipt without losing the other requests", async () => {
  api.read
    .mockResolvedValueOnce({ items: [request, retry] })
    .mockResolvedValueOnce({ ...request, traceStatus: "error" });
  const { user } = mount();
  await user.click(screen.getByRole("button", { name: "Capability calls" }));
  expect(await screen.findByText("Approval #507")).toBeVisible();
  expect(screen.getByRole("alert")).toHaveTextContent(
    "Could not read the capability calls",
  );
  await user.click(screen.getByRole("button", { name: "Retry" }));
  expect(
    await screen.findByText(
      "No capability call record is available for this request.",
    ),
  ).toBeVisible();
  expect(screen.getByText("Approval #507")).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(
    api.read.mock.calls
      .filter(([action]) => action === "ai.usage.get")
      .map(([, input]) => input.id),
  ).toEqual([request.id, retry.id, request.id]);
});

it("keeps access, expired records and unrecorded calls distinct from zero calls", async () => {
  await changeLanguage("zh-CN", false);
  const expired = { ...request, id: "expired" };
  const historical = { ...request, id: "historical" };
  const trace = { partial: false, request: [], response: [] };
  api.read
    .mockResolvedValueOnce({ items: [request, expired, historical, retry] })
    .mockResolvedValueOnce(request)
    .mockResolvedValueOnce({ ...expired, traceStatus: "expired" })
    .mockResolvedValueOnce({ ...historical, traceStatus: "available", trace })
    .mockResolvedValueOnce({
      ...retry,
      traceStatus: "available",
      trace: { ...trace, capabilityCalls: [] },
    });
  const { user, update } = mount();
  await user.click(screen.getByRole("button", { name: "能力调用" }));
  expect(
    await screen.findByText("当前身份无权查看这些能力调用。"),
  ).toBeVisible();
  expect(screen.getByText("能力调用记录已超过 30 天保留期。")).toBeVisible();
  expect(screen.getByText("本次请求未采集能力调用记录。")).toBeVisible();
  expect(screen.getByText("本次请求未调用能力。")).toBeVisible();
  api.version = "two";
  update();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.read).toHaveBeenCalledTimes(5);
});

it.each(permissions)("makes no exchange request without %s", (permission) => {
  mount(permissions.filter((name) => name !== permission));
  expect(screen.queryByRole("button", { name: "Model exchange" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Capability calls" })).toBeNull();
  expect(api.read).not.toHaveBeenCalled();
});

it("closes the sheet on an identity change and does not load data for the next identity", async () => {
  const { user, update } = mount();
  await user.click(screen.getByRole("button", { name: "Model exchange" }));
  await screen.findByText(request.id);
  const count = api.read.mock.calls.length;
  api.version = "two";
  update();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.read).toHaveBeenCalledTimes(count);
});

it("clears the selected request on a member change and waits for another click", async () => {
  const { user, update } = mount();
  await user.click(screen.getByRole("button", { name: "Model exchange" }));
  await screen.findByText(request.id);
  const count = api.read.mock.calls.length;
  update(permissions, {
    ...step,
    name: "Verifier",
    ref: "vera@7",
    stage: "member",
  });
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.read).toHaveBeenCalledTimes(count);
  api.read.mockResolvedValueOnce({ items: [] });
  await user.click(screen.getByRole("button", { name: "Model exchange" }));
  expect(await screen.findByText(/No matching request/)).toBeVisible();
  expect(api.read).toHaveBeenCalledTimes(count + 1);
  expect(api.read.mock.calls.at(-1)?.[1]).toMatchObject({
    ...range,
    agent: "vera",
    agentVersion: "7",
    scene: "digitalEmployee.run.member",
  });
});
