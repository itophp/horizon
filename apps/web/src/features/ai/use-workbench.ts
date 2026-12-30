import { readFileBase64 } from "@/components/shared/read-file";
import { invalidAIAttachment } from "@/components/shared/ai-composer";
import { runAnswer, useRunMessages } from "./run-messages";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "react-router";
import {
  aiRunDetail,
  aiRuns,
  aiStatus,
  capabilityApprovals,
  capabilityDecide,
} from "@/api/generated/baseline";
import { streamAIRun } from "@/api/client/ai-stream";
import type {
  AIStreamEvent,
  AIRun,
  CapabilityApproval,
} from "@/api/generated/models";
import { ApiError } from "@/api/client/request";
import { readQueryData } from "@/lib/query-state";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useSession } from "@/features/identity/auth";
import { useCapabilityKey } from "@/features/capabilities/shared";
import { useAiKey, useRefreshAfterTools } from "./shared";
import { useStartJob } from "./background-jobs";
import type { DecideApproval } from "./secure-approval";
import {
  useRecordApprovalResult,
  type ApprovalResultReference,
} from "./approval-results";

// The workbench remains mounted while the settings page publishes a new version.
export const workbenchStatusMeta = {
  refreshAfter: ["ai.config.agent.publish", "ai.config.save"],
};

export interface Turn {
  id: string;
  role: "user" | "assistant";
  content: string;
  attachment?: File;
  attachmentRunId?: number;
  run?: AIRun;
  progress?: AIStreamEvent[];
}

function identifier() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
}

