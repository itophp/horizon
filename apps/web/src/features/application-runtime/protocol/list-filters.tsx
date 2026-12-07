import { FieldFilter } from "@/components/shared/list-query/field-filter";
import { ListQueryBar } from "@/components/shared/list-query/list-query-bar";
import type { ReactNode } from "react";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import type { ListFilterState } from "./list-filter-state";
import { useApplyListFilters } from "./list-filter-actions";

export function ListFilters({
  state,
  readOnly,
}: {
  state: ListFilterState;
  readOnly: boolean;
}) {
  const apply = useApplyListFilters(state);
  return <ListQueryBar state={{ ...state, apply }} readOnly={readOnly} />;
}

function ColumnFilter({
  state,
  field,
}: {
  state: ListFilterState;
  field: RuntimeListFilterField;
}) {
  const apply = useApplyListFilters(state);
  return <FieldFilter state={{ ...state, apply }} field={field} compact />;
}

export function FilterableHeading({
  state,
  name,
  children,
}: {
  state?: ListFilterState;
  name?: string;
  children: ReactNode;
}) {
  const field = state?.fields.find((candidate) => candidate.key === name);
  if (!state || !field) return children;
  return (
    <span className="inline-flex items-center gap-1">
      {children}
      <ColumnFilter state={state} field={field} />
    </span>
  );
}
