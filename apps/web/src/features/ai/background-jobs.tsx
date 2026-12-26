import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, ArrowRight, ChevronRight, ListChecks } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import type { AiJobStartInput } from "@/api/generated/capability-ai-config";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { aiJobList, aiJobStart } from "@/lib/capabilities";
import { formatMoment } from "@/lib/capability";
import { useAiKey } from "./shared";
import { JobDetail, pending } from "./job-detail";
import { teamAgentName } from "./team-trace";

export function useStartJob() {
  const client = useQueryClient();
  const jobsKey = useAiKey("jobs");
  const conversationsKey = useAiKey("conversations");
  const runsKey = useAiKey("runs");
  const start = useMutation({
    retry: false,
    gcTime: 0,
    mutationFn: ({ input, key }: { input: AiJobStartInput; key: string }) =>
      aiJobStart(input, key),
    onSuccess: (_, { input }) => {
      void client.invalidateQueries({ queryKey: jobsKey });
      void client.invalidateQueries({ queryKey: conversationsKey });
      void client.invalidateQueries({
        queryKey: [...runsKey, input.sessionId],
      });
    },
  });
  return {
    ...start,
    submit(input: AiJobStartInput, onSuccess: () => void) {
      const previous = start.variables;
      const key =
        start.isError &&
        previous &&
        previous.input.sessionId === input.sessionId &&
        previous.input.question === input.question &&
        previous.input.agentRef === input.agentRef
          ? previous.key
          : crypto.randomUUID();
      start.mutate({ input, key }, { onSuccess });
    },
  };
}

export function BackgroundJobs({
  onOpen,
}: {
  onOpen: (session: string) => void;
}) {
  const { t, i18n } = useTranslation("ai");
  const [params, setParams] = useSearchParams();
  const [cursors, setCursors] = useState<number[]>([]);
  const beforeId = cursors.at(-1);
  const jobId = Number(params.get("job"));
  const selected = Number.isSafeInteger(jobId) && jobId > 0;
  const list = useQuery({
    queryKey: useAiKey("jobs", "list", beforeId ?? 0),
    queryFn: ({ signal }) => aiJobList({ beforeId, limit: 20 }, signal),
    enabled: !selected,
    retry: false,
    gcTime: 0,
    refetchInterval: ({ state }) =>
      !selected &&
      !state.error &&
      state.data?.items.some((item) => pending(item.status))
        ? 5000
        : false,
  });
  const next = list.data?.nextBeforeId;
  function select(id?: number) {
    const updated = new URLSearchParams(params);
    if (id) updated.set("job", String(id));
    else updated.delete("job");
    setParams(updated, { replace: true });
  }
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) {
          const updated = new URLSearchParams(params);
          updated.delete("view");
          updated.delete("job");
          setParams(updated, { replace: true });
        }
      }}
    >
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-xl">
        <SheetHeader className="border-b pr-12">
          <SheetTitle>{t("jobs.title")}</SheetTitle>
          <SheetDescription>{t("jobs.help")}</SheetDescription>
        </SheetHeader>
        <div className="grid min-h-0 min-w-0 gap-4 overflow-y-auto p-4">
          {selected ? (
            <>
              <Button
                className="justify-self-start"
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => select()}
              >
                <ArrowLeft aria-hidden />
                {t("jobs.all")}
              </Button>
              <JobDetail key={jobId} jobId={jobId} openSession={onOpen} />
            </>
          ) : list.isPending ? (
            <Loading />
          ) : list.error ? (
            <ErrorBanner
              error={list.error}
              onRetry={() => void list.refetch()}
            />
          ) : (
            <>
              {list.data.items.length === 0 && (
                <p className="flex items-center gap-2 text-muted-foreground">
                  <ListChecks aria-hidden />
                  {t("jobs.empty")}
                </p>
              )}
              <ol className="grid min-w-0 divide-y">
                {list.data.items.map((job) => (
                  <li key={job.jobId}>
                    <Button
                      type="button"
                      variant="ghost"
                      className="h-auto w-full py-3 text-left"
                      onClick={() => select(job.jobId)}
                    >
                      <span className="grid min-w-0 flex-1 gap-1">
                        <span className="wrap-anywhere whitespace-normal">
                          {teamAgentName(
                            job.agentName,
                            job.agentRef,
                            t("usage.agentNameUnavailable"),
                          )}
                        </span>
                        <span className="text-xs font-normal text-muted-foreground">
                          {formatMoment(i18n.language, job.createdAt)}
                        </span>
                      </span>
                      <Badge variant="outline">
                        {t(`jobs.state.${job.status}`)}
                      </Badge>
                      <ChevronRight aria-hidden />
                    </Button>
                  </li>
                ))}
              </ol>
              <div className="flex flex-wrap gap-2">
                {beforeId && (
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => setCursors(cursors.slice(0, -1))}
                  >
                    <ArrowLeft aria-hidden />
                    {t("handoff.previous")}
                  </Button>
                )}
                {next && (
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => setCursors([...cursors, next])}
                  >
                    {t("handoff.next")}
                    <ArrowRight aria-hidden />
                  </Button>
                )}
              </div>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
