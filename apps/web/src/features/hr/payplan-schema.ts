import { z } from "zod";
import { ack } from "./contract";

export const bases = ["monthly", "daily", "hourly"] as const;
export const incentives = ["none", "included", "extra"] as const;
export const roundings = ["halfUp", "truncate"] as const;
export const kinds = ["allowance", "bonus", "deduction", "employer"] as const;
export const sources = ["profile", "attendance", "approved", "tax"] as const;
export const units = ["amount", "day", "hour", "count"] as const;
const sample = z.object({ rate: z.string(), quantity: z.string().optional() });
export const trialSchema = z.object({
  token: z.string(),
  sample: sample.extend({
    fullDays: z.string().optional(),
    lines: z.array(sample),
  }),
  base: z.string(),
  amounts: z.array(z.string()),
  gross: z.string(),
  deduction: z.string(),
  net: z.string(),
  employer: z.string(),
});
export type Trial = z.infer<typeof trialSchema>;
export const detail = ack.extend({
  payerId: z.number(),
  payer: z.string(),
  departmentId: z.number().optional(),
  jobId: z.number().optional(),
  name: z.string(),
  code: z.string(),
  version: z.number(),
  effectiveDate: z.string(),
  stage: z.enum(["pending", "approved", "rejected", "effective"]),
  basis: z.enum(bases),
  incentive: z.enum(incentives),
  rounding: z.enum(roundings),
  cost: z.string(),
  items: z.array(
    z.object({
      code: z.string(),
      name: z.string(),
      kind: z.enum(kinds),
      source: z.enum(sources),
      unit: z.enum(units),
      visible: z.boolean(),
    }),
  ),
  trial: trialSchema,
  own: z.boolean(),
  due: z.boolean(),
  latest: z.boolean(),
});
export type Plan = z.infer<typeof detail>;
export const source = z.union([detail, z.object({ total: z.number() })]);

const text = z.string().trim().min(1, "required").max(255);
const amount = z.string().regex(/^\d{1,13}(\.\d{1,2})?$/, "hrPayPlanSample");
export const draftSchema = z
  .object({
    code: text,
    name: text,
    payerId: z.number().positive(),
    departmentId: z.number(),
    jobId: z.number(),
    cost: text,
    effectiveDate: z.string().min(1, "required"),
    basis: text,
    incentive: text,
    rounding: text,
    rate: amount,
    quantity: amount,
    fullDays: z.string(),
    items: z.array(
      z.object({
        code: text,
        name: text,
        kind: text,
        source: text,
        unit: text,
        visible: z.boolean(),
        rate: amount,
        quantity: z.string(),
      }),
    ),
  })
  .superRefine((v, ctx) => {
    if (
      v.basis === "monthly" &&
      (!amount.safeParse(v.fullDays).success || Number(v.fullDays) === 0)
    ) {
      ctx.addIssue({
        code: "custom",
        path: ["fullDays"],
        message: "hrPayPlanSample",
      });
    }
    if (v.basis === "hourly" && !/^\d+$/.test(v.quantity))
      ctx.addIssue({
        code: "custom",
        path: ["quantity"],
        message: "hrPayPlanSample",
      });
    const codes = new Set<string>();
    v.items.forEach((item, i) => {
      if (codes.has(item.code))
        ctx.addIssue({
          code: "custom",
          path: ["items", i, "code"],
          message: "hrPayPlanItem",
        });
      codes.add(item.code);
      if (
        item.unit !== "amount" &&
        (!amount.safeParse(item.quantity).success ||
          (item.unit !== "day" && !/^\d+$/.test(item.quantity)))
      ) {
        ctx.addIssue({
          code: "custom",
          path: ["items", i, "quantity"],
          message: "hrPayPlanSample",
        });
      }
    });
  });
export type Draft = z.infer<typeof draftSchema>;

export function makeDefinition(v: Draft, baseVersion: number) {
  const { rate, quantity, fullDays, departmentId, jobId, items, ...rest } = v;
  return {
    ...rest,
    baseVersion,
    ...(departmentId ? { departmentId } : {}),
    ...(jobId ? { jobId } : {}),
    items: items.map(({ name, code, source, kind, unit, visible }) => ({
      name,
      code,
      source,
      kind,
      unit,
      visible,
    })),
    sample: {
      rate,
      quantity,
      ...(rest.basis === "monthly" ? { fullDays } : {}),
      lines: items.map((line) =>
        line.unit === "amount"
          ? { rate: line.rate }
          : { rate: line.rate, quantity: line.quantity },
      ),
    },
  };
}

export function defaults(plan?: Plan): Draft {
  const sample = plan?.trial.sample;
  return {
    payerId: plan?.payerId ?? 0,
    departmentId: plan?.departmentId ?? 0,
    jobId: plan?.jobId ?? 0,
    code: plan?.code ?? "",
    name: plan?.name ?? "",
    cost: plan?.cost ?? "",
    basis: plan?.basis ?? "",
    incentive: plan?.incentive ?? "",
    rounding: plan?.rounding ?? "",
    effectiveDate: "",
    rate: sample?.rate ?? "",
    quantity: sample?.quantity ?? "",
    fullDays: sample?.fullDays ?? "",
    items:
      plan?.items.map((item, i) => ({
        ...item,
        rate: sample?.lines[i]?.rate ?? "",
        quantity: sample?.lines[i]?.quantity ?? "",
      })) ?? [],
  };
}
