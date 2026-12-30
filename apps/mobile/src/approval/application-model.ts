import { z } from "zod";
import { choicesSchema } from "@/features/approval/approver-choices";
import { designSchema, type Field } from "@/features/approval/design";
import { rowsOf, type Values } from "@/features/approval/application-fields";
import { stepMeta } from "@/features/approval/step-display";

// Keep the Runtime transport checks at the mobile form boundary. The shared
// field and choice schemas own published field types and participant IDs.
const template = z.object({
  id: z.number(),
  templateCode: z.string(),
  title: z.string(),
  version: z.number(),
  fields: designSchema.shape.fields,
  hasApproverChoices: z.boolean().optional(),
  needsAccountLink: z.boolean().optional(),
  defaultDepartmentId: z.number().optional(),
  departments: z.array(
    z.object({
      id: z.number(),
      label: z.string(),
      code: z.string().optional(),
      parentId: z.number().optional(),
      vacations: z
        .array(z.object({ key: z.string(), label: z.string() }))
        .optional(),
    }),
  ),
  drafts: z
    .array(z.object({ draftId: z.string(), revision: z.number() }))
    .optional(),
});
export const available = z.object({
  items: z.array(template),
  noAssignments: z.boolean().optional(),
});
export type Template = z.infer<typeof template>;
export function initialDepartment(current?: Template, saved?: number) {
  if (!current) return;
  const { departments, defaultDepartmentId } = current;
  return (
    departments.find((d) => d.id === saved)?.id ??
    (departments.length === 1
      ? departments[0].id
      : departments.find((d) => d.id === defaultDepartmentId)?.id)
  );
}
export const form = z.object({
  values: z.record(z.string(), z.unknown()),
  approverChoices: choicesSchema,
  additionalCcAccountIds: z.array(z.number()),
});
export const record = z.object({ draftId: z.string(), revision: z.number() });
export const inputDraft = record.extend({
  templateCode: z.string(),
  version: z.number(),
  values: form.shape.values,
  departmentId: z.number().optional(),
  approverChoices: choicesSchema.optional(),
  additionalCcAccountIds: form.shape.additionalCcAccountIds.optional(),
});
export const checkedRoute = z.object({
  previewId: z.string(),
  draftId: z.string(),
  expectedRevision: z.number(),
  departmentId: z.number(),
  branchName: z.string().optional(),
  requiredKeys: z.array(z.string()).optional(),
  materials: z
    .array(z.object({ label: z.string(), name: z.string() }))
    .optional(),
  nodes: z.array(
    stepMeta.extend({ mode: z.string(), names: z.array(z.string()) }),
  ),
  ccNames: z.array(z.string()),
  total: z.string(),
});
export const receipt = z
  .object({
    instanceId: z.string(),
    submissionStatus: z.enum([
      "accepted",
      "failed",
      "unknown",
      "queued",
      "sending",
    ]),
    externalNo: z.string().optional(),
    reasonCode: z.string().optional(),
  })
  .refine((r) => r.submissionStatus !== "accepted" || !!r.externalNo);
export const suggestion = z.object({
  templateCode: z.string(),
  version: z.number(),
  values: form.shape.values,
  unresolved: z.array(z.string()).optional(),
});

// Mirror required inputs only. Structured values and computed fields are
// validated by their owning capability, including server-side formulae.
function blank(value: unknown) {
  return (
    value == null ||
    (typeof value === "string" && !value.trim()) ||
    (Array.isArray(value) && !value.length)
  );
}
export function missingValue(
  fields: Field[],
  values: Values,
): string | undefined {
  for (const field of fields) {
    if (field.type === "formula" || field.type === "tips") continue;
    const value = values[field.key];
    if (field.required && blank(value)) return "values." + field.key;
    if (field.type !== "table") continue;
    for (const [index, row] of rowsOf(value).entries()) {
      const child = missingValue(field.children, row);
      if (child)
        return `values.${field.key}[${index}].${child.slice("values.".length)}`;
    }
  }
}

export function locateField(fields: Field[], path?: string) {
  if (!path?.startsWith("values.")) return;
  const key = path.slice("values.".length);
  const index = fields.findIndex(
    (field) =>
      key === field.key ||
      key.startsWith(field.key + "[") ||
      key.startsWith(field.key + "."),
  );
  if (index === -1) return;
  const field = fields[index];
  const cell = key.slice(field.key.length).match(/^\[(\d+)\]\.(.+)$/);
  if (field.type === "table" && cell) {
    const column = field.children.findIndex((f) => f.key === cell[2]);
    if (column >= 0)
      return {
        index,
        row: Number(cell[1]),
        column,
        label: field.children[column].label,
      };
  }
  return { index, label: field.label };
}
