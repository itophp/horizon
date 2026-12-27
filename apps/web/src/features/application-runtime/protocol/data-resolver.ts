import { ownsList } from "./component-behavior";
import { ApiError } from "@/api/client/request";
import { hashKey, useQueries, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import {
  isTransientQueryError,
  pollingInterval,
  readQueryData,
} from "@/lib/query-state";
import { readSystemData } from "./system-data";
import { runtimeRead } from "@/lib/capabilities";
import { evaluate, validateInput, pathValue } from "../expression";
import { useWorkspaceActive } from "../workspace";
import { resolveListFilters, type ListFilterState } from "./list-filter-state";
import type {
  ApplicationV3,
  ComponentSpec,
  DataSpec,
  Expression,
  Mapping,
  PageV3,
  ProtocolNode,
  ProtocolProvider,
} from "./types";

export type DataMap = Record<string, unknown>;
export type ProviderMap = Map<string, ProtocolProvider>;
export type ProtocolScope = Record<string, unknown>;

export interface DataOccurrence {
  key: string;
  path: string;
  spec: DataSpec;
  list?: boolean;
}

export type BindingState = {
  pending: boolean;
  providerInput?: Record<string, unknown>;
  matchesLocalData?: (data: DataMap) => boolean;
  listFilter?: ListFilterState;
  error: unknown;
  refetch: () => void;
};
export interface ProtocolDataState {
  bindings: Record<string, BindingState>;
  values: Record<string, unknown>;
  pending: boolean;
  error: unknown;
  refreshError?: unknown;
  retryFailed: () => Promise<void>;
  refetch: () => Promise<void>;
}

const unsafeKeys = new Set(["__proto__", "prototype", "constructor"]);

// Tables can also read related names from sibling bindings. Keep those
// requests local to their consumers, including membership picker tables.
export function tableReferences(component: ComponentSpec): string[] {
  const paths =
    component.kind === "search-picker-panel"
      ? [component.props.existingPath]
      : component.kind === "table-panel"
        ? Object.values(component.props.references ?? {})
        : [];
  return paths.flatMap((path) =>
    typeof path === "string" && path ? [path.split(".")[0]] : [],
  );
}

export function collectDataSpecs(
  node: ProtocolNode | undefined,
  parentPath = "",
  inherited?: Map<string, DataOccurrence>,
): DataOccurrence[] {
  if (node?.type !== "layout" || !node.layout) return [];
  const layoutPath = parentPath;
  const result: DataOccurrence[] = [];
  const sources = new Map(inherited);
  node.layout.data?.forEach((spec, index) => {
    const occurrence = {
      key: `${layoutPath}:${index}:${spec.id}`,
      path: layoutPath,
      spec,
    };
    result.push(occurrence);
    sources.set(spec.id, occurrence);
  });
  node.layout.children?.forEach((child, index) => {
    const component = child.component;
    // Resolve references with the same shadowing rules as LayoutNode.
    if (component) {
      const refs = tableReferences(component);
      if (component.data?.startsWith("$") && ownsList(component.kind))
        refs.push(component.data.slice(1));
      for (const ref of refs) {
        const source = sources.get(ref);
        if (source) source.list = true;
      }
    }
    if (child.component?.content) {
      result.push(
        ...collectDataSpecs(
          { type: "layout", layout: child.component.content },
          `${layoutPath}/component:${child.component.id}`,
          sources,
        ),
      );
    }
    if (child.type !== "layout" || !child.layout) return;
    const childPath = `${layoutPath}/${index}:${child.layout.id}`;
    result.push(...collectDataSpecs(child, childPath, sources));
  });
  return result;
}

function evaluateExpression(
  expression: Expression | undefined,
  scope: ProtocolScope,
  depth = 0,
): unknown {
  return expression?.kind ? evaluate(expression, scope, depth) : undefined;
}

function mapProtocolInput(
  mappings: Mapping[],
  scope: ProtocolScope,
  depth = 0,
): Record<string, unknown> {
  const input: Record<string, unknown> = {};
  for (const mapping of mappings) {
    if (unsafeKeys.has(mapping.target) || Object.hasOwn(input, mapping.target))
      throw new Error("field_not_allowed");
    const value = evaluateExpression(mapping.value, scope, depth);
    if (value !== undefined) input[mapping.target] = value;
  }
  return input;
}

function buildInput(
  mappings: Mapping[] | undefined,
  scope: ProtocolScope,
): Record<string, unknown> {
  return mapProtocolInput(mappings ?? [], scope);
}

type JsonSchema = {
  type?: string;
  properties?: Record<string, JsonSchema>;
  items?: JsonSchema;
};

function coerceSchemaValue(
  value: unknown,
  schema: JsonSchema | undefined,
): unknown {
  if (!schema?.type) return value;
  if (schema.type === "integer" || schema.type === "number") {
    if (typeof value === "string" && value.trim() !== "") {
      const parsed = Number(value);
      return Number.isFinite(parsed) ? parsed : value;
    }
    return value;
  }
  if (schema.type === "boolean" && (value === "true" || value === "false"))
    return value === "true";
  if (
    schema.type === "object" &&
    value &&
    typeof value === "object" &&
    !Array.isArray(value)
  ) {
    const source = value as Record<string, unknown>;
    const result: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(source)) {
      if (unsafeKeys.has(key)) continue;
      result[key] = coerceSchemaValue(item, schema.properties?.[key]);
    }
    return result;
  }
  if (schema.type === "array" && Array.isArray(value))
    return value.map((item) => coerceSchemaValue(item, schema.items));
  return value;
}

