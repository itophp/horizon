import type { ReactNode } from "react";
import { ChevronRight, RotateCcw, Wrench } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import type {
  AiUsageGetOutput,
  AiUsageListOutput,
} from "@/api/generated/capability-ai-config";
import { PageControls } from "@/components/shared/page-controls";
import { Button } from "@/components/ui/button";
import {
  Message,
  MessageContent,
  MessageGroup,
  MessageHeader,
} from "@/components/ui/message";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Trace,
  TraceCollapsible,
  TraceCollapsibleContent,
  TraceCollapsibleTrigger,
  TraceIcon,
  TraceLine,
  TraceTitle,
} from "@/components/ui/trace";
import { CapabilityCalls } from "./capability-calls";
import { QueryState } from "./controls";
import type { UsageResult } from "./usage-result";

type Exchange = NonNullable<AiUsageGetOutput["trace"]>;

function Messages({ messages }: { messages: Exchange["request"] }) {
  const { t } = useTranslation("ai");
  return (
    <MessageGroup className="max-h-[38vh] gap-0 divide-y overflow-y-auto rounded-lg border bg-muted/30">
      {messages.map((message, index) => (
        <Message key={index} className="p-3">
          <MessageContent className="gap-1.5">
            <MessageHeader className="gap-2 px-0 wrap-anywhere">
              {t(`usage.exchange.roles.${message.role}`, {
                defaultValue: message.role,
              })}
              {message.toolCallId && <code>{message.toolCallId}</code>}
            </MessageHeader>
            {message.content && (
              <pre className="font-sans text-sm leading-relaxed wrap-anywhere whitespace-pre-wrap">
                {message.content}
              </pre>
            )}
            {message.redacted && (
              <p className="text-xs text-muted-foreground">
                {t("usage.exchange.redacted")}
              </p>
            )}
            {message.toolCalls?.map((call, position) => {
              const title = (
                <TraceLine>
                  <TraceIcon>
                    <Wrench />
                  </TraceIcon>
                  <TraceTitle className="wrap-anywhere whitespace-normal">
                    {t("usage.exchange.toolCall", { name: call.name })}
                  </TraceTitle>
                </TraceLine>
              );
              return (
                <Trace key={call.id ?? position}>
                  {call.id || call.arguments ? (
                    <TraceCollapsible>
                      <TraceCollapsibleTrigger>{title}</TraceCollapsibleTrigger>
                      <TraceCollapsibleContent className="grid gap-2 wrap-anywhere">
                        {call.id && <code className="text-xs">{call.id}</code>}
                        {call.arguments && (
                          <pre className="text-xs whitespace-pre-wrap">
                            {call.arguments}
                          </pre>
                        )}
                      </TraceCollapsibleContent>
                    </TraceCollapsible>
                  ) : (
                    title
                  )}
                </Trace>
              );
            })}
          </MessageContent>
        </Message>
      ))}
    </MessageGroup>
  );
}

export function RequestExchange({
  row,
  retry,
  callsOnly,
}: {
  row: AiUsageGetOutput;
  retry: () => void;
  callsOnly?: boolean;
}) {
  const { t } = useTranslation("ai");
  const { trace, traceStatus } = row;
  if (traceStatus !== "available" && traceStatus !== "error")
    return (
      <p className="text-muted-foreground">
        {t(
          `usage.${callsOnly ? "calls" : "exchange"}.${traceStatus ?? "restricted"}`,
        )}
      </p>
    );
  if (traceStatus === "error" || !trace)
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center gap-2 text-destructive"
      >
        {t(callsOnly ? "usage.calls.error" : "usage.exchange.error")}
        <Button variant="outline" size="sm" onClick={retry}>
          <RotateCcw aria-hidden />
          {t("usage.retry")}
        </Button>
      </div>
    );
  return (
    <>
      {trace.partial && (!callsOnly || !!trace.capabilityCalls?.length) && (
        <p role="status" className="text-muted-foreground">
          {t("usage.exchange.partial")}
        </p>
      )}
      {!callsOnly &&
        (["request", "response"] as const).map((direction) => (
          <section key={direction} className="grid min-w-0 gap-2">
            <h3 className="font-medium">{t(`usage.exchange.${direction}`)}</h3>
            {trace[direction].length ? (
              <Messages messages={trace[direction]} />
            ) : (
              <p className="text-muted-foreground">
                {direction === "request"
                  ? t("usage.exchange.noRequest")
                  : t("usage.exchange.noResponse")}
              </p>
            )}
          </section>
        ))}
      <section className="grid min-w-0 gap-2">
        {!callsOnly && (
          <h3 className="font-medium">{t("usage.calls.title")}</h3>
        )}
        <CapabilityCalls trace={trace} />
      </section>
    </>
  );
}

export function RequestSheet({
  selected,
  onSelect,
  sequence,
  detail,
  children,
}: {
  selected?: string;
  onSelect: (id?: string) => void;
  sequence: AiUsageListOutput["items"];
  detail: UsageResult<AiUsageGetOutput>;
  children: ReactNode;
}) {
  const { t } = useTranslation("ai");
  const index = sequence.findIndex((row) => row.id === selected);
  const row = detail.isSuccess ? detail.data : undefined;
  const retry = () => void detail.refetch();
  return (
    <Sheet
      open={!!selected}
      onOpenChange={(open) => {
        if (!open) onSelect();
      }}
    >
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-2xl">
        <SheetHeader className="gap-1 border-b pr-12">
          <SheetTitle>{t("usage.detail")}</SheetTitle>
          <SheetDescription>{t("usage.detailDescription")}</SheetDescription>
          {sequence.length > 1 && index >= 0 && (
            <PageControls
              compact
              label={t("usage.requestOrder")}
              summary={t("usage.exchange.position", {
                position: index + 1,
                total: sequence.length,
              })}
              previous={{
                label: t("usage.exchange.previous"),
                disabled: index === 0,
                onClick: () => onSelect(sequence[index - 1].id),
              }}
              next={{
                label: t("usage.exchange.next"),
                disabled: index === sequence.length - 1,
                onClick: () => onSelect(sequence[index + 1].id),
              }}
            />
          )}
        </SheetHeader>
        <div key={selected} className="grid min-h-0 gap-4 overflow-y-auto p-4">
          <QueryState
            loading={detail.isLoading}
            error={detail.isError}
            retry={retry}
          />
          {row && (
            <>
              <RequestExchange row={row} retry={retry} />
              {row.sessionRef && (
                <Button
                  variant="outline"
                  className="justify-self-start"
                  nativeButton={false}
                  render={
                    <Link
                      to={
                        "/ai?" +
                        new URLSearchParams({ session: row.sessionRef })
                      }
                    />
                  }
                >
                  <ChevronRight aria-hidden />
                  {t("usage.openRun")}
                </Button>
              )}
              <h3 className="border-t pt-4 font-medium">
                {t("usage.exchange.metadata")}
              </h3>
              {children}
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}
