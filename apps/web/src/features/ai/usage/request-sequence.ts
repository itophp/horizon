import { useQuery } from "@tanstack/react-query";
import type {
  AiUsageGetInput,
  AiUsageGetOutput,
  AiUsageListInput,
  AiUsageListOutput,
} from "@/api/generated/capability-ai-config";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";

export type RequestRange = Omit<AiUsageGetInput, "id">;
export type Sequence = AiUsageListOutput["items"];

async function requests(range: RequestRange, signal: AbortSignal) {
  const rows: Sequence = [];
  let cursor: string | undefined;
  do {
    const input: AiUsageListInput = {
      ...range,
      sort: "sequence",
      limit: 100,
      cursor,
    };
    const page = (await runtimeRead(
      "ai.usage.list",
      input,
      signal,
    )) as AiUsageListOutput;
    rows.push(...page.items);
    cursor = page.nextCursor;
  } while (cursor);
  return rows;
}

export function useRequestSequence(
  range: RequestRange,
  view?: "messages" | "calls",
) {
  const scope = useAiKey("usage-sequence");
  return useQuery({
    queryKey: [...scope, "list", range, view],
    enabled: !!view,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: ({ signal }) => requests(range, signal),
  });
}

export function useRequestDetail(range: RequestRange, id?: string) {
  const scope = useAiKey("usage-sequence");
  return useQuery({
    queryKey: [...scope, range, id],
    enabled: !!id,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: ({ signal }) =>
      runtimeRead(
        "ai.usage.get",
        { ...range, id },
        signal,
      ) as Promise<AiUsageGetOutput>,
  });
}
