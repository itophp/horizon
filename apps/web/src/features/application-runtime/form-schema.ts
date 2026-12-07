import { z } from "zod";
import type { RuntimeFieldV2 } from "@/api/generated/runtime";
import type { PublicIssue } from "@/api/client/request";
import { i18n } from "@/i18n";
import { evaluate, type Scope } from "./expression";
import type { RecordData } from "./components";

function fieldIssue(
  f: RuntimeFieldV2,
  value: unknown,
  path: string,
  scope: Scope,
): PublicIssue | undefined {
  const issue = (
    reason: string,
    constraint?: string | number,
    field = path,
  ): PublicIssue => ({
    reason,
    field,
    constraint: constraint === undefined ? undefined : String(constraint),
  });
  const absent = value === undefined || value === null || value === "";
  if (f.required && absent) return issue("required");
  if (
    !f.multiple &&
    (f.type === "integer" || f.type === "number" || f.type === "reference")
  ) {
    if (absent) return;
    if (
      typeof value !== "number" ||
      !Number.isFinite(value) ||
      (f.type !== "number" && !Number.isInteger(value))
    )
      return issue("type", f.type === "number" ? "number" : "integer");
    if (f.required && f.type === "reference" && value <= 0)
      return issue("minimum", 1);
    if (f.minimum !== undefined && value < f.minimum)
      return issue("minimum", f.minimum);
    if (f.maximum !== undefined && value > f.maximum)
      return issue("maximum", f.maximum);
    return;
  }
  if (!f.multiple && f.type === "boolean")
    return typeof value === "boolean" ? undefined : issue("type", "boolean");
  if (f.type === "array" || f.multiple) {
    if (!Array.isArray(value)) return issue("type", "array");
    const max =
      f.maxItems || (f.component === "permission-matrix" ? undefined : 100);
    const min = Math.max(f.minItems || 0, f.multiple && f.required ? 1 : 0);
    if (max !== undefined && value.length > max) return issue("maxItems", max);
    if (value.length < min) return issue("minItems", min);
    for (const [index, item] of value.entries()) {
      const itemPath = `${path}[${index}]`;
      if (f.multiple && f.enum.length && !f.enum.includes(item))
        return issue("enum", f.enum.join(", "), itemPath);
      if (f.multiple && f.type === "reference") {
        if (!Number.isSafeInteger(item))
          return issue("type", "safe integer", itemPath);
        if (item <= 0) return issue("minimum", 1, itemPath);
      }
      if (f.children?.length) {
        if (typeof item !== "object" || item === null || Array.isArray(item))
          return issue("type", "object", itemPath);
        for (const child of f.children) {
          const failure = validateField(
            child,
            item,
            `${itemPath}.${child.name}`,
            scope,
          );
          if (failure) return failure;
        }
      }
    }
    return;
  }
  if (typeof value !== "string") return issue("type", "string");
  if (f.minLength && [...value].length < f.minLength)
    return issue("minLength", f.minLength);
  if (f.maxLength && [...value].length > f.maxLength)
    return issue("maxLength", f.maxLength);
  if (f.enum.length && !f.enum.includes(value))
    return issue("enum", f.enum.join(", "));
  if (!value) return;
  switch (f.type) {
    case "money":
      if (!/^-?(?:0|[1-9]\d*)(?:\.\d+)?$/.test(value))
        return issue("format", "decimal");
      break;
    case "time":
      if (!/^(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d)?$/.test(value))
        return issue("format", "HH:mm / HH:mm:ss");
      break;
    case "datetime":
      if (
        !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(value) ||
        Number.isNaN(Date.parse(value))
      )
        return issue("format", "YYYY-MM-DDTHH:mm");
      break;
    case "date":
      if (
        !/^\d{4}-\d{2}-\d{2}$/.test(value) ||
        Number.isNaN(Date.parse(value)) ||
        new Date(value + "T00:00:00Z").toISOString().slice(0, 10) !== value
      )
        return issue("format", "YYYY-MM-DD");
  }
}

function validateField(
  field: RuntimeFieldV2,
  values: Record<string, unknown>,
  path: string,
  scope: Scope,
) {
  if (
    field.hidden ||
    field.readOnly ||
    !evaluate(field.visibleWhen, { ...scope, form: values as RecordData })
  )
    return;
  return fieldIssue(field, values[field.name], path, scope);
}

export function formSchema(fields: RuntimeFieldV2[], scope: Scope) {
  return z.record(z.string(), z.unknown()).superRefine((values, refinement) => {
    for (const field of fields) {
      const issue = validateField(field, values, field.name, scope);
      if (issue)
        refinement.addIssue({
          code: "custom",
          path: [field.name],
          message: i18n.t(`admin:errors.issue.${issue.reason}`, {
            field: issue.field,
            constraint: issue.constraint,
          }),
          params: { issue },
        });
    }
  });
}
