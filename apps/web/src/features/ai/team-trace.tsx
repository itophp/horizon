import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Bot, Network, Square } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { AiTeamGetOutput } from "@/api/generated/capability-ai-config";
import type { AIRun } from "@/api/generated/models";
import { useSession } from "@/features/identity/auth";
import { CapabilityCallsButton } from "./usage/capability-calls-button";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from "@/components/ui/trace";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { ErrorBanner } from "@/components/shared/feedback";
import { aiTeamCancel, aiTeamGet } from "@/lib/capabilities";
import { formatNumber } from "@/lib/format";
import { RunStatusBadge, useAiKey } from "./shared";

type Branch = AiTeamGetOutput["items"][number];

export function WorkbenchCalls({ task }: { task: AIRun | Branch }) {
  const { permissions } = useSession();
  const { t } = useTranslation("ai");
  const active = useWorkspaceActive();
  if (
    !active ||
    !permissions.includes("assistant:use") ||
    !permissions.includes("ai.usage.list") ||
    !permissions.includes("ai.usage.get")
  )
    return null;
  // The task API drops fractional seconds. A branch has no finish timestamp.
  const start = Date.parse(task.createdAt);
  const end =
    "finishedAt" in task && task.finishedAt
      ? Date.parse(task.finishedAt)
      : start + task.durationMs;
  const branch = "agentRef" in task;
  return (
    <CapabilityCallsButton
      context={
        branch
          ? teamAgentName(
              task.name,
              task.agentRef,
              t("usage.agentNameUnavailable"),
            )
          : task.collaboration
            ? t("team.lead")
            : t("workbench.assistant")
      }
      range={{
        scope: "own",
        origin: "workbench",
        runRef: branch ? `branch:${task.id}` : `ai:${task.id}`,
        scene: branch ? "specialist" : "workbench",
        zone: "UTC",
        from: task.createdAt,
        to: new Date(end + 1000).toISOString(),
      }}
    />
  );
}

export function teamAgentName(name: string, ref: string, unavailable: string) {
  return name.trim() && name !== ref.split("@")[0] ? name : unavailable;
}

function BranchTrace({
  branch,
  names,
  runId,
  workbench,
}: {
  branch: Branch;
  names: Map<string, string>;
  runId: number;
  workbench: boolean;
}) {
  const { t, i18n } = useTranslation("ai");
  const client = useQueryClient();
  const queryKey = useAiKey("team", runId);
  const cancel = useMutation({
    mutationFn: () =>
      aiTeamCancel(
        { runId, id: branch.id },
        `team-cancel-${runId}-${branch.id}`,
      ),
    retry: false,
    onSettled: () => client.invalidateQueries({ queryKey }),
  });
  const name = names.get(branch.agentRef) || t("usage.agentNameUnavailable");
  const running = branch.status === "running";
  return (
    <li className="grid min-w-0 gap-1 py-2 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-2">
        <TraceLine
          status={
            running
              ? "running"
              : branch.status === "failed"
                ? "error"
                : undefined
          }
        >
          <TraceIcon>
            <Bot />
          </TraceIcon>
          <TraceTitle className="wrap-anywhere whitespace-normal text-foreground">
            {name}
          </TraceTitle>
        </TraceLine>
        <RunStatusBadge status={branch.status} />
        {workbench && !running && <WorkbenchCalls task={branch} />}
        {branch.canCancel && (
          <Button
            type="button"
            size="xs"
            variant="outline"
            aria-label={t("team.cancelNamed", { name })}
            disabled={cancel.isPending}
            onClick={() => cancel.mutate()}
          >
            <Square aria-hidden />
            {t("team.cancel")}
          </Button>
        )}
      </div>
      {branch.dependsOn.length > 0 && (
        <p className="text-xs wrap-anywhere">
          {t("team.after", {
            names: new Intl.ListFormat(i18n.language).format(
              branch.dependsOn.map(
                (ref) => names.get(ref) || t("usage.agentNameUnavailable"),
              ),
            ),
          })}
        </p>
      )}
      {branch.summary && (
        <p className="text-sm wrap-anywhere whitespace-pre-wrap text-foreground">
          {branch.summary}
        </p>
      )}
      {!!branch.limitations?.length && (
        <div className="text-xs wrap-anywhere">
          <span className="font-medium">{t("team.limitations")}</span>
          <ul className="list-disc pl-4">
            {Array.from(new Set(branch.limitations)).map((gap) => (
              <li key={gap}>{gap}</li>
            ))}
          </ul>
        </div>
      )}
      <p className="text-xs wrap-anywhere tabular-nums">
        {branch.evidenceCount !== undefined && (
          <span className="mr-2">
            {t("team.evidence", { count: branch.evidenceCount })}
          </span>
        )}
        {branch.model && <span className="mr-2">{branch.model}</span>}
        {t("trace.meta", {
          tools: formatNumber(branch.toolCalls, i18n.language),
          duration: formatNumber(branch.durationMs, i18n.language),
          prompt: formatNumber(branch.promptTokens, i18n.language),
          completion: formatNumber(branch.completionTokens, i18n.language),
        })}
      </p>
      {branch.errorCode === "dependency_failed" ? (
        <Alert variant="destructive">{t("team.dependencyFailed")}</Alert>
      ) : (
        branch.errorCode &&
        branch.errorCode !== "cancelled" && (
          <ErrorBanner error={new ApiError(branch.errorCode, 200)} />
        )
      )}
      {cancel.error && <ErrorBanner error={cancel.error} />}
    </li>
  );
}

