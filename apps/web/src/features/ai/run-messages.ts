import { useMemo } from "react";
import type { AIRun } from "@/api/generated/models";
import type { Turn } from "./use-workbench";
import {
  approvalParentId,
  orderApprovalContinuations,
} from "./approval-results";

export function runAnswer(run: AIRun, emptyAnswer: string) {
  if (run.answer) return run.answer;
  if (
    run.status === "failed" ||
    run.status === "cancelled" ||
    approvalParentId(run)
  )
    return "";
  return emptyAnswer;
}

export function useRunMessages(
  history: AIRun[] | undefined,
  turns: Turn[],
  busy: boolean,
  emptyAnswer: string,
) {
  return useMemo(() => {
    const localIds = new Set(
      turns.flatMap((turn) => (turn.run ? [turn.run.id] : [])),
    );
    const restored: Turn[] = [];
    for (const run of history ?? []) {
      if (localIds.has(run.id)) continue;
      const continuation = approvalParentId(run);
      if (!continuation)
        restored.push({
          id: `q-${run.id}`,
          role: "user",
          content: run.question,
          attachmentRunId: run.hasAttachment ? run.id : undefined,
        });
      restored.push({
        id: `a-${run.id}`,
        role: "assistant",
        content: runAnswer(run, emptyAnswer),
        run,
      });
    }
    const authoritative = new Map((history ?? []).map((run) => [run.id, run]));
    return orderApprovalContinuations([
      ...restored,
      ...turns.map((turn) => {
        const stored = turn.run && authoritative.get(turn.run.id);
        return stored && stored.status !== "running" && !busy
          ? { ...turn, run: stored }
          : turn;
      }),
    ]);
  }, [history, turns, busy, emptyAnswer]);
}