export function coerceProviderInput(
  value: Record<string, unknown>,
  rawSchema: string,
) {
  let schema: JsonSchema | undefined;
  try {
    schema = JSON.parse(rawSchema) as JsonSchema;
  } catch {
    schema = undefined;
  }
  return coerceSchemaValue(value, schema) as Record<string, unknown>;
}

async function readOccurrence(
  occurrence: DataOccurrence,
  provider: ProtocolProvider,
  input: Record<string, unknown>,
  scope: ProtocolScope,
  signal: AbortSignal,
): Promise<unknown> {
  if (provider.inputSchema) validateInput(input, provider.inputSchema);
  const raw =
    !provider.adapter || provider.adapter === "capability"
      ? await runtimeRead(
          provider.capability.name,
          input,
          signal,
          provider.capability.version,
        )
      : await readSystemData(provider.adapter, input, signal);
  if (provider.outputSchema) validateInput(raw, provider.outputSchema);
  const value = provider.resultPath ? pathValue(raw, provider.resultPath) : raw;
  if (!occurrence.spec.transform || occurrence.spec.transform.kind === "")
    return value;
  return evaluateExpression(occurrence.spec.transform, {
    ...scope,
    data: value,
  });
}

function occurrenceInput(
  occurrence: DataOccurrence,
  provider: ProtocolProvider,
  scope: ProtocolScope,
  listFilter?: ListFilterState,
) {
  const mappings = occurrence.spec.input?.length
    ? occurrence.spec.input
    : provider.input;
  const input = buildInput(mappings, scope);
  if (listFilter) {
    for (const mapping of mappings ?? []) {
      if (
        mapping.value.kind !== "path" ||
        !mapping.value.path.startsWith("query.")
      )
        continue;
      if (mapping.target === "page" || mapping.target === "beforeId") {
        listFilter.resetParams.push(mapping.value.path.slice("query.".length));
        if (mapping.target === "beforeId")
          listFilter.resetParams.push("cursorHistory");
      }
      if (
        listFilter.fields.some(
          (field) =>
            field.legacyQuery &&
            mapping.value.path === `query.${field.legacyQuery}`,
        )
      )
        delete input[mapping.target];
    }
    input.filters = listFilter.filters;
  }
  if (provider.pageSize > 0 && input.pageSize === undefined)
    input.pageSize = provider.pageSize;
  return provider.inputSchema
    ? coerceProviderInput(input, provider.inputSchema)
    : input;
}

