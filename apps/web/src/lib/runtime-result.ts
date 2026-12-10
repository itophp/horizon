import {
  capabilityInvocation,
  getCapabilityInvocationUrl,
} from "@/api/generated/baseline";
import type { CapabilityResult } from "@/api/generated/models";
import { ApiError, readIssue, requestTimeout } from "@/api/client/request";

function pauseBeforeRead(signal: AbortSignal) {
  signal.throwIfAborted();
  return new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, 500);
    function abort() {
      clearTimeout(timer);
      reject(signal.reason);
    }
    signal.addEventListener("abort", abort, { once: true });
  });
}

export async function waitForRuntimeResult(
  accepted: CapabilityResult,
  signal?: AbortSignal,
): Promise<CapabilityResult> {
  if (accepted.status !== "executing") return accepted;

  const { invocationId } = accepted;
  const deadline = AbortSignal.timeout(
    requestTimeout(getCapabilityInvocationUrl(invocationId)),
  );
  const readSignal = signal ? AbortSignal.any([signal, deadline]) : deadline;
  try {
    while (true) {
      const response = await capabilityInvocation(invocationId, {
        signal: readSignal,
      });
      if (response.status !== 200)
        throw new ApiError("unavailable", response.status);
      const invocation = response.data;
      if (
        invocation.status === "requested" ||
        invocation.status === "executing"
      ) {
        await pauseBeforeRead(readSignal);
        continue;
      }
      const { result } = invocation;
      const stored = result && typeof result === "object" ? result : {};
      return {
        ...accepted,
        approvalId: invocation.approvalId,
        status: invocation.status,
        errorCode: invocation.errorCode,
        data: "data" in stored ? stored.data : undefined,
        issue: "issue" in stored ? readIssue(stored.issue) : undefined,
        eventIds:
          "eventIds" in stored && Array.isArray(stored.eventIds)
            ? stored.eventIds.filter((value) => typeof value === "string")
            : [],
      };
    }
  } catch (error) {
    if (signal?.aborted) throw error;
    if (deadline.aborted)
      throw new ApiError("request_timeout", 0, undefined, invocationId);
    if (error instanceof ApiError)
      throw new ApiError(error.code, error.status, error.issue, invocationId);
    throw error;
  }
}
