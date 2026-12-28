import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Ban, MessageSquare, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { AiJobGetOutput } from "@/api/generated/capability-ai-config";
import { ApiError } from "@/api/client/request";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { aiJobCancel, aiJobGet, aiJobRetry } from "@/lib/capabilities";
import { formatMoment } from "@/lib/capability";
import { formatNumber } from "@/lib/format";
import { AssistantMarkdown } from "./assistant-markdown";
import { useAiKey } from "./shared";
import { TeamTrace, teamAgentName } from "./team-trace";

export function pending(status: string) {
  return status === "queued" || status === "running";
}

function useJob(jobId: number) {
  const active = useWorkspaceActive();
  return useQuery({
    queryKey: useAiKey("jobs", "detail", jobId),
    queryFn: ({ signal }) => aiJobGet({ jobId }, signal),
    retry: false,
    enabled: active,
    gcTime: 0,
    refetchInterval: ({ state }) =>
      active && !state.error && state.data && pending(state.data.status)
        ? 3000
        : false,
  });
}

function JobActions({ job }: { job: AiJobGetOutput }) {
  const { t } = useTranslation("ai");
  const client = useQueryClient();
  const jobsKey = useAiKey("jobs");
  const runsKey = useAiKey("runs", job.sessionId);
  const [confirm, setConfirm] = useState(false);
  const change = useMutation({
    retry: false,
    mutationFn: (action: "cancel" | "retry") => {
      const { jobId, revision } = job;
      const apply = action === "cancel" ? aiJobCancel : aiJobRetry;
      return apply({ jobId, revision }, `job-${action}-${jobId}-${revision}`);
    },
    onSettled: async () => {
      setConfirm(false);
      await Promise.all([
        client.invalidateQueries({ queryKey: jobsKey }),
        client.invalidateQueries({ queryKey: runsKey }),
      ]);
    },
  });
  return (
    <>
      {pending(job.status) &&
        (confirm ? (
          <div className="flex flex-wrap items-center gap-2">
            <p>{t("jobs.confirmCancel")}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={change.isPending}
              onClick={() => setConfirm(false)}
            >
              <ArrowLeft aria-hidden />
              {t("handoff.back")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={change.isPending}
              onClick={() => change.mutate("cancel")}
            >
              <Ban aria-hidden />
              {t("handoff.confirm")}
            </Button>
          </div>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setConfirm(true)}
          >
            <Ban aria-hidden />
            {t("jobs.cancel")}
          </Button>
        ))}
      {job.status === "failed" && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={change.isPending}
          onClick={() => change.mutate("retry")}
        >
          <RefreshCw aria-hidden />
          {t("jobs.retry")}
        </Button>
      )}
      {change.error && <ErrorBanner error={change.error} />}
    </>
  );
}

export function JobDetail({
  jobId,
  openSession,
}: {
  jobId: number;
  openSession: (session: string) => void;
}) {
  const { t, i18n } = useTranslation("ai");
  const detail = useJob(jobId);
  if (detail.isPending) return <Loading />;
  if (detail.error)
    return (
      <ErrorBanner error={detail.error} onRetry={() => void detail.refetch()} />
    );
  const job = detail.data;
  return (
    <article className="grid min-w-0 gap-4">
      <header className="grid gap-1">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-medium wrap-anywhere">
            {teamAgentName(
              job.agentName,
              job.agentRef,
              t("usage.agentNameUnavailable"),
            )}
          </h3>
          <Badge variant="secondary">{t(`jobs.state.${job.status}`)}</Badge>
        </div>
        <p className="text-xs text-muted-foreground">
          {t("jobs.updated", {
            time: formatMoment(i18n.language, job.updatedAt),
            attempts: formatNumber(job.attempts, i18n.language),
          })}
        </p>
      </header>
      <p className="rounded-lg bg-muted p-3 wrap-anywhere whitespace-pre-wrap">
        {job.question}
      </p>
      {job.status !== "queued" && (
        <TeamTrace runId={job.runId} status={job.status} />
      )}
      {job.answer && (
        <div className="ai-markdown">
          <AssistantMarkdown content={job.answer} />
        </div>
      )}
      {job.errorCode && job.errorCode !== "cancelled" && (
        <ErrorBanner error={new ApiError(job.errorCode, 200)} />
      )}
      <div className="flex flex-wrap gap-2">
        <JobActions key={job.revision} job={job} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => openSession(job.sessionId)}
        >
          <MessageSquare aria-hidden />
          {t("handoff.conversation")}
        </Button>
      </div>
    </article>
  );
}
