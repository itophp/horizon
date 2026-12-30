import { z } from "zod";
import { ack } from "./contract";

export const profileFields = ["mobile", "email", "address"] as const;
export const contactFields = ["name", "relation", "phone", "priority"] as const;

const contact = z.object({
  name: z.string().trim(),
  relation: z.string().trim(),
  phone: z.string().trim(),
  priority: z.string().trim().optional(),
});

export const profile = z.object({
  mobile: z.string().trim(),
  email: z.string().trim(),
  address: z.string().trim(),
  contacts: z.array(contact),
});

export type Profile = z.infer<typeof profile>;
const request = ack.extend({
  kind: z.enum(["profile", "certificate", "departure"]),
  status: z.enum(["pending", "approved", "rejected", "forwarded"]),
  employeeId: z.string(),
  name: z.string(),
  employeeNo: z.string(),
  job: z.string(),
  department: z.string(),
  createdAt: z.string(),
  reviewedAt: z.string().optional(),
  before: profile.optional(),
  profile: profile.optional(),
  reason: z.string().optional(),
  effectiveDate: z.string().optional(),
  lastWorkingDay: z.string().optional(),
  note: z.string().optional(),
  certificate: z.string().optional(),
  changeStatus: z.string().optional(),
  changeStale: z.boolean().optional(),
  stale: z.boolean().optional(),
});

export type ServiceRequest = z.infer<typeof request>;
export type RequestKind = ServiceRequest["kind"];
export const serviceDesk = z.object({ items: z.array(request) });

const employee = ack.extend({
  name: z.string(),
  status: z.enum(["active", "probation", "regular", "departed"]),
});

// A linked account can request changes only for its own projected employee.
// No applicant identities, assignment details or HR notes enter the form.
export const selfService = z.discriminatedUnion("linked", [
  z.object({ linked: z.literal(false) }),
  serviceDesk.extend({ linked: z.literal(true), employee, profile }),
]);

export type LinkedEmployee = Extract<
  z.infer<typeof selfService>,
  { linked: true }
>;
