import { z } from "zod";

const scalar = z.union([z.string(), z.number(), z.boolean()]);
const row = z.record(z.string(), scalar);
export type Row = z.infer<typeof row>;
export const profile = z.record(z.string(), z.union([scalar, z.array(row)]));
export type Profile = z.infer<typeof profile>;
export const formSchema = z.object({ profile });
export const ack = z.object({ id: z.string(), revision: z.number() });
export const accessResult = ack.extend({
  state: z.string(),
  issue: z.string(),
});
const file = z.object({
  id: z.number(),
  name: z.string(),
  size: z.number(),
  category: z.string(),
  verification: z.string(),
  uploadedAt: z.string(),
  verifiedAt: z.string().optional(),
});
export const group = z.object({
  key: z.string(),
  fields: z.array(z.string()),
  multiple: z.boolean().optional(),
});
export type Group = z.infer<typeof group>;
const approval = z.object({
  previewId: z.string().optional(),
  applicantId: z.number().optional(),
  version: z.number().optional(),
  externalNo: z.string(),
  businessStatus: z.string(),
  syncStatus: z.string(),
  reason: z.string(),
  instanceId: z.string(),
  submittedAt: z.string().optional(),
  nodes: z
    .array(
      z.object({ name: z.string().optional(), names: z.array(z.string()) }),
    )
    .optional(),
  values: row.optional(),
});
export const dossier = ack.extend({
  profile,
  approval,
  stage: z.string(),
  status: z.string(),
  department: z.string(),
  supervisor: z.string(),
  duplicate: z.boolean(),
  employee: z.object({
    id: z.number(),
    employeeNo: z.string(),
    actualDate: z.string(),
    state: z.string(),
    issue: z.string(),
    accountId: z.number(),
    username: z.string().optional(),
    activation: z.number(),
    externalDepartment: z.number(),
    preflight: z.string().optional(),
    accountStatus: z.string().optional(),
    roles: z.array(z.string()).optional(),
  }),
  documents: z.array(file),
  assignments: z.array(
    z.object({
      id: z.number(),
      label: z.string(),
      code: z.string(),
      main: z.boolean(),
    }),
  ),
  appointments: z.array(
    z.object({ arrivalDate: z.string(), reason: z.string() }),
  ),
  registration: z.object({
    groups: z.array(group),
    materials: z.array(z.string()),
    approvalFields: z.array(z.string()),
    arrivalFields: z.array(z.string()),
  }),
  issues: z.array(z.object({ field: z.string(), code: z.string() })),
  history: z.array(
    z.object({
      event: z.string(),
      at: z.string(),
      revision: z.number(),
      reason: z.string().optional(),
      actualDate: z.string().optional(),
      arrivalDate: z.string().optional(),
      state: z.string().optional(),
      issue: z.string().optional(),
      previousApproval: approval.optional(),
      actorName: z.string().optional(),
    }),
  ),
});
export type Dossier = z.infer<typeof dossier>;
export const provisionRecord = dossier.pick({
  id: true,
  revision: true,
  department: true,
  profile: true,
  employee: true,
});
export type ProvisionRecord = z.infer<typeof provisionRecord>;
export type DocumentRef = z.infer<typeof file>;
export const original = z.object({
  name: z.string(),
  mime: z.string(),
  content: z.string(),
});
const resumeContacts = z.record(z.string(), z.string());
export const prepared = z.union([
  z.object({
    pages: z.array(z.string().min(1)).min(1),
    contacts: resumeContacts,
  }),
  z.object({ lines: z.array(z.string()), contacts: resumeContacts }),
]);
export const suggestion = z.object({
  group: z.enum([
    "personal",
    "education",
    "experience",
    "projects",
    "certificates",
  ]),
  values: z.record(z.string(), z.string()),
  evidence: z.string(),
  page: z.number().int().positive().optional(),
  endPage: z.number().int().positive().optional(),
});
export const extraction = z.object({ items: z.array(suggestion) });
export const recognized = extraction.extend({ contacts: resumeContacts });
export type Suggestion = z.infer<typeof suggestion>;
export const assessment = z.object({
  summary: z.string(),
  reminders: z.array(z.string()),
});
export type Assessment = z.infer<typeof assessment>;

export function rowsOf(v: Profile[string]) {
  return Array.isArray(v) ? v : [];
}
export function textOf(v: Profile[string]) {
  return typeof v === "string" ? v : "";
}
export function isFilled(v: Profile[string]) {
  return typeof v === "string"
    ? v.trim() !== ""
    : Array.isArray(v)
      ? v.length > 0
      : v !== undefined;
}

// Suggestions stay in form state until HR saves. The same row may be
// proposed repeatedly after rescanning, so compare the supplied fields.
export function applySuggestions(
  current: Profile,
  items: Suggestion[],
): Profile {
  const next = { ...current };
  for (const { group, values } of items) {
    if (group === "personal") {
      for (const [key, value] of Object.entries(values)) {
        if (!isFilled(next[key])) next[key] = value;
      }
    } else {
      const existing = rowsOf(next[group]);
      if (
        !existing.some((item) =>
          Object.entries(values).every(([key, value]) => item[key] === value),
        )
      )
        next[group] = [...existing, values];
    }
  }
  return next;
}
