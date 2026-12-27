import { lazy, Suspense, useState } from "react";
import { Link } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  ArrowLeft,
  ArrowRight,
  Ban,
  Check,
  ChevronRight,
  Clock,
  Inbox,
  MessageSquare,
  UserRound,
  X,
} from "lucide-react";
import { aiContinueAfterApprovals } from "@/api/generated/baseline";
import type { AiTaskGetOutput } from "@/api/generated/capability-ai-config";
import { ApiError } from "@/api/client/request";
import { PageHeading } from "@/components/shared/page-heading";
import { PageControls } from "@/components/shared/page-controls";
import { Skeleton } from "@/components/ui/skeleton";
import {
  isTransientQueryError,
  pollingInterval,
  readQueryData,
} from "@/lib/query-state";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import {
  aiTaskCancel,
  aiTaskChoose,
  aiTaskGet,
  aiTaskList,
} from "@/lib/capabilities";
import { capabilityLabel, formatMoment } from "@/lib/capability";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { useAiKey } from "./shared";

const TaskTarget = lazy(() =>
  import("./task-target").then((module) => ({ default: module.TaskTarget })),
);
type Task = AiTaskGetOutput;
type Item = Task["items"][number];

export function useTaskDetail(id?: number, ref?: string, visible = true) {
  const active = useWorkspaceActive() && visible;
  return useQuery({
    queryKey: useAiKey("handoffs", "detail", id ?? ref ?? ""),
    queryFn: async ({ signal }) =>
      (await aiTaskGet(ref ? { ref } : { runId: id }, signal)).data,
    enabled: active && Boolean(id || ref),
    retry: false,
    gcTime: 0,
    refetchInterval: (query) =>
      active &&
      (query.state.data?.status === "waiting" ||
        query.state.data?.status === "running")
        ? pollingInterval(query.state.error, 5000)
        : false,
  });
}

export function taskReady(task?: Task) {
  return (
    task?.status === "resumed" ||
    (task?.status === "waiting" &&
      task.items.length > 0 &&
      task.items.every(
        (item) =>
          [
            "resolved",
            "succeeded",
            "completed",
            "cancelled",
            "failed",
          ].includes(item.status) ||
          (item.status === "awaiting_approval" && item.decision === "expired"),
      ))
  );
}

type Decision =
  | { kind: "cancel" }
  | {
      kind: "select";
      item: Item;
      choice: NonNullable<Item["choices"]>[number];
    };

function useTaskRefresh() {
  const client = useQueryClient();
  const handoffs = useAiKey("handoffs");
  const runs = useAiKey("runs");
  const approvals = useAiKey("approvals");
  return () =>
    Promise.all(
      [handoffs, runs, approvals].map((queryKey) =>
        client.invalidateQueries({ queryKey }),
      ),
    );
}

