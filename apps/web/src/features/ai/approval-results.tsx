import { Spinner } from "@/components/ui/spinner";
import { useEffect } from "react";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, CircleMinus, CircleX } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  aiContinueAfterApprovals,
  capabilityInvocation,
} from "@/api/generated/baseline";
import type {
  AIRun,
  CapabilityApproval,
  CapabilityInvocation,
  CapabilityResult,
} from "@/api/generated/models";
import { ApiError, readIssue } from "@/api/client/request";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { ErrorBanner } from "@/components/shared/feedback";
import { errorText } from "@/lib/error-text";
import { capabilityLabel } from "@/lib/capability";
import { pollingInterval } from "@/lib/query-state";
import { useAiKey } from "./shared";
import { AssistantMarkdown } from "./assistant-markdown";
import { taskReady, TaskTimeline, useTaskDetail } from "./task-inbox";

type ApprovalResult = Pick<
  CapabilityResult,
  "status" | "data" | "errorCode" | "issue"
> &
  Pick<CapabilityInvocation, "capability">;
export type ApprovalResultReference = Pick<
  CapabilityInvocation,
  "invocationId" | "capability"
> & { input?: unknown; arguments?: unknown };

function fromInvocation(invocation: CapabilityInvocation): ApprovalResult {
  const result = invocation.result as
    { data?: unknown; issue?: unknown } | null | undefined;
  return {
    capability: invocation.capability,
    status: invocation.status,
    data: result?.data,
    errorCode: invocation.errorCode,
    issue: readIssue(result?.issue),
  };
}

function settled(status?: ApprovalResult["status"]) {
  return (
    status === "succeeded" || status === "failed" || status === "cancelled"
  );
}

export function approvalParentId(run?: AIRun) {
  const prefix = "approval-continuation:";
  return run?.causationId?.startsWith(prefix)
    ? Number(run.causationId.slice(prefix.length))
    : undefined;
}

export function orderApprovalContinuations<
  T extends { run?: AIRun; runId?: number },
>(turns: T[]) {
  const children = new Map<number, T>();
  const runId = (turn: T) => turn.run?.id ?? turn.runId;
  const restoredIds = new Set(turns.map(runId));
  for (const turn of turns) {
    const parent = approvalParentId(turn.run);
    if (parent && restoredIds.has(parent)) children.set(parent, turn);
  }
  const nested = new Set(children.values());
  const ordered: T[] = [];
  for (const turn of turns) {
    if (nested.has(turn)) continue;
    let item: T | undefined = turn;
    while (item) {
      ordered.push(item);
      item = children.get(runId(item) ?? 0);
    }
  }
  return ordered;
}

function resultQuery(
  scope: readonly unknown[],
  reference: ApprovalResultReference,
  visible: boolean,
  invocation?: CapabilityInvocation,
) {
  return {
    queryKey: [...scope, reference.invocationId],
    queryFn: async ({ signal }: { signal: AbortSignal }) => {
      const response = await capabilityInvocation(reference.invocationId, {
        signal,
      });
      if (response.status !== 200)
        throw new ApiError("unavailable", response.status);
      return fromInvocation(response.data);
    },
    initialData: invocation && fromInvocation(invocation),
    enabled: visible && !settled(invocation?.status),
    staleTime: ({ state }: { state: { error: unknown } }) =>
      state.error ? 0 : Infinity,
    refetchInterval: ({
      state,
    }: {
      state: { data?: ApprovalResult; error: unknown };
    }) =>
      settled(state.data?.status)
        ? (false as const)
        : pollingInterval(state.error, 2500),
    retry: false,
  };
}

function currentResult(
  invocation?: CapabilityInvocation,
  cached?: ApprovalResult,
) {
  const persisted = invocation && fromInvocation(invocation);
  return settled(persisted?.status) && !settled(cached?.status)
    ? persisted
    : (cached ?? persisted);
}

