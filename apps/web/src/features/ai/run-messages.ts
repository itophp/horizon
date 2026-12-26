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
    (run.collaboration && run.status === "running") ||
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
    const authoritative = new Map((history ?? []).map((run) => [run.id, run]));
    const local = turns.map((turn) => {
      const stored = turn.run && authoritative.get(turn.run.id);
      if (!stored || stored.status === "running" || busy) return turn;
      const content =
        turn.run?.collaboration && turn.run.status === "running"
          ? runAnswer(stored, emptyAnswer)
          : turn.content;
      return { ...turn, run: stored, content };
    });
    const positions = new Map<number, number>();
    local.forEach((turn, index) => {
      if (turn.run) positions.set(turn.run.id, index);
    });
    const restored: Turn[] = [];
    let cursor = 0;
    for (const run of history ?? []) {
      // A background attempt can land between two live chat turns. Keep
      // local attachments and streamed text at their place in server order.
      const position = positions.get(run.id);
      if (position !== undefined) {
        if (position >= cursor) {
          restored.push(...local.slice(cursor, position + 1));
          cursor = position + 1;
        }
        continue;
      }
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
    return orderApprovalContinuations([...restored, ...local.slice(cursor)]);
  }, [history, turns, busy, emptyAnswer]);
}
