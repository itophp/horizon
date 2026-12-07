import type { UseQueryResult } from "@tanstack/react-query";

export type UsageResult<T> = Pick<
  UseQueryResult<T>,
  "data" | "isLoading" | "isError" | "isSuccess"
> & {
  refetch: () => void;
};