export function useRecordApprovalResult() {
  const client = useQueryClient();
  const scope = useAiKey("approval-result");
  return async (approval: CapabilityApproval, result: CapabilityResult) => {
    const queryKey = [...scope, approval.invocationId];
    await client.cancelQueries({ queryKey, exact: true });
    client.setQueryData<ApprovalResult>(queryKey, {
      capability: approval.capability,
      status: result.status,
      data: result.data,
      errorCode: result.errorCode,
      issue: result.issue,
    });
  };
}

export function ApprovalResultMessage({
  reference,
  active = true,
}: {
  reference: ApprovalResultReference;
  active?: boolean;
}) {
  const scope = useAiKey("approval-result");
  const visible = useWorkspaceActive() && active;
  const result = useQuery(resultQuery(scope, reference, visible));
  if (result.isError)
    return (
      <ErrorBanner error={result.error} onRetry={() => void result.refetch()} />
    );
  return <ApprovalReceipt reference={reference} outcome={result.data} />;
}

function ApprovalReceipt({
  reference,
  outcome,
}: {
  reference: ApprovalResultReference;
  outcome?: ApprovalResult;
}) {
  const { t, i18n } = useTranslation(["ai", "capability"]);
  if (!outcome || outcome.status === "awaiting_approval") return null;
  const capability = capabilityLabel(i18n, reference.capability);
  const input = (reference.input ?? reference.arguments) as
    { id?: unknown; emailAddress?: unknown } | undefined;
  const target =
    reference.capability === "mail.mailbox.onboard" &&
    typeof input?.emailAddress === "string"
      ? input.emailAddress
      : typeof input?.id === "number"
        ? t("ai:approval.record", { id: input.id })
        : undefined;
  const variables = { capability };
  let text;
  let Icon: typeof CircleCheck | undefined;
  if (outcome.status === "succeeded") {
    Icon = CircleCheck;
    const mailbox = outcome.data as { status?: string } | null | undefined;
    text =
      reference.capability === "mail.mailbox.onboard" &&
      mailbox?.status === "active"
        ? t("ai:approval.mailboxConnected")
        : reference.capability === "mail.mailbox.onboard" &&
            mailbox?.status === "unverified"
          ? t("ai:approval.mailboxUnverified")
          : t("ai:approval.resultSucceeded", variables);
  } else if (outcome.status === "failed") {
    Icon = CircleX;
    const reason =
      outcome.issue ||
      (outcome.errorCode && !i18n.exists(`ai:code.${outcome.errorCode}`))
        ? errorText(
            ApiError.fromResult({
              ...outcome,
              invocationId: reference.invocationId,
            }),
            t,
          )
        : outcome.errorCode
          ? t(`ai:code.${outcome.errorCode}`, {
              defaultValue: t("ai:code.internal"),
            })
          : undefined;
    text = reason
      ? t("ai:approval.resultFailedWithReason", { capability, reason })
      : t("ai:approval.resultFailed", variables);
  } else if (outcome.status === "cancelled") {
    Icon = CircleMinus;
    text = t("ai:approval.resultCancelled", variables);
  } else {
    text = t("ai:approval.resultExecuting", variables);
  }
  return (
    <Alert
      role={outcome.status === "failed" ? "alert" : "status"}
      variant={outcome.status === "failed" ? "destructive" : "default"}
      className="mt-2"
    >
      {Icon ? (
        <Icon aria-hidden />
      ) : (
        <Spinner aria-hidden className="motion-reduce:animate-none" />
      )}
      <AlertDescription className="grid min-w-0 gap-0.5 text-current">
        <span>{text}</span>
        {target && (
          <span className="text-xs break-all text-muted-foreground">
            {target}
          </span>
        )}
      </AlertDescription>
    </Alert>
  );
}

