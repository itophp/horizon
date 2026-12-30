import { useTranslation } from "react-i18next";
import { Link, useSearchParams } from "react-router";
import { Bot, Clock, FileCheck2, Layers, Pencil } from "lucide-react";
import { ApiError } from "@/api/client/request";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardHeader, CardTitle, CardContent } from "@/components/ui/card";
import { formatMoment } from "@/lib/capability";
import { AgentLabel, Surface, useEmployeeText } from "./aiva";
import { StepExchange } from "./step-exchange";
import {
  active,
  draftUrl,
  useAccess,
  useRecords,
  home,
  type Step,
} from "./workspace-api";

export function Status({ state }: { state: string }) {
  const label = useEmployeeText();
  const variant = ["failed", "returned"].includes(state)
    ? "destructive"
    : ["succeeded", "enabled", "approved"].includes(state)
      ? "default"
      : ["running", "pending"].includes(state)
        ? "secondary"
        : "outline";
  return <Badge variant={variant}>{label("states." + state)}</Badge>;
}
export function useDuration() {
  const { i18n } = useTranslation();
  const formatter = new Intl.NumberFormat(i18n.language, {
    style: "unit",
    unit: "second",
    maximumFractionDigits: 3,
  });
  return (ms: number) => formatter.format(ms / 1000);
}

function ExecutionError({ code }: { code: string }) {
  const label = useEmployeeText();
  switch (code) {
    case "assignment_missing":
    case "assignment_duplicate":
    case "assignment_unknown":
    case "assignment_invalid":
      return <Alert variant="destructive">{label("errors." + code)}</Alert>;
    default:
      return <ErrorBanner error={new ApiError(code, 400)} />;
  }
}