export function TeamTrace({
  runId,
  status,
  defaultOpen = true,
  workbench = false,
}: {
  runId: number;
  status: string;
  defaultOpen?: boolean;
  workbench?: boolean;
}) {
  const { t } = useTranslation("ai");
  const [open, setOpen] = useState(defaultOpen);
  const active = useWorkspaceActive() && open;
  const team = useQuery({
    queryKey: useAiKey("team", runId, status),
    queryFn: ({ signal }) => aiTeamGet({ runId }, signal),
    enabled: active,
    gcTime: 0,
    retry: false,
    refetchInterval: ({ state }) =>
      active && !state.error && state.data?.status === "running" ? 2500 : false,
  });
  return (
    <Trace className="my-2">
      <TraceCollapsible open={open} onOpenChange={setOpen}>
        <TraceCollapsibleTrigger>
          <TraceLine>
            <TraceIcon>
              <Network />
            </TraceIcon>
            <TraceTitle>
              {team.isSuccess
                ? t("team.title", { count: team.data.items.length })
                : t("team.inspect")}
            </TraceTitle>
          </TraceLine>
        </TraceCollapsibleTrigger>
        <TraceCollapsibleContent>
          {team.isPending ? (
            <Skeleton className="h-6 w-full" />
          ) : team.error ? (
            <ErrorBanner
              error={team.error}
              onRetry={() => void team.refetch()}
            />
          ) : (
            <TeamDetails team={team.data} workbench={workbench} />
          )}
        </TraceCollapsibleContent>
      </TraceCollapsible>
    </Trace>
  );
}

function TeamDetails({
  team,
  workbench,
}: {
  team: AiTeamGetOutput;
  workbench: boolean;
}) {
  const { t, i18n } = useTranslation("ai");
  const { runId, items, promptTokens, completionTokens, durationMs } = team;
  const tokens = items.reduce(
    (sum, branch) => sum + branch.promptTokens + branch.completionTokens,
    promptTokens + completionTokens,
  );
  const names = new Map(
    items.map(({ agentRef, name }) => [
      agentRef,
      teamAgentName(name, agentRef, t("usage.agentNameUnavailable")),
    ]),
  );
  return (
    <>
      <div className="mb-2 flex flex-wrap items-center gap-2 text-xs">
        <span className="font-medium text-foreground">{t("team.lead")}</span>
        <RunStatusBadge status={team.status} />
        <span className="tabular-nums">
          {t("team.usage", {
            prompt: formatNumber(promptTokens, i18n.language),
            completion: formatNumber(completionTokens, i18n.language),
            duration: formatNumber(durationMs, i18n.language),
          })}
        </span>
      </div>
      {items.length > 0 && (
        <>
          <p className="text-xs tabular-nums">
            {t("team.total", { tokens: formatNumber(tokens, i18n.language) })}
          </p>
          <ol className="grid divide-y border-l pl-3">
            {items.map((branch) => (
              <BranchTrace
                key={branch.id}
                runId={runId}
                branch={branch}
                names={names}
                workbench={workbench}
              />
            ))}
          </ol>
        </>
      )}
    </>
  );
}