export function useWorkbench({
  sessionId,
  active,
  onTurnComplete,
  onRunState,
}: {
  sessionId?: string | null;
  active?: boolean;
  onTurnComplete?: () => void;
  onRunState?: (sessionId: string, title: string, running: boolean) => void;
}) {
  const { t } = useTranslation("ai");
  const session = useSession();
  // Hidden conversations retain their draft and stream. Only the visible
  // conversation needs a history observer fetching updates.
  const visible = useWorkspaceActive() && active !== false;
  const historyActive = visible && !!sessionId;
  const location = useLocation();
  const client = useQueryClient();
  const recordApprovalResult = useRecordApprovalResult();
  const [turns, setTurns] = useState<Turn[]>([]);
  const [draft, setDraft] = useState("");
  const [file, setFile] = useState<File>();
  const [busy, setBusy] = useState(false);
  const [stopped, setStopped] = useState(false);
  const [deciding, setDeciding] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [selectedApprovalId, setApprovalId] = useState<number>();
  const [detachedResult, setDetachedResult] =
    useState<ApprovalResultReference>();
  // A reopened task keeps its session id so the server can replay the thread;
  // a new task gets one on first use.
  const thread = useRef(sessionId ?? identifier());
  const controller = useRef<AbortController | null>(null);
  useEffect(
    () => () => {
      controller.current?.abort();
      controller.current = null;
    },
    [],
  );
  const [agentRef, setAgentRef] = useState("");
  const statusKey = useAiKey("status");
  const approvalsKey = useAiKey("approvals");
  const runsKey = useAiKey("runs");
  const teamKey = useAiKey("team");
  const invocationsKey = useCapabilityKey("invocations");
  const job = useStartJob();
  const refreshAfterTools = useRefreshAfterTools();

  const status = useQuery({
    queryKey: statusKey,
    queryFn: ({ signal }) => aiStatus({ signal }),
    meta: workbenchStatusMeta,
    enabled: visible,
    retry: false,
    staleTime: 60000,
  });
  const snapshot = status.data?.status === 200 ? status.data.data : undefined;
  const agents = snapshot?.agents;
  const selectedAgent = agentRef
    ? agents?.find((agent) => agent.ref === agentRef)
    : agents?.find((agent) => agent.isDefault);
  const agentSelectionChanged = Boolean(agentRef && !selectedAgent);
  const blocked = snapshot?.enabled === false;
  const approvals = useQuery({
    queryKey: approvalsKey,
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, () =>
        capabilityApprovals({ signal }),
      ),
    enabled: visible,
    retry: false,
  });
  const pending =
    !approvals.isError && approvals.data?.status === 200
      ? approvals.data.data
      : ([] as CapabilityApproval[]);
  const historyKey = useAiKey("runs", sessionId ?? "new");
  const history = useQuery({
    queryKey: historyKey,
    queryFn: ({ signal }) =>
      aiRuns({ sessionId: sessionId ?? undefined, limit: 100 }, { signal }),
    enabled: historyActive,
    retry: false,
    refetchInterval: (query) => {
      const data = query.state.data;
      return historyActive &&
        !query.state.error &&
        data?.status === 200 &&
        data.data.some(
          (run) =>
            run.status === "running" &&
            (run.origin === "automation" || (!busy && run.collaboration)),
        )
        ? 5000
        : false;
    },
  });
  const messages = useRunMessages(
    history.data?.status === 200 ? history.data.data : undefined,
    turns,
    busy,
    t("workbench.emptyAnswer"),
  );
  const approval =
    pending.find((card) => card.id === selectedApprovalId) ??
    pending.find((card) =>
      messages.some((turn) =>
        turn.run?.invocations.some(
          (invocation) => invocation.invocationId === card.invocationId,
        ),
      ),
    );

  const appendContinuation = useCallback(
    (run: AIRun) => {
      setTurns((current) =>
        current.some((turn) => turn.run?.id === run.id)
          ? current
          : [
              ...current,
              {
                id: `a-${run.id}`,
                role: "assistant",
                content: run.answer,
                run,
              },
            ],
      );
      void client.invalidateQueries({ queryKey: approvalsKey });
      onTurnComplete?.();
    },
    [approvalsKey, client, onTurnComplete],
  );

  function submitJob() {
    const question = draft.trim();
    if (
      !question ||
      file ||
      busy ||
      controller.current ||
      blocked ||
      job.isPending ||
      !selectedAgent?.collaboration
    )
      return;
    setError(null);
    setStopped(false);
    job.submit(
      { sessionId: thread.current, agentRef: selectedAgent.ref, question },
      () => setDraft((current) => (current === draft ? "" : current)),
    );
  }

  async function send(text: string) {
    const question = text.trim();
    if (
      (!question && !file) ||
      busy ||
      job.isPending ||
      controller.current ||
      blocked ||
      !selectedAgent ||
      invalidAIAttachment(file)
    )
      return;
    const displayedQuestion = question || t("workbench.summarizeAttachment");
    job.reset();
    setError(null);
    setDetachedResult(undefined);
    setBusy(true);
    setStopped(false);
    onRunState?.(thread.current, displayedQuestion, true);
    setDraft("");
    setFile(undefined);
    const questionId = identifier();
    const replyId = identifier();
    setTurns((current) => [
      ...current,
      {
        id: questionId,
        role: "user",
        content: displayedQuestion,
        attachment: file,
      },
      { id: replyId, role: "assistant", content: "", progress: [] },
    ]);
    const restoreDraft = () => {
      setDraft((current) => current || question);
      if (file) setFile((current) => current ?? file);
    };
    const abort = new AbortController();
    controller.current = abort;
    let receivedRun = false;
    let started = false;
    try {
      const attachment = file && {
        name: file.name,
        content: await readFileBase64(file).catch(() => {
          throw new ApiError("ai_attachment_invalid", 400);
        }),
      };
      if (abort.signal.aborted) return;
      const result = await streamAIRun(
        {
          question: displayedQuestion,
          ...(attachment && { attachment }),
          sessionId: thread.current,
          agentRef: selectedAgent.ref,
          ...(!agentRef && { useDefault: true }),
          page: { route: location.pathname },
        },
        {
          signal: abort.signal,
          onEvent: (event) => {
            if (abort.signal.aborted || controller.current !== abort) return;
            if (event.kind === "started") started = true;
            setTurns((current) =>
              current.map((turn) => {
                if (turn.id !== replyId) return turn;
                return {
                  ...turn,
                  run:
                    event.kind === "started" && event.run
                      ? event.run
                      : turn.run,
                  content:
                    event.kind === "answer_delta"
                      ? turn.content + event.delta
                      : turn.content,
                  progress:
                    event.kind === "answer_delta"
                      ? turn.progress
                      : [...(turn.progress ?? []).slice(-99), event],
                };
              }),
            );
            if (event.kind === "started") onTurnComplete?.();
          },
        },
      );
      if (abort.signal.aborted) return;
      receivedRun = true;
      refreshAfterTools(result.invocations.map(({ capability }) => capability));
      setTurns((current) =>
        current.map((turn) =>
          turn.id === replyId
            ? {
                ...turn,
                content: runAnswer(result, t("workbench.emptyAnswer")),
                run: result,
              }
            : turn,
        ),
      );
      if (result.status === "failed" || result.status === "cancelled") {
        restoreDraft();
      }
      // The run only carries business invocations; a pending confirmation is a
      // gateway approval, so resolve it by invocation id.
      const { data: cards } = await approvals.refetch();
      const card =
        cards?.status === 200
          ? cards.data.find((item) =>
              result.invocations.some(
                (invocation) => invocation.invocationId === item.invocationId,
              ),
            )
          : undefined;
      if (abort.signal.aborted || controller.current !== abort) return;
      setApprovalId(card?.id);
      await client.invalidateQueries({ queryKey: runsKey });
      onTurnComplete?.();
    } catch (caught) {
      if (abort.signal.aborted) return;
      if (!receivedRun) restoreDraft();
      if (
        !started &&
        !receivedRun &&
        caught instanceof ApiError &&
        ["conflict", "ai_agent_unbound", "not_found"].includes(caught.code)
      ) {
        setError(
          !agentRef && !caught.issue
            ? new ApiError("ai_workbench_default_changed", caught.status)
            : caught,
        );
        setTurns((current) =>
          current.filter(({ id }) => id !== questionId && id !== replyId),
        );
        await client.invalidateQueries({ queryKey: statusKey });
        return;
      }
      setError(caught);
      if (
        caught instanceof ApiError &&
        (caught.code === "ai_attachment_invalid" ||
          caught.code === "ai_pdf_unavailable")
      ) {
        setTurns((current) =>
          current.filter(({ id }) => id !== questionId && id !== replyId),
        );
        return;
      }
      // A refused turn is still a recorded task; show it in the run history.
      await client.invalidateQueries({ queryKey: runsKey });
      onTurnComplete?.();
    } finally {
      if (controller.current === abort) {
        controller.current = null;
        setBusy(false);
        onRunState?.(thread.current, displayedQuestion, false);
      }
    }
  }

  const decide: DecideApproval = async (approve, note, secureInput) => {
    if (!approval || deciding) return;
    setDeciding(true);
    setError(null);
    try {
      const result = await capabilityDecide(approval.id, {
        approve,
        note,
        ...(secureInput && { secureInput }),
      });
      if (result.status !== 200) {
        throw new ApiError("unavailable", result.status);
      }
      await recordApprovalResult(approval, result.data);
      const belongsToApproval = (turn: Turn) =>
        turn.run?.invocations.some(
          (invocation) => invocation.invocationId === approval.invocationId,
        );
      if (!messages.some(belongsToApproval)) setDetachedResult(approval);
      // A decision resumes the business invocation; reload the task trace and
      // the queues instead of guessing the new state on the client.
      setApprovalId(undefined);
      // runsKey covers the selected conversation's history as well.
      await Promise.all(
        [approvalsKey, runsKey, invocationsKey, teamKey].map((queryKey) =>
          client.invalidateQueries({ queryKey }),
        ),
      );
      const ids = turns.flatMap((turn) =>
        turn.run && belongsToApproval(turn) ? [turn.run.id] : [],
      );
      const refreshed = await Promise.allSettled(
        ids.map((id) => aiRunDetail(id)),
      );
      setTurns((current) =>
        current.map((turn) => {
          const response = refreshed.find(
            (value) =>
              value.status === "fulfilled" &&
              value.value.status === 200 &&
              value.value.data.id === turn.run?.id,
          );
          return response?.status === "fulfilled" &&
            response.value.status === 200
            ? { ...turn, run: response.value.data }
            : turn;
        }),
      );
    } catch (caught) {
      setError(caught);
    } finally {
      setDeciding(false);
    }
  };

  function stop() {
    controller.current?.abort();
    controller.current = null;
    setBusy(false);
    setStopped(true);
    onRunState?.(thread.current, "", false);
  }
  return {
    session,
    snapshot,
    blocked,
    pending,
    job,
    submitJob,
    history,
    status,
    agents,
    agentRef: selectedAgent?.ref ?? null,
    agentSelectionChanged,
    setAgentRef,
    approvals,
    messages,
    draft,
    setDraft,
    file,
    setFile,
    busy,
    stopped,
    deciding,
    error,
    approval,
    detachedResult,
    setApprovalId,
    send,
    appendContinuation,
    decide,
    stop,
  };
}
