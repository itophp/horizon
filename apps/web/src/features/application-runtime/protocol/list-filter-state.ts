import type {
  RuntimeListFilter,
  RuntimeListFilterField,
} from "@/api/generated/runtime";
import { validateInput } from "../expression";

export type ListFilter = RuntimeListFilter & {
  value: string | number | boolean;
};

export type ListFilterState = {
  fields: RuntimeListFilterField[];
  filters: ListFilter[];
  param: string;
  invalid: boolean;
  inputSchema: string;
  resetParams: string[];
};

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

export function validateListFilters(
  inputSchema: string,
  filters: ListFilter[],
): void {
  const schema = JSON.parse(inputSchema) as {
    properties?: { filters?: unknown };
  };
  validateInput(filters, JSON.stringify(schema.properties?.filters) ?? "{}");
}

export function resolveListFilters(
  fields: RuntimeListFilterField[],
  inputSchema: string,
  param: string,
  query: Record<string, unknown>,
): ListFilterState {
  const raw = query[param];
  const state: ListFilterState = {
    fields,
    filters: [],
    param,
    invalid: false,
    inputSchema,
    resetParams: [],
  };
  try {
    if (typeof raw === "string" && raw.length > 24000)
      throw new Error("invalid");
    const candidate: unknown =
      raw === undefined
        ? fields.flatMap((field) => {
            const legacy = field.legacyQuery
              ? query[field.legacyQuery]
              : undefined;
            const fromLegacy = legacy !== undefined && legacy !== "";
            let value = fromLegacy ? legacy : field.defaultValue;
            if (typeof legacy === "string" && legacy.trim() !== "") {
              if (field.valueType === "number") value = Number(legacy);
              if (
                field.valueType === "boolean" &&
                (legacy === "true" || legacy === "false")
              )
                value = legacy === "true";
            }
            const condition = fromLegacy
              ? (field.legacyCondition ??
                (field.valueType === "string" &&
                field.conditions.includes("contains")
                  ? "contains"
                  : "eq"))
              : field.defaultCondition;
            return value === undefined
              ? []
              : [{ key: field.key, condition, value }];
          })
        : typeof raw === "string"
          ? JSON.parse(raw)
          : raw;
    if (
      !Array.isArray(candidate) ||
      !candidate.every((filter) => isConfiguredFilter(fields, filter))
    )
      throw new Error("invalid");
    validateListFilters(inputSchema, candidate);
    state.filters = candidate;
  } catch {
    state.invalid = true;
  }
  return state;
}
