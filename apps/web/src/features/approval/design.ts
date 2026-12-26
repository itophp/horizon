import { iconNames, type IconName } from "lucide-react/dynamic";
import { z } from "zod";

export const simpleTypes = [
  "text",
  "textarea",
  "number",
  "money",
  "formula",
  "date",
  "datetime",
  "duration",
  "single",
  "multi",
  "member",
  "department",
  "location",
  "file",
  "image",
  "related",
  "tips",
  "phone",
  "bank",
  "vacation",
  "business_trip",
  "out",
  "overtime",
  "punch",
  "shift",
] as const;
export const managers = [
  "direct_supervisor",
  "department_manager",
  "parent_department_manager",
] as const;
export const modes = ["single", "any", "all"] as const;
export const extendedSelectors = [
  "multi_account",
  "supervisor_chain",
  "manager_chain",
] as const;
export const groupModes = ["any", "all", "sequential"] as const;
export const choiceModes = ["any", "all"] as const;
const library = new Map<string, IconName>(
  iconNames.map((name) => [name, name]),
);
export function templateIconName(value: string) {
  // Only these historical keys displayed a glyph different from their Lucide name.
  switch (value) {
    case "clipboard":
      return "clipboard-check";
    case "calendar":
      return "calendar-days";
    case "briefcase":
      return "briefcase-business";
    case "file":
      return "file-text";
    default:
      return library.get(value.replace(/^lucide:/, ""));
  }
}
const predicate = z.object({
  source: z.enum(["field", "applicant", "department", "organization"]),
  field: z.string().optional(),
  op: z.string(),
  values: z.array(z.string()).optional(),
  ids: z.array(z.number()).optional(),
});
const match = z.enum(["any", "all"]);
const rule = z.object({
  match,
  groups: z.array(z.object({ match, conditions: z.array(predicate) })),
});
export type Rule = z.infer<typeof rule>;
export type Predicate = z.infer<typeof predicate>;
const simpleField = z.object({
  requiredWhen: rule.optional(),
  requiredHint: z.string().optional(),
  calcRole: z.enum(["quantity", "unitPrice"]).optional(),
  hint: z.string().optional(),
  print: z.boolean().optional(),
  options: z.array(z.object({ key: z.string(), label: z.string() })).optional(),
  multiple: z.boolean().optional(),
  unit: z.enum(["day", "hour"]).optional(),
  expression: z.string().optional(),
  distance: z.number().optional(),
  workdays: z.boolean().optional(),
  perDaySeconds: z.number().optional(),
  linkTitle: z.string().optional(),
  linkURL: z.string().optional(),
  key: z.string(),
  label: z.string(),
  required: z.boolean(),
  type: z.enum(simpleTypes),
});
const field = z.union([
  simpleField,
  simpleField.extend({
    type: z.literal("table"),
    children: z.array(simpleField),
  }),
]);
const account = z.object({
  selector: z.literal("account"),
  accountId: z.number(),
});
const node = z.intersection(
  z.object({
    nodeId: z.string().optional(),
    name: z.string().optional(),
    condition: rule.optional(),
  }),
  z.union([
    z.object({
      selector: z.enum(extendedSelectors),
      mode: z.enum([...modes, "sequential"]),
      members: z.array(account).optional(),
      levels: z.number().int().optional(),
    }),
    z.object({ selector: z.enum(managers), mode: z.literal("single") }),
    z.object({
      selector: z.literal("applicant_choice"),
      mode: z.enum(choiceModes),
    }),
    account.extend({ mode: z.literal("single") }),
    z.object({
      selector: z.literal("iam_role"),
      mode: z.enum(modes),
      roleId: z.number(),
      scope: z.literal("applicant_organization"),
    }),
  ]),
);
const branch = z.object({
  name: z.string().optional(),
  condition: rule.optional(),
  id: z.string(),
  when: z.object({ organizationId: z.number(), departmentId: z.number() }),
  nodes: z.array(node),
  cc: z.array(account),
});
export const designSchema = z.object({
  templateCode: z.string(),
  title: z.string(),
  groupName: z.string().trim().optional(),
  icon: z
    .string()
    .refine((value) => !!templateIconName(value))
    .optional(),
  summaryFields: z.array(z.string()).optional(),
  organizationIds: z.array(z.number()),
  fields: z.array(field),
  branches: z.array(branch),
});
export type Design = z.infer<typeof designSchema>;

export function publicationIssues(design: Design) {
  const issues: string[] = [];
  if (!design.title.trim()) issues.push("approvalTitleRequired");
  if (!design.templateCode.trim()) issues.push("approvalCodeRequired");
  if (!design.organizationIds.length)
    issues.push("approvalOrganizationRequired");
  if (!design.fields.length) issues.push("approvalFieldsRequired");
  if (!design.branches.length) issues.push("approvalBranchesRequired");
  if (
    design.branches.some((branch) =>
      branch.nodes.some(
        (node) =>
          node.selector === "supervisor_chain" &&
          (!node.levels || node.levels < 1),
      ),
    )
  )
    issues.push("supervisorLevels");
  return issues;
}

export type Field = Design["fields"][number];
export type Branch = Design["branches"][number];
export type Node = Branch["nodes"][number];

export function blankDesign(): Design {
  return {
    templateCode: "",
    title: "",
    organizationIds: [],
    fields: [],
    branches: [],
  };
}

export function newNode(selector: Node["selector"]): Node {
  if (selector === "iam_role")
    return {
      selector,
      roleId: 0,
      scope: "applicant_organization",
      mode: "single",
    };
  if (selector === "account") return { selector, accountId: 0, mode: "single" };
  if (selector === "applicant_choice") return { selector, mode: "any" };
  if (selector === "multi_account")
    return { selector, mode: "any", members: [] };
  if (selector === "supervisor_chain" || selector === "manager_chain")
    return { selector, mode: "sequential", levels: 2 };
  return { selector, mode: "single" } as Node;
}

export function replaceAt<T>(rows: T[], index: number, item: T) {
  return rows.map((row, i) => (i === index ? item : row));
}
