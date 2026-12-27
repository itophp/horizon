import { z } from "zod";
import { ack } from "./contract";
import { bases, incentives } from "./payplan-schema";

const snapshot = z.object({
  standard: z.string(),
  target: z.string().optional(),
  delta: z.string().optional(),
  previousId: z.number(),
  fixed: z.array(
    z.object({ code: z.string(), name: z.string(), amount: z.string() }),
  ),
  reason: z.string(),
  job: z.string(),
});
export type Snapshot = z.infer<typeof snapshot>;
export const position = z.object({
  payType: z.enum(["pending", "monthly", "hourly"]),
  payTypeId: z.number(),
  departmentId: z.number(),
  jobId: z.number().optional(),
  job: z.string(),
  previousId: z.number(),
  previous: snapshot.optional(),
  basis: z.enum(bases).optional(),
});
export const option = z.object({
  id: z.number(),
  label: z.string(),
  code: z.string(),
  version: z.number(),
  basis: z.enum(bases),
  incentive: z.enum(incentives),
  items: z.array(
    z.object({ name: z.string(), code: z.string(), source: z.string() }),
  ),
});
const record = ack.extend({
  day: z.iso.date(),
  kind: z.enum(["initial", "adjust", "keep"]),
  stage: z.enum(["pending", "approved", "effective", "rejected"]),
  source: z.string(),
  own: z.boolean(),
  plan: z.string(),
  planVersion: z.number(),
  basis: z.enum(bases),
  incentive: z.enum(incentives),
  author: z.string().optional(),
  reviewer: z.string().optional(),
  operator: z.string().optional(),
  priorReview: z
    .object({ name: z.string(), at: z.string(), note: z.string().optional() })
    .optional(),
  note: z.string().optional(),
  snapshot,
});
export const profile = z.object({
  id: z.string(),
  name: z.string(),
  employeeNo: z.string(),
  payer: z.string(),
  payerId: z.number(),
  since: z.iso.date(),
  until: z.string(),
  today: z.iso.date(),
  tasks: z.array(
    z.object({
      source: z.string(),
      day: z.iso.date(),
      kind: z.enum(["arrival", "payer", "transfer", "regularization"]),
    }),
  ),
  history: z.array(record),
});
export type Profile = z.infer<typeof profile>;
export type SalaryRecord = z.infer<typeof record>;
export type Check = Profile["tasks"][number];
export type SalaryPlan = z.infer<typeof option>;
export type Position = z.infer<typeof position>;