// Localize a terminal choice only when this continuation carries its own
// matching Gateway receipt. A model message alone never creates a receipt.
export function RunAnswer({ run, content }: { run?: AIRun; content: string }) {
  const { t } = useTranslation("ai");
  if (run && approvalParentId(run) && run.answer === content) {
    const receipt = run.invocations.find(
      (call) =>
        call.origin === "agent" &&
        call.causationId === "run:" + run.id &&
        content === call.capability + "@" + call.version + " · " + call.status,
    );
    if (
      receipt?.status === "succeeded" &&
      run.status === "completed" &&
      !receipt.approvalId
    ) {
      return (
        <ApprovalReceipt
          reference={receipt}
          outcome={fromInvocation(receipt)}
        />
      );
    }
    if (receipt?.status === "awaiting_approval" && receipt.approvalId) {
      return <p>{t("handoff.state.awaiting_approval")}</p>;
    }
  }
  return <AssistantMarkdown content={content} />;
}

export function ApprovalResultMessages({
  run,
  followUp,
  onContinuation,
  active = true,
}: {
  run?: AIRun;
  followUp?: AIRun;
  onContinuation?: (run: AIRun) => void;
  active?: boolean;
}) {
  const { t } = useTranslation("ai");
  const visible = useWorkspaceActive() && active;
  const resultScope = useAiKey("approval-result");
  const invocations = (run?.invocations ?? []).filter(
    (invocation) => invocation.approvalId > 0,
  );
  const results = useQueries({
    queries: invocations.map((invocation) =>
      resultQuery(resultScope, invocation, visible, invocation),
    ),
  });
  const outcomes = invocations.map((invocation, index) =>
    results[index].isError
      ? undefined
      : currentResult(invocation, results[index].data),
  );
  const handoff = run?.invocations?.some(
    (item) =>
      item.capability === "ai.task.request" && item.status === "succeeded",
  );
  const task = useTaskDetail(handoff ? run?.id : undefined, undefined, visible);
  const key = useAiKey("approval-continuation", run?.id ?? 0);
  // Visibility gates display reads only. Once ready, follow the original
  // continuation through completion even if the user switches conversations.
  const enabled = Boolean(
    onContinuation &&
    run?.origin === "human-ui" &&
    run.status !== "running" &&
    (handoff ? !task.error && taskReady(task.data) : invocations.length > 0) &&
    outcomes.every((outcome) => settled(outcome?.status)) &&
    (!followUp || followUp.status === "running"),
  );
  const continuation = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) => {
      const response = await aiContinueAfterApprovals(run!.id, { signal });
      if (response.status !== 200)
        throw new ApiError("unavailable", response.status);
      return response.data.run ?? null;
    },
    enabled,
    staleTime: Infinity,
    refetchInterval: (query) =>
      query.state.status === "success" && query.state.data?.status === "running"
        ? 2500
        : false,
    retry: false,
  });
  const next = continuation.data;
  useEffect(() => {
    if (enabled && next && next.status !== "running") onContinuation?.(next);
  }, [enabled, next, onContinuation]);

  return (
    <>
      {handoff && task.error && (
        <ErrorBanner error={task.error} onRetry={() => void task.refetch()} />
      )}
      {handoff && !task.error && task.data && (
        <TaskTimeline task={task.data} inline />
      )}
      {invocations.map((invocation, index) =>
        results[index].isError ? (
          <ErrorBanner
            key={invocation.invocationId}
            error={results[index].error}
            onRetry={() => void results[index].refetch()}
          />
        ) : (
          <ApprovalReceipt
            key={invocation.invocationId}
            reference={invocation}
            outcome={outcomes[index]}
          />
        ),
      )}
      {enabled && continuation.isError && (
        <ErrorBanner
          error={continuation.error}
          onRetry={() => void continuation.refetch()}
        />
      )}
      {enabled &&
        !continuation.isError &&
        (continuation.isPending || next?.status === "running") && (
          <div
            role="status"
            className="mt-2 flex items-center gap-2 text-sm text-muted-foreground"
          >
            <Spinner
              className="size-4 animate-spin motion-reduce:animate-none"
              aria-hidden="true"
            />
            {t("approval.continuing")}
          </div>
        )}
    </>
  );
}
