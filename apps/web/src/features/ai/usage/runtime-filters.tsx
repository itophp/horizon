import { useContext, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { AiUsageSummaryOutput } from "@/api/generated/capability-ai-config";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { BindingScope } from "@/features/application-runtime/protocol/layout-renderer";
import { downloadContent } from "@/features/governance/shared";
import { useSession } from "@/features/identity/auth";
import { useAiKey } from "../shared";
import { UsageCard } from "./controls";
import { UsageFilters } from "./dashboard-filters";
import { displayedDateRange } from "./dashboard-state";
import { useRuntimeUsageLocation } from "./runtime-location";

export function RuntimeUsageFilters(props: ComponentRendererProps) {
  const session = useSession();
  const identity = JSON.stringify(
    useAiKey(
      "usage-export",
      session.actingOrganizationId ?? 0,
      session.authorizationVersion ?? "",
    ),
  );
  return <UsageFilterBinding key={identity} {...props} />;
}

function UsageFilterBinding({
  emit,
  events,
  readOnly,
  dataMap,
}: ComponentRendererProps) {
  const location = useRuntimeUsageLocation();
  const { t } = useTranslation("ai");
  const [notice, setNotice] = useState<string>();
  const [pending, setPending] = useState(false);
  const active = useRef<AbortController | null>(null);
  useEffect(() => {
    return () => {
      active.current?.abort();
      active.current = null;
    };
  }, []);

  useEffect(() => {
    if (
      !readOnly &&
      JSON.stringify(location.input) !== JSON.stringify(dataMap?._usageInput)
    ) {
      void emit("change", location.input);
    }
  }, [readOnly, dataMap, location.input, emit]);

  const summaryBinding = useContext(BindingScope).summary;
  const summaryInput = summaryBinding?.providerInput;
  const matchesRange =
    summaryInput &&
    Object.entries(location.base).every(
      ([key, value]) => summaryInput[key] === value,
    );
  const summary = matchesRange
    ? (dataMap?.summary as AiUsageSummaryOutput | undefined)
    : undefined;
  async function exportCsv() {
    if (active.current || readOnly) return;
    const controller = new AbortController();
    active.current = controller;
    setPending(true);
    setNotice(undefined);
    try {
      await emit("export", location.base, {
        ephemeral: true,
        signal: controller.signal,
        onResult: (result) => {
          if (
            controller.signal.aborted ||
            !result ||
            typeof result !== "object" ||
            !("csv" in result) ||
            typeof result.csv !== "string" ||
            !("rows" in result) ||
            typeof result.rows !== "number"
          )
            return;
          downloadContent(
            `agent-usage-${location.today}.csv`,
            "\ufeff" + result.csv,
            "text/csv;charset=utf-8",
          );
          setNotice(
            t("usage.exported", { rows: location.format(result.rows) }),
          );
        },
        onError: (code) => {
          if (!controller.signal.aborted)
            setNotice(
              location.text(
                code === "ai_usage_export_too_large"
                  ? "exportLimit"
                  : "exportError",
              ),
            );
        },
      });
    } finally {
      if (active.current === controller) {
        active.current = null;
        setPending(false);
      }
    }
  }
  if (readOnly) {
    const displayed = displayedDateRange(
      location.from,
      location.to,
      location.base.zone,
    );
    return (
      <UsageCard titleKey="ai:usage.range">
        <dl className="flex flex-wrap gap-4">
          <div>
            <dt>{location.text("from")}</dt>
            <dd>{displayed.start}</dd>
          </div>
          <div>
            <dt>{location.text("to")}</dt>
            <dd>{displayed.end}</dd>
          </div>
        </dl>
      </UsageCard>
    );
  }
  return (
    <UsageFilters
      base={location.base}
      period={location.period}
      grain={location.grainSelection}
      from={location.from}
      to={location.to}
      text={location.text}
      status={location.status}
      canSelectWorkspace={summary?.workspaceAvailable === true}
      lastAt={summary?.current?.lastAt}
      formatTime={location.formatTime}
      canReset={location.params.size > 0}
      reset={() => location.setParams({})}
      update={location.changeFilters}
      exportAction={
        events?.includes("export") && location.can("export")
          ? {
              disabled: pending || !summary?.current?.requests,
              run: () => void exportCsv(),
            }
          : undefined
      }
      notice={notice}
    />
  );
}