export function RunPage({ id }: { id: number }) {
  const label = useEmployeeText();
  const { i18n } = useTranslation();
  const duration = useDuration();
  const [params, setParams] = useSearchParams();
  const { can, write, inspectExchange } = useAccess();
  const query = useRecords("run.get", { id });
  const run = query.data;
  if (query.error)
    return (
      <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
    );
  if (!run) return <Loading />;
  const selection = run.planned.find(
    (item) => item.ref === params.get("agent"),
  );
  const focus = (ref?: string) => {
    const next = new URLSearchParams(params);
    if (ref) next.set("agent", ref);
    else next.delete("agent");
    setParams(next);
  };
  const steps = run.steps
    .map((step, index) => ({ step, index }))
    .filter(({ step }) => !selection || step.ref === selection.ref);
  const final = run.steps.at(-1);
  return (
    <Surface
      page="detail"
      scope={{ runId: id, agentRef: selection?.ref }}
      focus={selection?.name || run.name}
    >
      <Card size="sm">
        <CardHeader>
          <div className="flex flex-wrap items-center gap-2">
            <CardTitle className="wrap-anywhere">{run.name}</CardTitle>
            <Status state={run.state} />
            <span className="text-xs text-muted-foreground">
              {label("runNumber", { number: run.id })}
            </span>
            <span className="text-xs text-muted-foreground">
              {label("revision", { value: run.revision })}
            </span>
            {can("post.list") &&
              can("post.get") &&
              write("post.save") &&
              can("agent.list") && (
                <Link
                  className={buttonVariants({
                    variant: "outline",
                    size: "sm",
                    className: "ms-auto",
                  })}
                  to={home + "?setup=" + run.postId}
                >
                  <Pencil />
                  {label("setup")}
                </Link>
              )}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>{run.role}</span>
            <span>{label("triggers." + run.trigger)}</span>
            <time dateTime={run.createdAt}>
              {formatMoment(i18n.language, run.createdAt)}
            </time>
            <Clock aria-hidden className="size-3" />
            {duration(run.elapsedMs)}
          </div>
        </CardHeader>
        <CardContent className="grid gap-2 text-sm wrap-anywhere">
          <h3 className="font-medium">{label("why")}</h3>
          <p>{run.reason}</p>
          <p className="text-muted-foreground">{run.goal}</p>
          {run.error && <ExecutionError code={run.error} />}
          {run.hasDraft ? (
            <div className="grid gap-2 rounded-lg bg-primary/5 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="font-medium">{label("final")}</h3>
                {run.review && <Status state={run.review} />}
                {can("draft.get") ? (
                  <Link
                    className={buttonVariants({
                      variant: "outline",
                      size: "sm",
                      className: "ms-auto",
                    })}
                    to={draftUrl(run.id)}
                  >
                    <FileCheck2 />
                    {label("openDraft")}
                  </Link>
                ) : (
                  <p>{label("noDraftAccess")}</p>
                )}
              </div>
              {final && (
                <p className="leading-relaxed whitespace-pre-wrap">
                  {final.output}
                </p>
              )}
            </div>
          ) : (
            <p className="text-muted-foreground" role="status">
              {label(active(run) ? "processing" : "noDraft")}
            </p>
          )}
        </CardContent>
      </Card>
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-semibold">{label("process")}</h3>
        <span className="text-xs text-muted-foreground">
          {label("participants", {
            called: run.agents.length,
            total: run.planned.length,
          })}
        </span>
        {steps.length > 0 && !inspectExchange && (
          <p className="w-full text-xs text-muted-foreground">
            {label("exchange.noAccess")}
          </p>
        )}
      </div>
      <div className="grid min-w-0 items-start gap-3 @[680px]:grid-cols-[13rem_minmax(0,1fr)]">
        <Card variant="flush" className="grid gap-1 p-2">
          <p className="px-2 py-1 text-xs text-muted-foreground">
            {label("collaboration." + run.mode)}
          </p>
          <Button
            type="button"
            variant={!selection ? "secondary" : "ghost"}
            aria-pressed={!selection}
            onClick={() => focus()}
            className="justify-start"
          >
            <Layers />
            {label("allSteps", { count: run.steps.length })}
          </Button>
          {run.planned.map((agent, index) => {
            const calls = run.steps.filter((step) => step.ref === agent.ref);
            const count = calls.length;
            return (
              <Button
                key={agent.ref}
                type="button"
                variant={selection === agent ? "secondary" : "ghost"}
                aria-pressed={selection === agent}
                onClick={() => focus(agent.ref)}
                className="h-auto justify-start py-2 text-left whitespace-normal"
              >
                <Bot />
                <span className="grid min-w-0 gap-1 wrap-anywhere">
                  <AgentLabel agent={agent} />
                  <small className="text-xs text-muted-foreground">
                    {run.mode === "main" && index === 0 && (
                      <span className="me-2">{label("team.lead")}</span>
                    )}
                    {count ? label("calls", { count }) : label("notCalled")}
                    {count > 0 && (
                      <span className="ms-2">
                        {duration(
                          calls.reduce((sum, item) => sum + item.elapsedMs, 0),
                        )}
                      </span>
                    )}
                  </small>
                </span>
              </Button>
            );
          })}
        </Card>
        <ol className="grid min-w-0 gap-3">
          {steps.length === 0 && (
            <li className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
              {label(active(run) ? "waiting" : "notCalled")}
            </li>
          )}
          {steps.map(({ step, index }) => (
            <li key={index}>
              <StepView runId={run.id} step={step} number={index + 1} />
            </li>
          ))}
        </ol>
      </div>
    </Surface>
  );
}

function StepView({
  runId,
  step,
  number,
}: {
  runId: number;
  step: Step;
  number: number;
}) {
  const label = useEmployeeText();
  const { i18n } = useTranslation();
  const duration = useDuration();
  return (
    <Card size="sm">
      <CardHeader>
        <div className="flex flex-wrap items-center gap-2">
          <span className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium">
            {number}
          </span>
          <CardTitle className="wrap-anywhere">
            <AgentLabel agent={step} />
          </CardTitle>
          <Badge variant="outline">{label("stages." + step.stage)}</Badge>
          <Status state={step.error ? "failed" : "succeeded"} />
        </div>
        <p className="flex flex-wrap gap-2 text-xs text-muted-foreground">
          <time dateTime={step.startedAt}>
            {formatMoment(i18n.language, step.startedAt)}
          </time>
          <span>{duration(step.elapsedMs)}</span>
        </p>
      </CardHeader>
      <CardContent className="grid gap-2 text-sm wrap-anywhere">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 className="text-xs font-medium text-muted-foreground">
            {label("input")}
          </h4>
          <StepExchange runId={runId} step={step} />
        </div>
        <p className="max-h-52 overflow-y-auto rounded-md bg-muted/60 p-2.5 text-xs leading-relaxed whitespace-pre-wrap">
          {step.input}
        </p>
        {step.error ? (
          <ExecutionError code={step.error} />
        ) : (
          <>
            <h4 className="text-xs font-medium text-muted-foreground">
              {label("output")}
            </h4>
            <p className="leading-relaxed whitespace-pre-wrap">{step.output}</p>
          </>
        )}
      </CardContent>
    </Card>
  );
}
