let csrfToken = "";
export function setCSRFToken(value: string) {
  csrfToken = value;
}
export interface PublicIssue {
  reason: string;
  field?: string;
  constraint?: string;
}

function publicCode(value: unknown): value is string {
  return typeof value === "string" && /^[a-z][a-z0-9_.-]*$/i.test(value);
}

export function readIssue(value: unknown): PublicIssue | undefined {
  if (
    !value ||
    typeof value !== "object" ||
    !("reason" in value) ||
    !publicCode(value.reason)
  )
    return undefined;
  return {
    reason: value.reason,
    field:
      "field" in value && typeof value.field === "string"
        ? value.field
        : undefined,
    constraint:
      "constraint" in value && typeof value.constraint === "string"
        ? value.constraint
        : undefined,
  };
}

export class ApiError extends Error {
  constructor(
    public readonly code: string,
    public readonly status: number,
    public readonly issue?: PublicIssue,
    public readonly reference?: string,
  ) {
    super(code);
  }

  static fromResult(
    result: { errorCode?: string; issue?: unknown; invocationId?: string },
    headers?: Headers,
  ) {
    return new ApiError(
      publicCode(result.errorCode) ? result.errorCode : "internal",
      400,
      readIssue(result.issue),
      result.invocationId || headers?.get("X-Request-ID") || undefined,
    );
  }
}
// Long-running calls keep a larger budget than interactive reads: a capability
// may carry an attachment, and an agent turn plans and calls tools before it
// answers. Exported so the policy is testable without waiting on a timer.
export function requestTimeout(url: string): number {
  const longRunning =
    url.startsWith("/api/capabilities/") ||
    url.startsWith("/api/assistant/chat") ||
    url.startsWith("/api/assistant/agent") ||
    url.startsWith("/api/ai/runs");
  return longRunning ? 180000 : 10000;
}
// No automatic mutation retries. The session stays in an HttpOnly cookie; only its CSRF nonce is held in memory.
export async function openResponse(
  url: string,
  options: RequestInit = {},
): Promise<Response> {
  const timeout = requestTimeout(url);
  const signal = options.signal
    ? AbortSignal.any([options.signal, AbortSignal.timeout(timeout)])
    : AbortSignal.timeout(timeout);
  const headers = new Headers(options.headers);
  const method = (options.method ?? "GET").toUpperCase();
  if (!["GET", "HEAD", "OPTIONS"].includes(method) && csrfToken)
    headers.set("X-CSRF-Token", csrfToken);
  if (
    csrfToken &&
    url.startsWith("/api/") &&
    !["/api/auth/me", "/api/auth/login"].includes(url)
  )
    headers.set("X-Horizon-Context", csrfToken);
  let response: Response;
  try {
    response = await fetch(url, {
      ...options,
      signal,
      headers,
      credentials: "same-origin",
    });
  } catch (cause) {
    if (
      signal.reason?.name === "TimeoutError" ||
      (cause instanceof DOMException && cause.name === "TimeoutError")
    )
      throw new ApiError("request_timeout", 0);
    if (!signal.aborted && cause instanceof TypeError)
      throw new ApiError("request_network_failure", 0);
    throw cause;
  }
  if (!response.ok) {
    if (
      response.status === 401 &&
      method === "POST" &&
      /^\/api\/auth\/(?:applications\/[^/]+\/)?login$/.test(url) &&
      response.headers.get("goa-error") === "mfa_required"
    ) {
      throw new ApiError("mfa_required", 401);
    }
    const codes: Record<number, string> = {
      400: "invalid",
      401: "unauthenticated",
      403: "forbidden",
      404: "not_found",
      409: "conflict",
      429: "rate_limited",
      503: "unavailable",
    };
    if (
      response.status === 401 &&
      (url.startsWith("/api/admin/") ||
        url.startsWith("/api/capabilities/") ||
        url.startsWith("/api/assistant/") ||
        url.startsWith("/api/ai/") ||
        [
          "/api/auth/identities",
          "/api/auth/identity",
          "/api/auth/invitation",
        ].includes(url.split("?", 1)[0]))
    )
      window.dispatchEvent(new Event("baseline:unauthenticated"));
    const body: unknown = response.headers.get("content-type")?.includes("json")
      ? await response.json().catch(() => undefined)
      : undefined;
    const problem =
      body && typeof body === "object" && "code" in body ? body : undefined;
    const code =
      publicCode(problem?.code) && problem.code !== "mfa_required"
        ? problem.code
        : (codes[response.status] ?? "internal");
    throw new ApiError(
      code,
      response.status,
      readIssue(problem && "issue" in problem ? problem.issue : undefined),
      response.headers.get("X-Request-ID") || undefined,
    );
  }
  return response;
}

export async function request<T>(
  url: string,
  options: RequestInit = {},
): Promise<T> {
  const response = await openResponse(url, options);
  const body = response.status === 204 ? "" : await response.text();
  const data: unknown = body.length === 0 ? undefined : JSON.parse(body);
  return { data, status: response.status, headers: response.headers } as T;
}
