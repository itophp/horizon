import type {
  RuntimeListFilterField,
  RuntimeListFilter,
} from "@/api/generated/runtime";

export type ListFilter = RuntimeListFilter & {
  value: string | number | boolean;
};
export interface ListQueryModel {
  fields: RuntimeListFilterField[];
  filters: ListFilter[];
  invalid?: boolean;
  apply: (filters: ListFilter[]) => boolean;
}

export const conditionLabels: Record<string, string> = {
  eq: "filters.conditions.eq",
  ne: "filters.conditions.ne",
  gt: "filters.conditions.gt",
  gte: "filters.conditions.gte",
  lt: "filters.conditions.lt",
  lte: "filters.conditions.lte",
  contains: "filters.conditions.contains",
  notContains: "filters.conditions.notContains",
};

export function initialRule(field: RuntimeListFilterField): ListFilter {
  const value = field.defaultValue;
  return {
    key: field.key,
    condition: field.defaultCondition,
    value:
      typeof value === "boolean" ||
      typeof value === "number" ||
      typeof value === "string"
        ? value
        : "",
  };
}

export function typedValue(field: RuntimeListFilterField, text: string) {
  if (!text.trim()) return "";
  if (field.valueType === "boolean") return text === "true";
  if (field.valueType === "number") return Number(text);
  return text.trim();
}

export function filterValue(
  field: RuntimeListFilterField,
  rule: ListFilter,
): ListFilter {
  return { ...rule, value: typedValue(field, String(rule.value)) };
}

function validValue(field: RuntimeListFilterField, value: unknown): boolean {
  switch (field.valueType) {
    case "boolean":
      return typeof value === "boolean";
    case "number":
      return typeof value === "number" && Number.isFinite(value);
    case "enum":
      return Boolean(field.options?.some((option) => option.value === value));
    default:
      return typeof value === "string" && value.trim().length > 0;
  }
}

export function isConfiguredFilter(
  fields: RuntimeListFilterField[],
  value: unknown,
): value is ListFilter {
  if (!value || typeof value !== "object" || Array.isArray(value)) return false;
  const candidate = value as Partial<RuntimeListFilter>;
  const field = fields.find(({ key }) => key === candidate.key);
  return Boolean(
    field &&
    typeof candidate.condition === "string" &&
    field.conditions.includes(candidate.condition) &&
    Object.keys(value).length === 3 &&
    validValue(field, candidate.value),
  );
}

export function applyListQuery(state: ListQueryModel, filters: ListFilter[]) {
  return (
    filters.every((filter) => isConfiguredFilter(state.fields, filter)) &&
    state.apply(filters)
  );
}
