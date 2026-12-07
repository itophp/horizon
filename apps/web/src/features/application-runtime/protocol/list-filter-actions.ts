import { useSearchParams } from "react-router";
import {
  validateListFilters,
  type ListFilter,
  type ListFilterState,
} from "./list-filter-state";

export function useApplyListFilters(state: ListFilterState) {
  const [, setParams] = useSearchParams();
  return (filters: ListFilter[]) => {
    try {
      validateListFilters(state.inputSchema, filters);
    } catch {
      return false;
    }
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      for (const field of state.fields) {
        if (field.legacyQuery) next.delete(field.legacyQuery);
      }
      next.set(state.param, JSON.stringify(filters));
      for (const param of state.resetParams) next.delete(param);
      return next;
    });
    return true;
  };
}
