import { MenuActivated } from "@/features/identity/menu-activation";
import { Alert } from "@/components/ui/alert";
import { PageHeading } from "@/components/shared/page-heading";
import { ErrorBanner } from "@/components/shared/feedback";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { Button } from "@/components/ui/button";
import { TaskInbox } from "./task-inbox";
import { Activity, ChartColumn, Clock, Inbox, ListChecks } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { useTranslation } from "react-i18next";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  aiConversations,
  aiStatus,
  aiUpdateConversation,
} from "@/api/generated/baseline";
import type { AIConversation, AIStatus } from "@/api/generated/models";
import { ApiError } from "@/api/client/request";
import { aiDeleteConversation } from "@/lib/capabilities";
import { pollingInterval } from "@/lib/query-state";

import {
  useWorkspaceActive,
  WorkspacePanel,
} from "@/features/application-runtime/workspace";
import { useSession } from "@/features/identity/auth";
import {
  ComponentObservations,
  componentObservationsCapability,
} from "./component-observations";
import { Workbench } from "./workbench";
import { workbenchStatusMeta } from "./use-workbench";
import { BackgroundJobs } from "./background-jobs";
import { TaskList } from "./tasks";
import { useAiKey } from "./shared";
import "./ai.css";

// Home shares the active conversation. Only the full workbench loads the task list.
export function AiPage({ embedded = false }: { embedded?: boolean }) {
  const { t } = useTranslation(["ai", "admin", "runtime"]);
  const session = useSession();
  const pageActive = useWorkspaceActive();
  const client = useQueryClient();
  const [params, setParams] = useSearchParams();
  const selected = params.get("session");
  const [lastSession, setLastSession] = useState(
    () => selected || crypto.randomUUID(),
  );
  // Plain menu links to /home and /ai keep the current conversation. A deep
  // link (including browser back/forward) explicitly selects a different one.
  const active = selected || lastSession;
  const [opened, setOpened] = useState<string[]>([active]);
  if (active !== lastSession) {
    setLastSession(active);
    if (!opened.includes(active)) setOpened([...opened, active]);
  }
  const [localTasks, setLocalTasks] = useState<AIConversation[]>([]);
  const [running, setRunning] = useState<ReadonlySet<string>>(new Set());
  function open(sessionId: string) {
    setParams((previous) => {
      const next = new URLSearchParams(previous);
      next.set("session", sessionId);
      next.delete("view");
      next.delete("job");
      return next;
    });
  }
  function create() {
    open(crypto.randomUUID());
  }

  const allowed = session.permissions.includes("assistant:use");
  const canObserve =
    allowed && session.permissions.includes(componentObservationsCapability);
  const focusRef = params.get("handoff") || undefined;
  const inbox =
    !embedded && Boolean(focusRef || params.get("view") === "tasks");
  const observing =
    !embedded && !inbox && canObserve && params.get("view") === "components";
  const chatting = !inbox && !observing;
  const status = useQuery({
    queryKey: useAiKey("status"),
    queryFn: ({ signal }) => aiStatus({ signal }),
    meta: workbenchStatusMeta,
    retry: false,
    enabled: pageActive && allowed && chatting,
    staleTime: 60000,
    refetchOnMount: "always",
  });
  const conversationsKey = useAiKey("conversations");
  const runsKey = useAiKey("runs");
  const jobsKey = useAiKey("jobs");
  const snapshot = status.data?.status === 200 ? status.data.data : undefined;
  const showWorkbench =
    !embedded || !!(snapshot?.enabled && snapshot.configured);
  const conversations = useQuery({
    queryKey: conversationsKey,
    queryFn: ({ signal }) => aiConversations({ limit: 100 }, { signal }),
    retry: false,
    enabled: pageActive && allowed && chatting && !embedded,
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
  });
  const storedTasks =
    conversations.data?.status === 200 ? conversations.data.data : [];
  const tasks = [
    ...storedTasks,
    ...localTasks.filter(
      (local) =>
        !storedTasks.some((stored) => stored.sessionId === local.sessionId),
    ),
  ];
  function runState(sessionId: string, title: string, busy: boolean) {
    if (busy && sessionId === active && !params.get("session")) {
      setParams(
        (previous) => {
          const next = new URLSearchParams(previous);
          next.set("session", sessionId);
          return next;
        },
        { replace: true },
      );
    }
    setRunning((current) => {
      const next = new Set(current);
      if (busy) next.add(sessionId);
      else next.delete(sessionId);
      return next;
    });
    if (busy)
      setLocalTasks((current) =>
        current.some((item) => item.sessionId === sessionId)
          ? current
          : [
              ...current,
              {
                sessionId,
                title,
                messageCount: 1,
                updatedAt: new Date().toISOString(),
                archived: false,
              },
            ],
      );
  }

  // A rename or an archive is a property of the owner's ticket, not of a turn:
  // write it, then reload the list instead of guessing the new order locally.
  async function updateConversation(
    sessionId: string,
    body: { title?: string; archived?: boolean },
  ) {
    const result = await aiUpdateConversation(sessionId, body);
    if (result.status !== 200) {
      throw new ApiError(
        result.status === 404 ? "not_found" : "unavailable",
        result.status,
      );
    }
    await client.invalidateQueries({ queryKey: conversationsKey });
  }

  async function deleteConversation(sessionId: string) {
    await aiDeleteConversation(sessionId);
    await client.cancelQueries({ queryKey: conversationsKey });
    client.setQueryData<Awaited<ReturnType<typeof aiConversations>>>(
      conversationsKey,
      (current) =>
        current?.status === 200
          ? {
              ...current,
              data: current.data.filter((task) => task.sessionId !== sessionId),
            }
          : current,
    );
    setLocalTasks((current) =>
      current.filter((task) => task.sessionId !== sessionId),
    );
    setOpened((current) => current.filter((id) => id !== sessionId));
    client.removeQueries({ queryKey: [...runsKey, sessionId], exact: true });
    client.removeQueries({ queryKey: jobsKey });
    if (active === sessionId) {
      setParams(
        (previous) => {
          const next = new URLSearchParams(previous);
          next.set("session", crypto.randomUUID());
          return next;
        },
        { replace: true },
      );
    }
    void client.invalidateQueries({ queryKey: conversationsKey });
  }

  if (!allowed) {
    return (
      <>
        <PageHeading title={t("ai:title")} />
        <Alert variant="destructive">{t("ai:forbidden")}</Alert>
      </>
    );
  }

  if (!showWorkbench) {
    return status.isError ? (
      <ErrorBanner error={status.error} onRetry={() => void status.refetch()} />
    ) : null;
  }

  return (
    <>
      {inbox && <TaskInbox focusRef={focusRef} />}
      {observing && <ComponentObservations />}
      <WorkspacePanel className="ai-workspace" visible={chatting}>
        {!embedded && chatting && (
          <>
            <MenuActivated />
            <WorkbenchHeading snapshot={snapshot} canObserve={canObserve} />
          </>
        )}
        <div className="ai-layout">
          {!embedded && (
            <TaskList
              tasks={tasks}
              loading={conversations.isPending && !tasks.length}
              loadError={conversations.error}
              onRetry={() => void conversations.refetch()}
              active={
                tasks.some((item) => item.sessionId === active) ? active : null
              }
              runningSessionIds={running}
              onNew={create}
              onOpen={open}
              onRename={(sessionId, title) =>
                updateConversation(sessionId, { title })
              }
              onArchive={async (sessionId, archived) => {
                await updateConversation(sessionId, { archived });
                if (archived && active === sessionId) create();
              }}
              onDelete={deleteConversation}
            />
          )}
          {opened.map((id) => (
            <div key={id} hidden={id !== active} className="ai-session">
              <Workbench
                embedded={embedded}
                onNew={create}
                sessionId={id}
                active={chatting && id === active}
                onRunState={runState}
                onTurnComplete={() => {
                  void client.invalidateQueries({ queryKey: conversationsKey });
                }}
              />
            </div>
          ))}
        </div>
        {pageActive && chatting && params.get("view") === "jobs" && (
          <BackgroundJobs onOpen={open} />
        )}
      </WorkspacePanel>
    </>
  );
}

