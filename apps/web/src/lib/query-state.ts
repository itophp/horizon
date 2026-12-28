import type { QueryClient, QueryKey } from "@tanstack/react-query";
import { ApiError } from "@/api/client/request";

// A timer cannot restore access. A new activation or explicit retry can
// recheck the caller's permissions and restart polling after success.
export function pollingInterval(error: unknown, milliseconds: number | false) {
  return error instanceof ApiError &&
    (error.status === 401 || error.status === 403)
    ? false
    : milliseconds;
}

// Only a known transport or temporary service failure can leave the
// current query's last successful response on screen.
export function isTransientQueryError(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  if (error.status === 401 || error.status === 403) return false;
  return (
    error.code === "request_timeout" ||
    error.code === "request_network_failure" ||
    error.code === "rate_limited" ||
    error.code === "unavailable" ||
    (error.code === "internal" && error.status >= 500)
  );
}

// A denied response must not reappear on a later network failure. Clear only
// this read's cache entry, never a replacement or a newer successful write.
export async function readQueryData<T>(
  client: QueryClient,
  queryKey: QueryKey,
  signal: AbortSignal,
  read: () => Promise<T>,
): Promise<T> {
  const cache = client.getQueryCache();
  const { queryHash } = client.defaultQueryOptions({ queryKey });
  const entry = cache.get(queryHash);
  const previous = entry?.state;
  try {
    return await read();
  } catch (error) {
    if (
      previous?.data != null &&
      !signal.aborted &&
      !isTransientQueryError(error) &&
      entry === cache.get(queryHash) &&
      entry?.state.dataUpdateCount === previous.dataUpdateCount
    )
      client.setQueryData(queryKey, null, { updatedAt: 0 });
    throw error;
  }
}
