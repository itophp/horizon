import { useState, type FormEvent } from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { PageHeading } from "@/components/shared/page-heading";
import { ArrowLeft, ChevronDown, Filter, RefreshCw } from "lucide-react";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import { Skeleton } from "@/components/ui/skeleton";
import { isTransientQueryError, readQueryData } from "@/lib/query-state";
import { Input } from "@/components/ui/input";
import { runtimeRead } from "@/lib/capabilities";
import { errorText } from "@/lib/error-text";
import type {
  ApplicationRuntimeAiObservationsListInput,
  ApplicationRuntimeAiObservationsListOutput,
} from "@/api/generated/capability-ai-observations";
import { useAiKey } from "./shared";

type Filters = ApplicationRuntimeAiObservationsListInput;
const kinds = ["form", "detail", "column"] as const;
const keys = [
  "applicationId",
  "pageId",
  "componentId",
  "sceneId",
  "configurationVersion",
] as const;
export const componentObservationsCapability =
  "application.runtime.ai.observations.list";

export function ComponentObservations() {
  const { t, i18n } = useTranslation(["runtime", "admin"]);
  const [params] = useSearchParams();
  const kind = kinds.find((value) => value === params.get("componentKind"));
  const filters: Filters = kind ? { componentKind: kind } : {};
  for (const key of keys) {
    const value = params.get(key)?.trim();
    const limit = key === "applicationId" || key === "pageId" ? 100 : 200;
    if (value && value.length <= limit) filters[key] = value;
  }
  const scope = useAiKey("component-observations");
  const observations = useQuery({
    queryKey: [...scope, filters],
    retry: false,
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, async () => {
        const result = await runtimeRead(
          componentObservationsCapability,
          filters,
          signal,
        );
        return (result as ApplicationRuntimeAiObservationsListOutput).items;
      }),
  });
  // Only the current query can retain a result after a temporary read error.
  const showResults =
    observations.data != null &&
    (observations.isSuccess || isTransientQueryError(observations.error));
  const items = showResults ? (observations.data ?? []) : [];
  const durations = items
    .filter((item) => item.status === "succeeded" || item.status === "failed")
    .map((item) => item.durationMs)
    .sort((a, b) => a - b);
  const p95 = durations[Math.ceil(durations.length * 0.95) - 1];
  const measured = items.filter(
    (item) =>
      item.promptTokens !== undefined && item.completionTokens !== undefined,
  );
  const tokens = measured.reduce(
    (sum, item) =>
      sum + (item.promptTokens ?? 0) + (item.completionTokens ?? 0),
    0,
  );
  const failed = items.filter((item) => item.status === "failed").length;
  const formatDate = new Intl.DateTimeFormat(i18n.resolvedLanguage, {
    dateStyle: "short",
    timeStyle: "medium",
  });
  const formatNumber = new Intl.NumberFormat(i18n.resolvedLanguage);
  const failureRate = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: "percent",
  }).format(items.length ? failed / items.length : 0);

  return (
    <div className="grid gap-4">
      <PageHeading title={t("ai.observations.title")}>
        <Button
          variant="outline"
          nativeButton={false}
          render={<Link to="/ai" />}
        >
          <ArrowLeft aria-hidden />
          {t("ai.observations.back")}
        </Button>
      </PageHeading>
      <ObservationFilters key={JSON.stringify(scope)} filters={filters} />
      {showResults && (
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm">
          <span>{t("ai.observations.total", { count: items.length })}</span>
          <span>
            {t("ai.observations.failures", {
              count: failed,
              rate: failureRate,
            })}
          </span>
          {p95 !== undefined && (
            <span>
              {t("ai.observations.p95", { ms: formatNumber.format(p95) })}
            </span>
          )}
          {measured.length > 0 && (
            <span>
              {t("ai.observations.tokens", {
                count: measured.length,
                tokens: formatNumber.format(tokens),
              })}
            </span>
          )}
        </div>
      )}
      {observations.isPending && (
        <div role="status" className="grid gap-4">
          <span className="sr-only">{t("ai.running")}</span>
          <div
            aria-hidden
            className="flex flex-wrap items-center gap-x-6 gap-y-2"
          >
            <Skeleton className="h-5 w-44 animate-none" />
            <Skeleton className="h-5 w-32 animate-none" />
            <Skeleton className="h-5 w-24 animate-none" />
          </div>
          {Array.from({ length: 4 }, (_, index) => (
            <Skeleton
              key={index}
              aria-hidden
              className="h-14 w-full animate-none"
            />
          ))}
        </div>
      )}
      {observations.isError && (
        <Alert
          variant="destructive"
          className="flex flex-wrap items-center gap-2"
        >
          <AlertTitle>{t("ai.observations.loadFailed")}</AlertTitle>
          <AlertDescription>
            {errorText(observations.error, t)}
          </AlertDescription>
          <Button
            type="button"
            variant="ghost"
            onClick={() => void observations.refetch()}
          >
            <RefreshCw aria-hidden />
            {t("ai.retry")}
          </Button>
        </Alert>
      )}
      {observations.isSuccess && showResults && !items.length && (
        <Empty>
          <EmptyDescription>{t("ai.observations.empty")}</EmptyDescription>
        </Empty>
      )}
      {items.map((item) => (
        <Collapsible key={item.invocationId} className="rounded-lg border p-3">
          <CollapsibleTrigger
            render={<Button type="button" variant="ghost" />}
            className="h-auto w-full justify-between whitespace-normal text-start break-all [&[aria-expanded=true]>svg]:rotate-180"
          >
            {t("ai.observations.summary", {
              application: item.applicationId,
              component: item.componentId,
              outcome: t(`ai.observations.${item.outcome}`),
              date: formatDate.format(new Date(item.createdAt)),
              duration: t("ai.observations.duration", {
                ms: formatNumber.format(item.durationMs),
              }),
            })}
            <ChevronDown aria-hidden />
          </CollapsibleTrigger>
          <CollapsibleContent>
            <dl className="mt-3 grid grid-cols-[max-content_minmax(0,1fr)] gap-x-3 gap-y-1 break-all text-sm">
              <dt>{t("ai.observations.pageId")}</dt>
              <dd>
                {t("ai.observations.location", {
                  page: item.pageId,
                  scene: item.sceneId,
                })}
              </dd>
              <dt>{t("ai.observations.call")}</dt>
              <dd>{item.invocationId}</dd>
              <dt>{t("ai.observations.trace")}</dt>
              <dd>{item.traceId}</dd>
              <dt>{t("ai.observations.configuration")}</dt>
              <dd>{item.configurationVersion}</dd>
              {item.model && (
                <>
                  <dt>{t("ai.observations.model")}</dt>
                  <dd>
                    {t("ai.observations.modelRevision", {
                      model: item.model,
                      revision: item.modelConfiguration,
                    })}
                  </dd>
                </>
              )}
              {item.errorCode && (
                <>
                  <dt>{t("ai.observations.error")}</dt>
                  <dd>
                    {t("ai.observations.errorDetail", {
                      phase: t(
                        item.phase === "model"
                          ? "ai.observations.modelPhase"
                          : `ai.observations.${item.phase}`,
                      ),
                      code: item.errorCode,
                    })}
                  </dd>
                </>
              )}
              {item.componentKind === "form" && (
                <>
                  <dt>{t("ai.observations.adoption")}</dt>
                  <dd>{t("ai.observations.adoptionCounts", item)}</dd>
                </>
              )}
              {item.rating && (
                <>
                  <dt>{t("ai.observations.rating")}</dt>
                  <dd>
                    {item.reason
                      ? t("ai.observations.ratingDetail", {
                          rating: t(`ai.feedback.${item.rating}`),
                          reason: t(`ai.feedback.${item.reason}`),
                        })
                      : t(`ai.feedback.${item.rating}`)}
                  </dd>
                </>
              )}
            </dl>
          </CollapsibleContent>
        </Collapsible>
      ))}
    </div>
  );
}

