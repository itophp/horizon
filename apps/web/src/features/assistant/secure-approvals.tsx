import { useEffect, useRef, useState } from "react";
import { skipToken, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  aiRunDetail,
  capabilityApprovals,
  capabilityDecide,
} from "@/api/generated/baseline";
import { ApiError } from "@/api/client/request";
import { ErrorBanner } from "@/components/shared/feedback";
import { ApprovalCard, useAiKey } from "@/features/ai/shared";
import type { AIRun } from "@/api/generated/models";
import {
  ApprovalResultMessage,
  ApprovalResultMessages,
  useRecordApprovalResult,
  type ApprovalResultReference,
} from "@/features/ai/approval-results";

export function AssistantApprovals({
  ids,
  runId,
  run,
  followUp,
  onContinuation,
}: {
  ids: number[];
  runId?: number;
  run?: AIRun;
  followUp?: AIRun;
  onContinuation: (run: AIRun) => void;
}) {
  const queryClient = useQueryClient();
  const queryKey = useAiKey("approvals");
  const detailKey = useAiKey("approval-parent", runId ?? 0);
  const detail = useQuery({
    queryKey: detailKey,
    queryFn:
      !run && runId
        ? async ({ signal }) => {
            const response = await aiRunDetail(runId, { signal });
            if (response.status !== 200)
              throw new ApiError("unavailable", response.status);
            return response.data;
          }
        : skipToken,
    retry: false,
    staleTime: Infinity,
  });
  const parent = run ?? detail.data;
  const record = useRecordApprovalResult();
  const [deciding, setDeciding] = useState<number>();
  const [error, setError] = useState<unknown>(null);
  const [received, setReceived] = useState<ApprovalResultReference[]>([]);
  const region = useRef<HTMLDivElement>(null);
  const {
    data,
    error: lookupError,
    refetch,
  } = useQuery({
    queryKey,
    queryFn: () => capabilityApprovals(),
    retry: false,
  });
  const cards =
    data?.status === 200
      ? data.data.filter((card) => ids.includes(card.id))
      : [];
  const hasCards = cards.length > 0;
  useEffect(() => {
    if (hasCards) region.current?.scrollIntoView?.({ block: "end" });
  }, [hasCards]);

  return (
    <div className="grid gap-3" ref={region}>
      {lookupError && (
        <ErrorBanner error={lookupError} onRetry={() => void refetch()} />
      )}
      {error != null && <ErrorBanner error={error} />}
      {detail.isError && (
        <ErrorBanner
          error={detail.error}
          onRetry={() => void detail.refetch()}
        />
      )}
      {received
        .filter(
          (reference) =>
            !parent?.invocations.some(
              (invocation) =>
                invocation.invocationId === reference.invocationId,
            ),
        )
        .map((reference) => (
          <ApprovalResultMessage
            key={reference.invocationId}
            reference={reference}
          />
        ))}
      <ApprovalResultMessages
        run={parent}
        followUp={followUp}
        onContinuation={onContinuation}
      />
      {cards.map((card) => (
        <ApprovalCard
          key={card.id}
          approval={card}
          busy={deciding !== undefined}
          submitting={deciding === card.id}
          onDecide={async (approve, note, secureInput) => {
            if (deciding !== undefined) return;
            setDeciding(card.id);
            setError(null);
            try {
              const result = await capabilityDecide(card.id, {
                approve,
                note,
                secureInput,
              });
              if (result.status !== 200)
                throw new ApiError("unavailable", result.status);
              await record(card, result.data);
              setReceived((current) => [...current, card]);
              await queryClient.invalidateQueries({ queryKey });
            } catch (caught) {
              setError(caught);
            } finally {
              setDeciding(undefined);
            }
          }}
        />
      ))}
    </div>
  );
}
