import { z } from "zod";
import { ack } from "./contract";

export const settlementStage = z.enum([
  "draft",
  "pending",
  "returned",
  "approved",
  "stale",
]);
export const wecomStatus = z.object({
  target: z.string(),
  member: z.string(),
  company: z.string(),
  state: z.enum([
    "pending",
    "sending",
    "unknown",
    "failed",
    "removed",
    "verified",
    "notApplicable",
  ]),
  issue: z.enum([
    "",
    "unlinked",
    "configuration",
    "changed",
    "rejected",
    "creator",
    "notFound",
    "uncertain",
    "permission",
    "mailbox",
    "unavailable",
  ]),
  code: z.number(),
  at: z.string(),
});
export const lineKinds = ["earning", "deduction", "expense", "loan"] as const;
export const adjustmentKinds = ["supplement", "reversal"] as const;
const text = z.string().trim();
export const settlementDraft = z.object({
  start: text,
  cutoff: text,
  differenceReason: text,
  attendance: text,
  days: text,
  minutes: text,
  fullDays: text,
  note: text,
  lines: z.array(
    z.object({
      kind: z.enum(lineKinds),
      name: text,
      period: text,
      quantity: text,
      unitPrice: text,
      amount: text,
      source: text,
    }),
  ),
});
const log = z.object({ actor: text, at: text });
const voucher = log.extend({ day: text, amount: text, reference: text });
export const settlement = ack.extend({
  ...settlementDraft.shape,
  stage: settlementStage,
  own: z.boolean(),
  canEdit: z.boolean(),
  canPay: z.boolean(),
  basis: text,
  trial: text,
  reviewNote: text,
  gross: text,
  deduction: text,
  net: text,
  paid: text,
  due: text,
  payments: z.array(voucher),
  adjustments: z.array(
    voucher.extend({ kind: z.enum(adjustmentKinds), note: text }),
  ),
  history: z.array(
    log.extend({
      action: z.enum(["draft", "submit", "approve", "return", "pay", "adjust"]),
      note: text,
    }),
  ),
  salaries: z.array(
    z.object({
      payer: text,
      day: text,
      basis: z.enum(["monthly", "daily", "hourly"]),
      standard: text,
      plan: text,
    }),
  ),
});
export type Settlement = z.infer<typeof settlement>;
