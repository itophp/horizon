import { pageSize, positiveId, type Patch } from "./dashboard-state";
import { useUsageLocation } from "./usage-location";

export function useRuntimeUsageLocation() {
  const location = useUsageLocation();
  const { params, tab, can, base, grain } = location;
  const view =
    ((tab === "rankings" || tab === "runsTab") && !can("breakdown")) ||
    (tab === "requestsTab" && !can("list"))
      ? "overview"
      : tab;
  const page = positiveId(params.get("runPage")) ?? 0;
  const sort =
    ["sequence", "time", "tokens"].find(
      (value) => value === params.get("requestSort"),
    ) ?? (base.runRef ? "sequence" : "time");
  const cursors = params.getAll("requestCursors").filter(Boolean);
  const distribution =
    params.get("distribution") === "model" ? "model" : "origin";
  function changeFilters(patch: Patch) {
    location.update({
      runPage: undefined,
      requestCursors: undefined,
      requestSort: undefined,
      ...patch,
    });
  }
  function setCursors(values: string[]) {
    location.setParams((previous) => {
      const next = new URLSearchParams(previous);
      next.delete("requestCursors");
      for (const cursor of values) next.append("requestCursors", cursor);
      return next;
    });
  }
  return {
    ...location,
    input: {
      ...base,
      view,
      grain,
      rankGroup: "agent",
      distribution,
      offset: page * pageSize,
      sort,
      unverifiedOnly:
        view === "requestsTab" && params.get("unverifiedOnly") === "true",
      cursor: cursors.at(-1),
    },
    page,
    sort,
    cursors,
    distribution,
    changeFilters,
    setCursors,
  };
}
