import type { ReactNode } from "react";
import { Wrench } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet";
import { formatMoment } from "@/lib/capability";
import { useAiKey } from "../shared";
import { QueryState } from "./controls";
import {
  useRequestDetail,
  useRequestSequence,
  type RequestRange,
  type Sequence,
} from "./request-sequence";
import { RequestExchange } from "./request-sheet";

function RequestCalls({
  range,
  request,
  position,
}: {
  range: RequestRange;
  request: Sequence[number];
  position: number;
}) {
  const { t, i18n } = useTranslation("ai");
  const detail = useRequestDetail(range, request.id);
  const retry = () => void detail.refetch();
  return (
    <section className="grid min-w-0 gap-2 py-4 wrap-anywhere">
      <h3 className="flex flex-wrap items-center gap-2 font-medium">
        {t("usage.calls.request", { position })}
        <span>{t("usage.purposes." + (request.purpose ?? "unrecorded"))}</span>
        <time
          dateTime={request.startedAt}
          className="text-xs font-normal text-muted-foreground"
        >
          {formatMoment(i18n.language, request.startedAt)}
        </time>
      </h3>
      <p className="text-xs text-muted-foreground">
        {t("usage.requestID")} <code>{request.id}</code>
      </p>
      {detail.isError ? (
        <ErrorBanner error={detail.error} onRetry={retry} />
      ) : (
        <QueryState loading={detail.isLoading} error={false} retry={retry} />
      )}
      {detail.isSuccess && (
        <RequestExchange callsOnly row={detail.data} retry={retry} />
      )}
    </section>
  );
}

function Requests({ range }: { range: RequestRange }) {
  const { t } = useTranslation("ai");
  const list = useRequestSequence(range, "calls");
  if (list.isError)
    return (
      <ErrorBanner error={list.error} onRetry={() => void list.refetch()} />
    );
  if (!list.isSuccess)
    return (
      <QueryState
        loading={list.isLoading}
        error={false}
        retry={() => void list.refetch()}
      />
    );
  if (!list.data.length)
    return (
      <p role="status" className="py-4 text-muted-foreground">
        {t("usage.calls.noRequests")}
      </p>
    );
  return list.data.map((request, index) => (
    <RequestCalls
      key={request.id}
      range={range}
      request={request}
      position={index + 1}
    />
  ));
}

export function CapabilityCallsButton({
  range,
  context,
}: {
  range: RequestRange;
  context?: ReactNode;
}) {
  const { t } = useTranslation("ai");
  const scope = useAiKey("usage-sequence");
  return (
    <Sheet key={JSON.stringify([scope, range])}>
      <SheetTrigger
        render={<Button type="button" variant="outline" size="sm" />}
      >
        <Wrench />
        {t("usage.calls.title")}
      </SheetTrigger>
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl">
        <SheetHeader className="gap-1 border-b pr-12">
          <SheetTitle>{t("usage.calls.title")}</SheetTitle>
          <SheetDescription>{t("usage.detailDescription")}</SheetDescription>
          {context && (
            <div className="flex flex-wrap gap-2 text-sm wrap-anywhere">
              {context}
            </div>
          )}
        </SheetHeader>
        <div className="min-h-0 divide-y overflow-y-auto px-4 text-sm">
          <Requests range={range} />
        </div>
      </SheetContent>
    </Sheet>
  );
}