export function TaskTimeline({
  task,
  focusRef,
  inline = false,
}: {
  task: Task;
  focusRef?: string;
  inline?: boolean;
}) {
  const { t, i18n } = useTranslation("ai");
  const refresh = useTaskRefresh();
  const [decision, setDecision] = useState<Decision>();
  const change = useMutation({
    retry: false,
    mutationFn: async (action: Decision) => {
      if (action.kind === "cancel") {
        await aiTaskCancel(
          { runId: task.runId, revision: task.revision },
          `task-cancel-` + task.runId + "-" + task.revision,
        );
      } else {
        const { item, choice } = action;
        await aiTaskChoose(
          {
            runId: task.runId,
            ref: item.ref!,
            revision: item.revision!,
            choiceId: choice.id,
          },
          `task-choice-` + item.ref + "-" + item.revision + "-" + choice.id,
        );
      }
    },
    onSettled: async () => {
      setDecision(undefined);
      await refresh();
    },
  });
  function confirm(action: Decision) {
    change.reset();
    setDecision(action);
  }
  const rows = task.items.filter((row) => !inline || row.ref);
  return (
    <Card size="sm" className="min-w-0">
      <CardContent className="grid gap-3 text-sm">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="font-medium">
            {t("handoff.run", { id: task.runId })}
          </span>
          <Badge variant="secondary">{t(`handoff.state.${task.status}`)}</Badge>
        </div>
        {task.parentRunId && (
          <p className="text-muted-foreground">
            {t("handoff.lineage", {
              root: task.rootRunId,
              parent: task.parentRunId,
            })}
          </p>
        )}
        {task.childRunId && (
          <p className="text-muted-foreground">
            {t("handoff.child", { id: task.childRunId })}
          </p>
        )}
        {task.errorCode && (
          <p role="status">
            {t(`handoff.explain.${task.status}`, {
              defaultValue: t("handoff.unavailable"),
            })}
          </p>
        )}
        <ol className="grid divide-y">
          {rows.map((item, index) => (
            <li
              key={item.ref ?? item.workflowRunId ?? item.invocationId ?? index}
              className="grid min-w-0 gap-2 py-3 first:pt-0 last:pb-0"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium">
                  {t(`handoff.kind.${item.kind}`)}
                </span>
                <Badge variant="outline">
                  {t(`handoff.state.${item.status}`)}
                </Badge>
              </div>
              {item.capability && (
                <p className="break-words text-muted-foreground">
                  {capabilityLabel(i18n, item.capability)}
                </p>
              )}
              {item.expiresAt &&
                ["waiting", "awaiting_approval", "executing"].includes(
                  item.status,
                ) && (
                  <p className="flex items-center gap-1 text-xs text-muted-foreground">
                    <Clock aria-hidden className="size-3.5" />
                    {t("handoff.expires", {
                      time: formatMoment(i18n.language, item.expiresAt),
                    })}
                  </p>
                )}
              {item.decision && (
                <p className="text-muted-foreground">
                  {t("handoff.decision", {
                    state: t(`handoff.state.${item.decision}`),
                  })}
                </p>
              )}
              {item.kind === "secure_input" &&
                item.status === "awaiting_approval" &&
                item.decision === "pending" &&
                !item.canAct && <p>{t("handoff.originalSession")}</p>}
              {item.kind === "page" && <p>{t("handoff.originalPage")}</p>}
              {item.ref &&
                item.status === "waiting" &&
                task.status === "waiting" &&
                !item.canAct && <p role="status">{t("handoff.unavailable")}</p>}
              {item.canAct &&
                item.kind === "clarification" &&
                item.choices?.map((choice) => (
                  <Button
                    type="button"
                    key={choice.id}
                    variant="outline"
                    className="h-auto justify-start py-2 text-left whitespace-normal"
                    disabled={change.isPending}
                    onClick={() => confirm({ kind: "select", item, choice })}
                  >
                    <UserRound aria-hidden />
                    <span className="grid min-w-0">
                      <span className="break-words">{choice.label}</span>
                      {choice.hint && (
                        <span className="text-xs break-all text-muted-foreground">
                          {choice.hint}
                        </span>
                      )}
                    </span>
                  </Button>
                ))}
              {item.canAct &&
                item.ref &&
                item.kind !== "clarification" &&
                (focusRef === item.ref ? (
                  <Suspense fallback={<Loading />}>
                    <TaskTarget item={item} onSaved={refresh} />
                  </Suspense>
                ) : (
                  <Button
                    variant="outline"
                    nativeButton={false}
                    render={
                      <Link
                        to={`/ai?handoff=${encodeURIComponent(item.ref)}`}
                      />
                    }
                  >
                    {t("handoff.open")}
                    <ChevronRight aria-hidden />
                  </Button>
                ))}
            </li>
          ))}
        </ol>
        {change.error && <ErrorBanner error={change.error} />}
        {decision && task.canCancel && (
          <div
            className="grid gap-2 rounded-md border p-3"
            role="group"
            aria-label={t("handoff.confirm")}
          >
            <p>
              {decision.kind === "cancel"
                ? t("handoff.cancelHelp")
                : t("handoff.chooseHelp", {
                    name: [decision.choice.label, decision.choice.hint]
                      .filter(Boolean)
                      .join(" · "),
                  })}
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                disabled={change.isPending}
                onClick={() => change.mutate(decision)}
              >
                <Check aria-hidden />
                {t("handoff.confirm")}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={change.isPending}
                onClick={() => setDecision(undefined)}
              >
                <X aria-hidden />
                {t("handoff.back")}
              </Button>
            </div>
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          {!inline && task.sessionId && (
            <Button
              variant="outline"
              nativeButton={false}
              render={
                <Link
                  to={`/ai?session=${encodeURIComponent(task.sessionId)}`}
                />
              }
            >
              <MessageSquare aria-hidden />
              {t("handoff.conversation")}
            </Button>
          )}
          {task.canCancel && !decision && (
            <Button
              type="button"
              variant="ghost"
              onClick={() => confirm({ kind: "cancel" })}
            >
              <Ban aria-hidden />
              {t("handoff.cancel")}
            </Button>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

function TaskDetail({ id, focusRef }: { id?: number; focusRef?: string }) {
  const { t } = useTranslation("ai");
  const task = useTaskDetail(id, focusRef);
  const refresh = useTaskRefresh();
  const resume = useMutation({
    retry: false,
    mutationFn: async (runId: number) => {
      const result = await aiContinueAfterApprovals(runId);
      if (result.status !== 200)
        throw new ApiError("unavailable", result.status);
    },
    onSettled: () => refresh(),
  });
  if (task.isPending) return <Loading />;
  if (task.error)
    return (
      <ErrorBanner error={task.error} onRetry={() => void task.refetch()} />
    );
  return (
    <div className="grid min-w-0 gap-2">
      <TaskTimeline task={task.data} focusRef={focusRef} />
      {taskReady(task.data) && !task.data.childRunId && (
        <Button
          type="button"
          disabled={resume.isPending}
          onClick={() => resume.mutate(task.data.runId)}
        >
          <ArrowRight aria-hidden />
          {t("handoff.continue")}
        </Button>
      )}
      {resume.error && <ErrorBanner error={resume.error} />}
    </div>
  );
}

function TaskQueue() {
  const { t, i18n } = useTranslation("ai");
  const active = useWorkspaceActive();
  const [cursors, setCursors] = useState<number[]>([]);
  const [selected, setSelected] = useState<number>();
  const beforeId = cursors.at(-1);
  const [loadingRows, setLoadingRows] = useState(4);
  const list = useQuery({
    queryKey: useAiKey("handoffs", "list", beforeId ?? 0),
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(
        client,
        queryKey,
        signal,
        async () => (await aiTaskList({ beforeId, limit: 20 }, signal)).data,
      ),
    retry: false,
    gcTime: 0,
    enabled: active,
    refetchInterval: ({ state }) => pollingInterval(state.error, 10000),
  });
  const page =
    !list.error || isTransientQueryError(list.error) ? list.data : undefined;
  const items = page?.items ?? [];
  const next = page?.nextBeforeId;
  const id = list.error
    ? undefined
    : (items.find((task) => task.runId === selected)?.runId ?? items[0]?.runId);
  function changePage(values: number[]) {
    setLoadingRows(items.length || 4);
    setSelected(undefined);
    setCursors(values);
  }
  return (
    <div className="grid min-w-0 items-start gap-4 md:grid-cols-[minmax(15rem,2fr)_minmax(0,3fr)]">
      <div className="grid min-w-0 gap-2">
        {list.isPending && (
          <span className="sr-only" role="status">
            {t("admin:feedback.loading")}
          </span>
        )}
        {list.error && (
          <ErrorBanner
            error={list.error}
            onRetry={
              list.isFetching
                ? undefined
                : () => void list.refetch({ cancelRefetch: false })
            }
          />
        )}
        {list.isSuccess && page?.items.length === 0 && (
          <p className="text-muted-foreground">{t("handoff.empty")}</p>
        )}
        <div aria-busy={list.isPending} className="grid min-w-0 gap-2">
          {list.isPending &&
            Array.from({ length: loadingRows }, (_, i) => (
              <Skeleton key={i} className="h-17" />
            ))}
          {items.map((task) => (
            <Button
              key={task.runId}
              type="button"
              variant={id === task.runId ? "secondary" : "outline"}
              aria-pressed={id === task.runId}
              disabled={!!list.error}
              className="h-auto min-w-0 justify-between py-3 text-left whitespace-normal"
              onClick={() => setSelected(task.runId)}
            >
              <span className="grid min-w-0 gap-1">
                <span>
                  {t("handoff.rowTitle", {
                    kind: task.items[0]
                      ? t(`handoff.kind.${task.items[0].kind}`)
                      : t("handoff.followup"),
                    id: task.runId,
                  })}
                </span>
                <span className="text-xs font-normal text-muted-foreground">
                  {formatMoment(i18n.language, task.createdAt)}
                </span>
              </span>
              <Badge variant="outline">
                {t(`handoff.state.${task.status}`)}
              </Badge>
            </Button>
          ))}
        </div>
        <PageControls
          previous={{
            label: t("handoff.previous"),
            disabled: !beforeId || list.isPending,
            onClick: () => changePage(cursors.slice(0, -1)),
          }}
          next={{
            label: t("handoff.next"),
            disabled: !next || !!list.error,
            onClick: () => {
              if (next) changePage([...cursors, next]);
            },
          }}
        />
      </div>
      {list.isPending && <Skeleton className="h-48" />}
      {id && <TaskDetail key={id} id={id} />}
    </div>
  );
}

export function TaskInbox({ focusRef }: { focusRef?: string }) {
  const { t } = useTranslation("ai");
  return (
    <div className="grid gap-4">
      <PageHeading title={t("handoff.title")}>
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to={focusRef ? "/ai?view=tasks" : "/ai"} />}
        >
          {focusRef ? <Inbox aria-hidden /> : <ArrowLeft aria-hidden />}
          {focusRef ? t("handoff.title") : t("handoff.workbench")}
        </Button>
      </PageHeading>
      {focusRef ? (
        <TaskDetail key={focusRef} focusRef={focusRef} />
      ) : (
        <TaskQueue />
      )}
    </div>
  );
}