// Keep edits local so a keypress does not rerender every expanded run.
function ObservationFilters({ filters }: { filters: Filters }) {
  const { t } = useTranslation("runtime");
  const [params, setParams] = useSearchParams();
  const source = useLocation().key;
  const [applied, setApplied] = useState(source);
  const [draft, setDraft] = useState(filters);
  if (source !== applied) {
    setApplied(source);
    setDraft(filters);
  }

  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const next = new URLSearchParams(params);
    for (const key of ["componentKind", ...keys] as const) {
      const value = draft[key]?.trim();
      if (value) next.set(key, value);
      else next.delete(key);
    }
    setParams(next);
  }

  return (
    <form onSubmit={filter} className="flex flex-wrap items-end gap-3">
      <div className="grid gap-1 text-sm">
        <span>{t("ai.observations.kind")}</span>
        <ChoiceSelect
          aria-label={t("ai.observations.kind")}
          name="componentKind"
          value={draft.componentKind ?? "all"}
          onChange={(value) =>
            setDraft({
              ...draft,
              componentKind: kinds.find((kind) => kind === value),
            })
          }
          options={[
            { value: "all", label: t("ai.observations.all") },
            ...kinds.map((kind) => ({
              value: kind,
              label: t(`ai.observations.${kind}`),
            })),
          ]}
        />
      </div>
      {keys.map((key) => (
        <label key={key} className="grid w-full gap-1 text-sm sm:w-auto">
          {t(`ai.observations.${key}`)}
          <Input
            name={key}
            value={draft[key] ?? ""}
            onChange={(event) =>
              setDraft({ ...draft, [key]: event.currentTarget.value })
            }
            maxLength={key === "applicationId" || key === "pageId" ? 100 : 200}
          />
        </label>
      ))}
      <Button type="submit" variant="outline">
        <Filter aria-hidden />
        {t("ai.observations.filter")}
      </Button>
    </form>
  );
}
