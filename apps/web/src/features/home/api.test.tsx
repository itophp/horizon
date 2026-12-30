import type { PropsWithChildren } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { AuthenticatedProfile } from "@/features/identity/auth";
import { runtimeRead, runtimeSave } from "@/lib/capabilities";
import { homeScope, requestHomeProposal, useSaveHome } from "./api";

const session: AuthenticatedProfile = {
  tenantId: "a",
  account: { id: 1, username: "test", status: "active", isAdmin: false },
  identityBindingId: "one",
  actingOrganizationId: 1,
  portal: "portal",
  permissions: [],
  authorizationVersion: "v1",
  csrfToken: "session-secret",
};
vi.mock("@/features/identity/auth", () => ({ useSession: () => session }));
vi.mock("@/lib/capabilities", () => ({
  runtimeRead: vi.fn(),
  runtimeSave: vi.fn(),
}));

it("isolates every home query by the effective principal without storing credentials", () => {
  const current = homeScope(session);
  expect(current).not.toContain(session.csrfToken);
  for (const change of [
    { tenantId: "b" },
    { account: { ...session.account, id: 2 } },
    { identityBindingId: "other" },
    { actingOrganizationId: 2 },
    { portal: "another" },
    { authorizationVersion: "v2" },
  ]) {
    expect(homeScope({ ...session, ...change })).not.toEqual(current);
  }
});

it("sends only the question and revision and rejects an incomplete suggestion", async () => {
  const { signal } = new AbortController();
  vi.mocked(runtimeRead).mockResolvedValueOnce({
    items: [{ key: "a", size: "full" }],
    clarification: "",
  });
  await expect(requestHomeProposal("Resize", "r1", signal)).rejects.toThrow();
  expect(runtimeRead).toHaveBeenCalledWith(
    "navigation.home.propose",
    { question: "Resize", revision: "r1" },
    signal,
    "1.0.0",
  );
  expect(runtimeSave).not.toHaveBeenCalled();
});

it("does not report a pending or incomplete write as saved", async () => {
  const client = new QueryClient();
  const { result } = renderHook(useSaveHome, {
    wrapper: ({ children }: PropsWithChildren) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const write = { revision: "r1", items: [], operationKey: "unique" };
  const base = {
    invocationId: "id",
    errorCode: "",
    traceId: "trace",
    eventIds: [],
    replayed: false,
  };
  vi.mocked(runtimeSave)
    .mockResolvedValueOnce({ ...base, status: "awaiting_approval" })
    .mockResolvedValueOnce({ ...base, status: "succeeded", data: {} });
  await expect(result.current.mutateAsync(write)).rejects.toMatchObject({
    code: "approval_required",
  });
  await expect(result.current.mutateAsync(write)).rejects.toThrow();
  expect(runtimeSave).toHaveBeenCalledTimes(2);
});
