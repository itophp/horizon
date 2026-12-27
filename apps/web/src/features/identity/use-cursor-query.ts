import { useQuery, type QueryKey } from "@tanstack/react-query";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { readQueryData } from "@/lib/query-state";

export function useCursorQuery<T>(
  queryKey: QueryKey,
  read: (signal: AbortSignal) => Promise<T>,
  enabled = true,
) {
  const active = useWorkspaceActive();
  return useQuery({
    queryKey,
    enabled: active && enabled,
    retry: false,
    queryFn: ({ client, signal }) =>
      readQueryData(client, queryKey, signal, () => read(signal)),
  });
}
