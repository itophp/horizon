import type { UsageResult } from "./usage-result";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { ChevronRight } from "lucide-react";
import { Link } from "react-router";
import type {
  AiUsageSummaryInput,
  AiUsageListOutput,
  AiUsageGetOutput,
} from "@/api/generated/capability-ai-config";
import { Button } from "@/components/ui/button";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";
import {
  cacheUsageColumns,
  requestCacheUsage,
  usageRateFormat,
} from "./cache-usage";
import { Pager, QueryState, UsageCard, usageTableProps } from "./controls";

type Range = AiUsageSummaryInput;
const pageSize = 30;
type RequestViewProps = {
  base: Range;
  formatTime: (value: string) => string;
  format: (value: number) => string;
  agentLabel?: (id?: string) => string;
};

function useRequestKey() {
  const session = useSession();
  return useAiKey(
    "usage-requests",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
}

export function UsageRequests(props: RequestViewProps) {
  const { base } = props;
  const key = useRequestKey();
  const [sort, setSort] = useState(base.runRef ? "sequence" : "time");
  const [cursors, setCursors] = useState<string[]>([]);
  const cursor = cursors.at(-1);
  const list = useQuery({
    queryKey: [...key, base, sort, cursor],
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.list",
        { ...base, limit: pageSize, cursor, sort },
        signal,
      )) as AiUsageListOutput,
  });
  return (
    <UsageRequestList
      {...props}
      list={list}
      sort={sort}
      cursors={cursors}
      setSort={(value) => {
        setSort(value);
        setCursors([]);
      }}
      setCursors={setCursors}
    />
  );
}

