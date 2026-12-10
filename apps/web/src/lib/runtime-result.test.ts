import { afterEach, expect, it, vi } from "vitest";
import type { CapabilityResult } from "@/api/generated/models";
import { waitForRuntimeResult } from "./runtime-result";

const readInvocation = vi.hoisted(() => vi.fn());

vi.mock("@/api/generated/baseline", () => ({
  capabilityInvocation: readInvocation,
  getCapabilityInvocationUrl: (id: string) =>
    `/api/capabilities/invocations/${id}`,
}));

const accepted: CapabilityResult = {
  status: "executing",
  invocationId: "project-creation-1",
  traceId: "trace-1",
  errorCode: "",
  eventIds: [],
  replayed: false,
};

afterEach(() => {
  vi.useRealTimers();
  vi.resetAllMocks();
});

it("reads the accepted invocation until the workflow result is available", async () => {
  vi.useFakeTimers();
  readInvocation
    .mockResolvedValueOnce({ status: 200, data: { status: "executing" } })
    .mockResolvedValueOnce({
      status: 200,
      data: {
        status: "succeeded",
        errorCode: "",
        result: { data: { id: 8 }, eventIds: ["event-1"] },
      },
    });
  const pending = waitForRuntimeResult(accepted);
  await vi.advanceTimersByTimeAsync(500);
  await expect(pending).resolves.toMatchObject({
    invocationId: accepted.invocationId,
    status: "succeeded",
    data: { id: 8 },
    eventIds: ["event-1"],
  });
  expect(readInvocation).toHaveBeenCalledTimes(2);
  expect(readInvocation).toHaveBeenCalledWith(accepted.invocationId, {
    signal: expect.any(AbortSignal),
  });
});

it("keeps a public field issue reported by a failed workflow", async () => {
  readInvocation.mockResolvedValueOnce({
    status: 200,
    data: {
      status: "failed",
      errorCode: "invalid",
      result: { issue: { reason: "projectCodeContainsHan", field: "code" } },
    },
  });
  await expect(waitForRuntimeResult(accepted)).resolves.toMatchObject({
    invocationId: accepted.invocationId,
    status: "failed",
    errorCode: "invalid",
    issue: { reason: "projectCodeContainsHan", field: "code" },
  });
});

it("leaves immediate confirmation and synchronous results unchanged", async () => {
  const confirmation = { ...accepted, status: "awaiting_approval" as const };
  await expect(waitForRuntimeResult(confirmation)).resolves.toBe(confirmation);
  expect(readInvocation).not.toHaveBeenCalled();
});
