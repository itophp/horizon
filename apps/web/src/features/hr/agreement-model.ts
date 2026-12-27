import { z } from "zod";
import { ack } from "./contract";
import { employee } from "./lifecycle-contract";

export const agreementEmployee = ack.extend({
  name: z.string(),
  status: z.enum(["active", "regular", "probation", "departed"]),
  employer: z.string().optional(),
});
export type AgreementEmployee = z.infer<typeof agreementEmployee>;
const kinds = ["sign", "renew", "amend", "terminate"] as const;
const signedStates = [
  "active",
  "upcoming",
  "expired",
  "terminated",
  "history",
] as const;
const pendingStates = [
  "draft",
  "preview",
  "approval",
  "ready",
  "failed",
  "returned",
  "unknown",
  "unverified",
  "cancelled",
] as const;
const version = z.object({
  id: z.string(),
  previousId: z.string(),
  kind: z.enum(kinds),
  status: z.enum([...signedStates, ...pendingStates]),
  agreementNo: z.string(),
  employer: z.string(),
  category: z.string(),
  startDate: z.string(),
  endDate: z.string(),
  effectiveDate: z.string(),
  signedDate: z.string(),
  terminatedOn: z.string(),
  documents: z.array(z.object({ id: z.number(), name: z.string() })),
});
const internal = version.extend({
  revision: z.number(),
  note: z.string(),
  stale: z.boolean(),
  recoverable: z.boolean(),
  approval: employee.shape.changes.element.shape.approval,
});
export type Agreement = z.infer<typeof internal>;
export type Version = z.infer<typeof version>;
export const versions = z.object({
  items: z.array(internal),
  today: z.string(),
});
export const personalVersions = z.object({
  items: z.array(version.extend({ status: z.enum(signedStates) })),
  today: z.string(),
});
export type AgreementDecision =
  | { event: "request"; kind: "sign" }
  | { event: "request"; kind: "renew" | "amend" | "terminate"; row: Agreement }
  | { event: "preview" | "submit" | "apply" | "cancel"; row: Agreement }
  | { event: "template" };
