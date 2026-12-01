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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { NativeSelectOption } from "@/components/ui/native-select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";
import { Pager, QueryState, SelectField } from "./controls";

type Range = AiUsageSummaryInput;
const pageSize = 30;
export function UsageRequests({
  base,
  formatTime,
  format,
}: {
  base: Range;
  formatTime: (value: string) => string;
  format: (value: number) => string;
}) {
  const { t } = useTranslation("ai");
  const session = useSession();
  const key = useAiKey(
    "usage-requests",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  const [sort, setSort] = useState(base.runRef ? "sequence" : "time");
  const [cursors, setCursors] = useState<string[]>([]);
  const [selected, setSelected] = useState<string>();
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
  const detail = useQuery({
    queryKey: [...key, "detail", base, selected],
    enabled: !!selected && session.permissions.includes("ai.usage.get"),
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
  const origin = (value: string) =>
    t(`usage.origins.${value}`, { defaultValue: value || unknown });
  const status = (value: string) =>
    t(`usage.statuses.${value}`, { defaultValue: value || unknown });
  const detailRow = detail.data;
  const rows = list.data?.items ?? [];
  return (
    <Card render={<section />}>
      <CardHeader className="flex justify-end">
        <SelectField
          label={text("sort")}
          value={sort}
          onChange={(value) => {
            setSort(value);
            setCursors([]);
          }}
        >
          <NativeSelectOption value="sequence">
            {text("requestOrder")}
          </NativeSelectOption>
          <NativeSelectOption value="time">{text("recent")}</NativeSelectOption>
          <NativeSelectOption value="tokens">
            {text("largest")}
          </NativeSelectOption>
        </SelectField>
      </CardHeader>
      <CardContent>
        <QueryState
          loading={list.isLoading}
          error={list.isError}
          empty={list.isSuccess && !rows.length}
          retry={() => void list.refetch()}
        />
        {!!rows.length && (
          <>
            <Table>
              <TableHeader>
                <TableRow>
                  {[
                    "firstAt",
                    "agent",
                    "origin",
                    "scene",
                    "provider",
                    "model",
                    "input",
                    "output",
                    "total",
                    "duration",
                    "status",
                    "usageStatus",
                  ].map((field) => (
                    <TableHead key={field}>{text(field)}</TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.id}>
                    <TableCell>
                      {session.permissions.includes("ai.usage.get") ? (
                        <Button
                          variant="link"
                          onClick={() => setSelected(row.id)}
                        >
                          {formatTime(row.startedAt)}
                        </Button>
                      ) : (
                        formatTime(row.startedAt)
                      )}
                    </TableCell>
                    <TableCell>
                      {row.agent
                        ? row.agent + (row.version ? " @" + row.version : "")
                        : text("unattributed")}
                    </TableCell>
                    <TableCell>{origin(row.origin)}</TableCell>
                    <TableCell>{row.scene || unknown}</TableCell>
                    <TableCell>{row.provider || unknown}</TableCell>
                    <TableCell>{row.model || unknown}</TableCell>
                    <TableCell className="tabular-nums">
                      {token(row.inputTokens)}
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {token(row.outputTokens)}
                    </TableCell>
                    <TableCell className="tabular-nums">
                      {token(row.totalTokens)}
                    </TableCell>
                    <TableCell>
                      {row.durationMs === undefined
                        ? unknown
                        : t("usage.durationValue", {
                            value: format(row.durationMs),
                          })}
                    </TableCell>
                    <TableCell>{status(row.status)}</TableCell>
                    <TableCell>
                      <Badge variant="secondary">
                        {status(row.usageStatus)}
                      </Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            <Pager
              page={cursors.length}
              next={!!list.data?.nextCursor}
              onPage={(page) => {
                if (page < cursors.length) setCursors(cursors.slice(0, page));
                else if (list.data?.nextCursor)
                  setCursors([...cursors, list.data.nextCursor]);
              }}
            />
          </>
        )}
        <Sheet
          open={!!selected}
          onOpenChange={(open) => {
            if (!open) setSelected(undefined);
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
                    ["agent", detailRow.agent || text("unattributed")],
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
                    ["output", token(detailRow.outputTokens)],
                    ["total", token(detailRow.totalTokens)],
                    ["cached", token(detailRow.cachedTokens)],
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
      </CardContent>
    </Card>
  );
}
