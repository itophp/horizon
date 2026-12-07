import { ApiError } from "@/api/client/request";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { validateInput } from "../expression";

import {
  isConfiguredFilter,
  type ListFilter,
} from "@/components/shared/list-query/model";
export type { ListFilter } from "@/components/shared/list-query/model";

export type ListFilterState = {
  fields: RuntimeListFilterField[];
  filters: ListFilter[];
  param: string;
  invalid: boolean;
  error?: ApiError;
  inputSchema: string;
  resetParams: string[];
};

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
      throw new ApiError("filter_query_too_long", 400);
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
      throw new ApiError("filter_configuration_invalid", 400);
    validateListFilters(inputSchema, candidate);
    state.filters = candidate;
  } catch (cause) {
    state.error =
      cause instanceof ApiError
        ? cause
        : new ApiError("filter_json_invalid", 400);
    state.invalid = true;
  }
  return state;
}