export function UsageRequestList({
  base,
  formatTime,
  format,
  agentLabel,
  list,
  sort,
  cursors,
  setSort,
  setCursors,
}: RequestViewProps & {
  list: UsageResult<AiUsageListOutput>;
  sort: string;
  cursors: string[];
  setSort: (sort: string) => void;
  setCursors: (cursors: string[]) => void;
}) {
  const { t, i18n } = useTranslation("ai");
  const session = useSession();
  const key = useRequestKey();
  const scope = JSON.stringify([key, base, sort, cursors]);
  const [selection, setSelection] = useState<{ scope: string; id: string }>();
  const selected =
    selection?.scope === scope && session.permissions.includes("ai.usage.get")
      ? selection.id
      : undefined;
  if (selection && !selected) setSelection(undefined);
  const detail = useQuery({
    queryKey: [...key, "detail", base, selected],
    enabled: !!selected,
    queryFn: async ({ signal }) =>
      (await runtimeRead(
        "ai.usage.get",
        { ...base, id: selected },
        signal,
      )) as AiUsageGetOutput,
  });
  const text = (label: string) => t(`usage.${label}`);
  const unknown = text("unknown");
  const token = (value: number | undefined) =>
    value === undefined ? unknown : format(value);
  const rateFormat = usageRateFormat(i18n.resolvedLanguage);
  const rate = (value: number | undefined) =>
    value === undefined ? unknown : rateFormat.format(value);
  const origin = (value: string) =>
    t(`usage.origins.${value}`, { defaultValue: value || unknown });
  const status = (value: string) =>
    t(`usage.statuses.${value}`, { defaultValue: value || unknown });
  const detailRow = selected && detail.isSuccess ? detail.data : undefined;
  const detailCache = detailRow && requestCacheUsage(detailRow);
  const rows = (list.data?.items ?? []).map((row) => ({
    ...row,
    ...requestCacheUsage(row),
  }));
  return (
    <>
      {list.isError ? (
        <UsageCard>
          <QueryState
            loading={list.isLoading}
            error={list.isError}
            retry={() => void list.refetch()}
          />
        </UsageCard>
      ) : (
        <TablePanelComponent
          dataRefreshing={list.isLoading}
          footer={
            (list.isLoading || cursors.length > 0 || rows.length > 0) && (
              <Pager
                loading={list.isLoading}
                page={cursors.length}
                next={!!list.data?.nextCursor}
                onPage={(page) => {
                  if (page < cursors.length) setCursors(cursors.slice(0, page));
                  else if (list.data?.nextCursor)
                    setCursors([...cursors, list.data.nextCursor]);
                }}
              />
            )
          }
          {...usageTableProps({
            rows,
            openField: "firstAt",
            onOpenRow: session.permissions.includes("ai.usage.get")
              ? (row) => setSelection({ scope, id: row.id })
              : undefined,
            columns: [
              {
                field: "firstAt",
                cell: (row) => formatTime(row.startedAt),
              },
              {
                field: "agent",
                cell: (row) =>
                  agentLabel?.(row.agent) ??
                  text(row.agent ? "unknown" : "unattributed"),
              },
              { field: "version", cell: (row) => row.version || unknown },
              { field: "origin", cell: (row) => origin(row.origin) },
              { field: "scene", cell: (row) => row.scene || unknown },
              { field: "provider", cell: (row) => row.provider || unknown },
              { field: "model", cell: (row) => row.model || unknown },
              { field: "input", cell: (row) => token(row.inputTokens) },
              ...cacheUsageColumns(token, rate),
              { field: "output", cell: (row) => token(row.outputTokens) },
              { field: "total", cell: (row) => token(row.totalTokens) },
              {
                field: "duration",
                cell: (row) =>
                  row.durationMs === undefined
                    ? unknown
                    : t("usage.durationValue", {
                        value: format(row.durationMs),
                      }),
              },
              { field: "status", cell: (row) => status(row.status) },
              {
                field: "usageStatus",
                prefixKey: "ai:usage.statuses.",
                cell: (row) => row.usageStatus || "unknown",
              },
            ],
          })}
        >
          <div className="toolbar-right ml-auto">
            <ChoiceSelect
              className="toolbar-select"
              aria-label={text("sort")}
              value={sort}
              options={[
                { value: "sequence", label: text("requestOrder") },
                { value: "time", label: text("recent") },
                { value: "tokens", label: text("largest") },
              ]}
              onChange={setSort}
            />
          </div>
        </TablePanelComponent>
      )}
      <Sheet
        open={!!selected}
        onOpenChange={(open) => {
          if (!open) setSelection(undefined);
        }}
      >
        <SheetContent className="overflow-y-auto">
          <SheetHeader>
            <SheetTitle>{text("detail")}</SheetTitle>
            <SheetDescription>{text("detailDescription")}</SheetDescription>
          </SheetHeader>
          <div className="px-4 pb-4">
            <QueryState
              loading={detail.isLoading}
              error={detail.isError}
              retry={() => void detail.refetch()}
            />
            {detailRow?.sessionRef && (
              <Button
                variant="outline"
                className="my-3"
                nativeButton={false}
                render={
                  <Link
                    to={
                      "/ai?" +
                      new URLSearchParams({ session: detailRow?.sessionRef })
                    }
                  />
                }
              >
                <ChevronRight aria-hidden />
                {text("openRun")}
              </Button>
            )}
            {detailRow && (
              <dl className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-3 text-sm">
                {[
                  ["requestID", detailRow.id],
                  [
                    "agent",
                    agentLabel?.(detailRow.agent) ??
                      text(detailRow.agent ? "unknown" : "unattributed"),
                  ],
                  ["version", detailRow.version],
                  ["firstAt", formatTime(detailRow.startedAt)],
                  [
                    "finishedAt",
                    detailRow.finishedAt
                      ? formatTime(detailRow.finishedAt)
                      : undefined,
                  ],
                  ["origin", origin(detailRow.origin)],
                  ["scene", detailRow.scene],
                  ["provider", detailRow.provider],
                  ["model", detailRow.model],
                  ["input", token(detailRow.inputTokens)],
                  ["cached", token(detailRow.cachedTokens)],
                  ["uncached", token(detailCache?.uncachedTokens)],
                  ["cacheRate", rate(detailCache?.cacheRate)],
                  ["output", token(detailRow.outputTokens)],
                  ["total", token(detailRow.totalTokens)],
                  ["reasoning", token(detailRow.reasoningTokens)],
                  ["status", status(detailRow.status)],
                  ["usageStatus", status(detailRow.usageStatus)],
                  ["httpStatus", detailRow.httpStatus],
                  ["runRef", detailRow.runRef],
                  ["invocation", detailRow.invocationId],
                  ["modelConfig", detailRow.modelConfiguration],
                ].map(([label, value]) => (
                  <div key={label} className="contents">
                    <dt className="text-muted-foreground">
                      {text(String(label))}
                    </dt>
                    <dd className="min-w-0 break-all">{value || unknown}</dd>
                  </div>
                ))}
              </dl>
            )}
          </div>
        </SheetContent>
      </Sheet>
    </>
  );
}