function WorkbenchHeading({
  snapshot,
  canObserve,
}: {
  snapshot?: AIStatus;
  canObserve: boolean;
}) {
  const { t } = useTranslation(["ai", "admin", "runtime"]);
  const session = useSession();
  const [params, setParams] = useSearchParams();
  // The automation entry opens the task list of the automation application.
  const canManageAutomation = session.permissions.includes(
    "automation.task.list",
  );
  return (
    <PageHeading title={t("ai:title")}>
      {snapshot && (
        <Badge variant="outline">
          {snapshot.enabled ? t("ai:runtime.on") : t("ai:runtime.off")}
        </Badge>
      )}
      {snapshot && (
        <Badge variant="secondary">
          {t("ai:runtime.capabilities", { total: snapshot.capabilityCount })}
        </Badge>
      )}
      <Button
        type="button"
        variant="outline"
        onClick={() => {
          const next = new URLSearchParams(params);
          next.set("view", "jobs");
          next.delete("job");
          setParams(next);
        }}
      >
        <ListChecks aria-hidden />
        {t("ai:jobs.title")}
      </Button>
      <Button
        variant="outline"
        nativeButton={false}
        render={<Link to="/ai?view=tasks" />}
      >
        <Inbox aria-hidden />
        {t("ai:handoff.title")}
      </Button>
      {canObserve && (
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to="/ai?view=components" />}
        >
          <Activity aria-hidden />
          {t("runtime:ai.observations.title")}
        </Button>
      )}
      {session.permissions.includes("ai.usage.summary") && (
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to="/ai/usage" />}
        >
          <ChartColumn aria-hidden />
          {t("ai:usage.title")}
        </Button>
      )}
      {canManageAutomation && (
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to="/ai/automation" />}
        >
          <Clock aria-hidden />
          {t("ai:automation.heading")}
        </Button>
      )}
    </PageHeading>
  );
}