export function useProtocolData(options: {
  application: ApplicationV3;
  page: PageV3;
  occurrences: DataOccurrence[];
  providers: ProviderMap;
  scope: ProtocolScope;
  identity: string;
  definitionDigest?: string;
}): ProtocolDataState {
  const {
    application,
    page,
    occurrences,
    providers,
    scope,
    identity,
    definitionDigest,
  } = options;
  const client = useQueryClient();
  const active = useWorkspaceActive();
  const resolved = useMemo(
    () =>
      occurrences
        .filter((occurrence) => occurrence.spec.provider)
        .map((occurrence) => {
          const provider = occurrence.spec.provider
            ? providers.get(occurrence.spec.provider)
            : undefined;
          const listFilter = provider?.filters?.length
            ? resolveListFilters(
                provider.filters,
                provider.inputSchema,
                `filters.${occurrence.path ? `${occurrence.path}.` : ""}${occurrence.spec.id}`,
                (scope.query ?? {}) as Record<string, unknown>,
              )
            : undefined;
          const input = provider
            ? occurrenceInput(occurrence, provider, scope, listFilter)
            : {};
          const enabled =
            Boolean(provider) &&
            (!occurrence.spec.enabledWhen?.kind ||
              Boolean(evaluateExpression(occurrence.spec.enabledWhen, scope)));
          return {
            occurrence,
            provider,
            input,
            listFilter,
            enabled,
            nonBlocking:
              occurrence.spec.nonBlocking === true ||
              Boolean(listFilter) ||
              occurrence.list === true,
            queryKey: [
              "protocol-v3",
              identity,
              application.id,
              application.version,
              page.id,
              occurrence.key,
              occurrence.spec.provider,
              input,
              definitionDigest,
              ...(listFilter?.invalid ? ["invalid-filters"] : []),
            ],
          };
        }),
    [
      application.id,
      application.version,
      definitionDigest,
      identity,
      occurrences,
      page.id,
      providers,
      scope,
    ],
  );
  const queryOptions = useMemo(
    () =>
      resolved.map(
        ({ occurrence, provider, input, listFilter, queryKey, enabled }) => {
          return {
            queryKey,
            meta: {
              runtimeSource: application.source,
              runtimeProvider: provider?.capability.name,
              runtimeInput: input,
            },
            // Hidden pages still need their cached bindings to keep the UI mounted.
            enabled: active && enabled,
            queryFn: async ({ signal }: { signal: AbortSignal }) => {
              if (!provider) throw new Error("provider_not_found");
              if (listFilter?.invalid)
                throw (
                  listFilter.error ?? new ApiError("list_filter_invalid", 400)
                );
              return readQueryData(client, queryKey, signal, () =>
                readOccurrence(occurrence, provider, input, scope, signal),
              );
            },
            staleTime:
              occurrence.spec.staleMs ??
              provider?.staleTimeMs ??
              // The protocol serializes "no polling" as 0, not as a freshness policy.
              (provider?.pollInterval || 15000),
            refetchInterval: (query: {
              state: { data: unknown; error: unknown };
            }) =>
              active &&
              (!occurrence.spec.pollWhen?.kind ||
                evaluateExpression(occurrence.spec.pollWhen, {
                  ...scope,
                  data: {
                    ...(scope.data as Record<string, unknown>),
                    ...Object.fromEntries(
                      resolved.map(({ occurrence, queryKey }) => [
                        occurrence.spec.id,
                        client.getQueryData(queryKey),
                      ]),
                    ),
                  },
                  record: query.state.data,
                }))
                ? pollingInterval(
                    query.state.error,
                    occurrence.spec.pollMs ?? provider?.pollInterval ?? false,
                  )
                : false,
            retry: false,
          };
        },
      ),
    [active, application.source, client, resolved, scope],
  );
  const queries = useQueries({ queries: queryOptions });

  const bindings: Record<string, BindingState> = {};
  const values: Record<string, unknown> = {};
  resolved.forEach(
    ({ occurrence, enabled, nonBlocking, listFilter }, index) => {
      const query = queries[index];
      if (enabled) {
        bindings[occurrence.key] = {
          listFilter,
          matchesLocalData: (data) => {
            const { provider, input } = resolved[index];
            if (!provider || !query.isSuccess) return false;
            const latestScope = { ...scope, data };
            if (
              occurrence.spec.enabledWhen?.kind &&
              !evaluateExpression(occurrence.spec.enabledWhen, latestScope)
            )
              return false;
            const expected = occurrenceInput(
              occurrence,
              provider,
              latestScope,
              listFilter && { ...listFilter, resetParams: [] },
            );
            return hashKey([input]) === hashKey([expected]);
          },
          providerInput: query.isSuccess ? resolved[index]?.input : undefined,
          pending: nonBlocking && query.isPending,
          error: nonBlocking ? query.error : null,
          refetch: () => {
            if (active) void query.refetch({ cancelRefetch: false });
          },
        };
      }
      values[occurrence.key] =
        enabled && query.isError && !isTransientQueryError(query.error)
          ? null
          : ((enabled ? query.data : undefined) ??
            occurrence.spec.initial ??
            null);
    },
  );

  const blocking = queries.filter(
    (_, index) => resolved[index].enabled && !resolved[index].nonBlocking,
  );
  const failed = blocking.find(
    (query) =>
      query.isError &&
      (query.data == null || !isTransientQueryError(query.error)),
  );
  async function refetch(failedOnly = false) {
    if (!active) return;
    await Promise.all(
      queries.flatMap((query, index) =>
        resolved[index].enabled && (!failedOnly || query.isError)
          ? [query.refetch({ cancelRefetch: false })]
          : [],
      ),
    );
  }
  return {
    values,
    bindings,
    pending: blocking.some((query) => query.isPending),
    error: failed?.error,
    refreshError: blocking.find((query) => query.isError)?.error,
    retryFailed: () => refetch(true),
    refetch: () => refetch(),
  };
}

export function resolveRef(ref: string | undefined, dataMap: DataMap): unknown {
  if (!ref?.startsWith("$")) return undefined;
  return dataMap[ref.slice(1)] ?? null;
}
