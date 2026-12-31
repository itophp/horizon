import { useState } from "react";
import { useTranslation } from "react-i18next";
import { MessagesSquare } from "lucide-react";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useAiKey } from "@/features/ai/shared";
import { CapabilityCallsButton } from "@/features/ai/usage/capability-calls-button";
import {
  useRequestDetail,
  useRequestSequence,
  type RequestRange,
} from "@/features/ai/usage/request-sequence";
import { RequestSheet } from "@/features/ai/usage/request-sheet";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { formatMoment } from "@/lib/capability";
import { AgentLabel, useEmployeeText } from "./labels";
import { useAccess, type Step } from "./workspace-api";

function stepRange(runId: number, step: Step): RequestRange {
  const [agent, agentVersion] = step.ref.split("@");
  const start = Date.parse(step.startedAt);
  // Date.parse and elapsedMs each discard a fraction of a millisecond.
  // Include both fractions before rounding the exclusive upper bound.
  const end = Math.ceil((start + step.elapsedMs + 2) / 1000) * 1000;
  return {
    scope: "own",
    runRef: `digitalEmployee:${runId}`,
    scene: `digitalEmployee.run.${step.stage}`,
    origin: "component",
    agent,
    agentVersion,
    zone: "UTC",
    from: new Date(Math.floor(start / 1000) * 1000).toISOString(),
    to: new Date(end).toISOString(),
  };
}

export function StepExchange({ runId, step }: { runId: number; step: Step }) {
  const { inspectExchange } = useAccess();
  const active = useWorkspaceActive();
  const scope = useAiKey("digital-employee-exchange");
  if (!inspectExchange || !active) return null;
  const range = stepRange(runId, step);
  return (
    <ExchangeButtons
      key={JSON.stringify([scope, range])}
      range={range}
      step={step}
    />
  );
}

function ExchangeButtons({ range, step }: { range: RequestRange; step: Step }) {
  const label = useEmployeeText();
  const [open, setOpen] = useState(false);
  const [selection, setSelection] = useState<string>();
  const list = useRequestSequence(range, open ? "messages" : undefined);
  const selected =
    open && list.isSuccess ? (selection ?? list.data[0]?.id) : undefined;
  const detail = useRequestDetail(range, selected);
  const { t, i18n } = useTranslation("ai");
  const row = detail.data;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          aria-haspopup="dialog"
          disabled={list.isFetching}
          onClick={() => (open ? void list.refetch() : setOpen(true))}
        >
          {list.isFetching ? <Spinner /> : <MessagesSquare />}
          {label("exchange.view")}
        </Button>
        <CapabilityCallsButton
          range={range}
          context={
            <>
              <AgentLabel agent={step} />
              <span>{label("stages." + step.stage)}</span>
            </>
          }
        />
      </div>
      {open && list.isError && (
        <ErrorBanner error={list.error} onRetry={() => void list.refetch()} />
      )}
      {open && list.isSuccess && !list.data.length && (
        <p role="status" className="w-full text-xs text-muted-foreground">
          {label("exchange.empty")}
        </p>
      )}
      <RequestSheet
        selected={selected}
        onSelect={(id) => {
          setSelection(id);
          if (!id) setOpen(false);
        }}
        sequence={list.data ?? []}
        detail={detail}
      >
        {row && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 wrap-anywhere">
            <dt>{t("usage.agent")}</dt>
            <dd>
              <AgentLabel agent={step} />
            </dd>
            <dt>{label("exchange.stage")}</dt>
            <dd>{label("stages." + step.stage)}</dd>
            <dt>{t("usage.model")}</dt>
            <dd>{row.model}</dd>
            <dt>{t("usage.status")}</dt>
            <dd>{t("usage.statuses." + row.status)}</dd>
            <dt>{t("usage.purpose")}</dt>
            <dd>{t("usage.purposes." + (row.purpose ?? "unrecorded"))}</dd>
            <dt>{t("usage.firstAt")}</dt>
            <dd>{formatMoment(i18n.language, row.startedAt)}</dd>
            <dt>{t("usage.requestID")}</dt>
            <dd>{row.id}</dd>
          </dl>
        )}
      </RequestSheet>
    </>
  );
}
