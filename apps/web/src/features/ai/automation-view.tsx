import { Alert } from "@/components/ui/alert";
import { useQuery } from "@tanstack/react-query";
import { MessageSquare } from "lucide-react";
import { Link, Navigate, useParams, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { useSession } from "@/features/identity/auth";
import { ApplicationPage } from "@/features/application-runtime/page";
import { RuntimeRouteParams } from "@/features/application-runtime/route-params";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { runtimeRead } from "@/lib/capabilities";
import { pollingInterval } from "@/lib/query-state";
import { useAiKey } from "./shared";

function automationPath(id?: string, runId?: string) {
  if (runId) return `/ai/automation/runs/${encodeURIComponent(runId)}`;
  if (id) return `/ai/automation/${encodeURIComponent(id)}`;
  return "/ai/automation";
}

export function LegacyAutomationRedirect() {
  const { id, runId } = useParams();
  const [params] = useSearchParams();
  const next = new URLSearchParams(params);
  const path = automationPath(
    id ?? next.get("task") ?? undefined,
    runId ?? next.get("run") ?? undefined,
  );
  if (next.get("tab") === "automation") next.delete("tab");
  next.delete("task");
  next.delete("run");
  return <Navigate to={{ pathname: path, search: next.toString() }} replace />;
}

export function AutomationView() {
  const { t } = useTranslation(["ai", "runtime"]);
  const { permissions } = useSession();
  const { id: taskId = "", runId = "" } = useParams();
  if (!permissions.includes("assistant:use")) {
    return <Alert variant="destructive">{t("ai:forbidden")}</Alert>;
  }
  // Each page of the automation application reads its own capability: the task
  // list, one task or one run.
  const readPermission = runId
    ? "automation.run.get"
    : taskId
      ? "automation.task.get"
      : "automation.task.list";
  if (!permissions.includes(readPermission)) {
    return <Alert variant="destructive">{t("runtime:denied")}</Alert>;
  }
  return <AutomationContent />;
}

function AutomationContent() {
  const { t } = useTranslation(["ai", "automation"]);
  const { permissions } = useSession();
  const pageActive = useWorkspaceActive();
  const { id: taskId = "", runId = "" } = useParams();
  const runKey = useAiKey("automation-run", runId);
  const id = Number(runId);
  const run = useQuery({
    queryKey: runKey,
    queryFn: ({ signal }) => runtimeRead("automation.run.get", { id }, signal),
    enabled: pageActive && Number.isSafeInteger(id) && id > 0,
    retry: false,
    refetchInterval: ({ state }) => pollingInterval(state.error, 15000),
  });
  const result = (run.error ? undefined : run.data) as
    { aiRunId?: number; taskId?: number } | undefined;
  const parents = [
    { label: t("ai:title"), to: "/ai" },
    ...(runId || taskId
      ? [
          {
            label: t("automation:heading"),
            to: permissions.includes("automation.task.list")
              ? automationPath()
              : undefined,
          },
        ]
      : []),
    ...(result?.taskId && permissions.includes("automation.task.get")
      ? [
          {
            label: t("automation:details"),
            to: automationPath(String(result.taskId)),
          },
        ]
      : []),
  ];
  return (
    <RuntimeRouteParams.Provider value={{ id: taskId, runId }}>
      <ApplicationPage
        applicationId="automation"
        pageId={
          runId
            ? "automation.run.detail"
            : taskId
              ? "automation.detail"
              : "automation.list"
        }
        heading={{
          parents,
          children: runId && !!result?.aiRunId && (
            <Button
              variant="outline"
              nativeButton={false}
              render={
                <Link
                  to={`/ai?session=${encodeURIComponent(`automation:${runId}`)}`}
                />
              }
            >
              <MessageSquare aria-hidden />
              {t("ai:automation.openConversation")}
            </Button>
          ),
        }}
      />
    </RuntimeRouteParams.Provider>
  );
}
