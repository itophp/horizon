import {
  capabilityApprovals,
  capabilityDecide,
} from "@/api/generated/baseline";
import type {
  IdentityExternalIdentityLinkInput,
  IdentityExternalIdentityLinkOutput,
} from "@/api/generated/capability-identity";
import { ApiError } from "@/api/client/request";

// Redirects leave the application. Only carry the non-authoritative pending
// card number across the redirect, never the password, provider code or proof.
const pendingLink = "horizon:external-link-approval";

export function rememberLinkApproval(id?: number) {
  if (id !== undefined) sessionStorage.setItem(pendingLink, String(id));
  else sessionStorage.removeItem(pendingLink);
}

export function takeLinkApproval() {
  const value = sessionStorage.getItem(pendingLink);
  if (value === null) return undefined;
  sessionStorage.removeItem(pendingLink);
  return Number(value);
}

export async function decideLinkApproval(
  id: number,
  input: IdentityExternalIdentityLinkInput,
) {
  const pending = await capabilityApprovals();
  if (pending.status !== 200) throw new ApiError("unavailable", pending.status);
  const card = pending.data.find((item) => item.id === id);
  if (
    !card?.mine ||
    card.status !== "pending" ||
    card.capability !== "identity.externalIdentity.link" ||
    !card.secureFields?.includes("proof") ||
    !card.secureFields.includes("password")
  ) {
    throw new ApiError("forbidden", 403);
  }
  const response = await capabilityDecide(id, {
    approve: true,
    note: "",
    secureInput: input,
  });
  if (response.status !== 200)
    throw new ApiError("unavailable", response.status);
  if (response.data.status !== "succeeded")
    throw ApiError.fromResult(response.data);
  return { data: response.data.data as IdentityExternalIdentityLinkOutput };
}
