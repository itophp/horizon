import { useState } from "react";
import { PageControls } from "@/components/shared/page-controls";
import { Inbox, Send } from "lucide-react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { ShortDate } from "@/features/identity/shared";
import type { MailMessageListItem } from "@/lib/capabilities";
import { MailAnalysis } from "./mail-analysis";
import type { ComponentRendererProps } from "./component-registry";

type MessagePage = {
  items: MailMessageListItem[];
  total: number;
  page: number;
  pageSize: number;
};

export function MailMessageList({
  data,
  dataRefreshing,
  props,
  readOnly,
  events,
  emit,
}: ComponentRendererProps) {
  const { t } = useTranslation("mail");
  const [params] = useSearchParams();
  const folder = props.folder === "sent" ? "sent" : "inbox";
  const page = data as MessagePage | null;
  const items = page?.items ?? [];
  const [rowCount, setRowCount] = useState(items.length);
  if (!dataRefreshing && rowCount !== items.length) setRowCount(items.length);
  const total = page?.total ?? 0;
  const current = page?.page ?? 1;
  const size = page?.pageSize ?? 50;
  const canGoBack = current > 1;
  const canGoForward = current * size < total;
  function pageHref(nextPage: number) {
    const next = new URLSearchParams(params);
    if (nextPage > 1) next.set("page", String(nextPage));
    else next.delete("page");
    return { search: next.toString() };
  }

  const canRecommend =
    !readOnly &&
    !params.has("mailboxId") &&
    folder === "inbox" &&
    events?.includes("recommend");
  const pagination =
    total > 0 || canGoBack || dataRefreshing ? (
      <PageControls
        label={t("message.pagination")}
        className={`mx-0 ms-auto w-auto shrink-0 flex-nowrap items-center gap-2 [&>span]:truncate [&>ul]:shrink-0 ${canRecommend ? "max-w-[45%]" : "max-w-full"}`}
        compact
        summary={
          dataRefreshing
            ? t("admin:feedback.loading")
            : items.length
              ? t("message.range", {
                  start: (current - 1) * size + 1,
                  end: (current - 1) * size + items.length,
                  total,
                })
              : undefined
        }
        previous={{
          label: t("message.previousPage"),
          disabled: !canGoBack || dataRefreshing,
          to: pageHref(current - 1),
        }}
        next={{
          label: t("message.nextPage"),
          disabled: !canGoForward || dataRefreshing,
          to: pageHref(current + 1),
        }}
      />
    ) : null;

  const EmptyIcon = folder === "sent" ? Send : Inbox;
  return (
    <Card
      render={<section />}
      variant="flush"
      className="overflow-hidden"
      aria-label={t(folder === "sent" ? "sent" : "inbox")}
      aria-busy={dataRefreshing || undefined}
    >
      {(canRecommend || pagination) && (
        <div
          className={`border-b border-border px-3 ${canRecommend ? "py-3" : "py-1"}`}
        >
          {canRecommend ? (
            <MailAnalysis
              event="recommend"
              emit={emit}
              pagination={pagination}
            />
          ) : (
            pagination
          )}
        </div>
      )}
      {dataRefreshing ? (
        <div aria-hidden="true" className="divide-y divide-border">
          {Array.from({ length: rowCount || 6 }, (_, index) => (
            <div
              key={index}
              className="flex min-h-10 items-center gap-3 px-3.5"
            >
              <Skeleton className="h-4 w-1/5" />
              <Skeleton className="h-4 w-2/3" />
            </div>
          ))}
        </div>
      ) : items.length > 0 ? (
        <ul className="divide-y divide-border">
          {items.map((message) => {
            const unread = folder === "inbox" && !message.read;
            const subject = message.subject || t("message.noSubject");
            return (
              <li key={message.id}>
                <Button
                  variant="ghost"
                  className="mail-list-row"
                  type="button"
                  data-unread={unread || undefined}
                  disabled={readOnly || dataRefreshing}
                  aria-label={subject}
                  aria-describedby={`mail-row-${message.id}`}
                  onClick={() => void emit("open", { id: message.id })}
                >
                  {folder === "inbox" && (
                    <span className="mail-row-marker" aria-hidden="true" />
                  )}
                  <span className="mail-row-sender">
                    {message.from || t("message.unknownSender")}
                  </span>
                  <span className="mail-row-copy">
                    <span className="mail-row-subject">{subject}</span>
                    {message.snippet && (
                      <span className="mail-row-snippet">
                        {message.snippet}
                      </span>
                    )}
                  </span>
                  <span className="mail-row-meta" id={`mail-row-${message.id}`}>
                    <ShortDate value={message.occurredAt} />
                    {folder === "inbox" &&
                      (unread ? (
                        <Badge
                          variant="secondary"
                          className="mail-unread-badge"
                        >
                          {t("message.readState.false")}
                        </Badge>
                      ) : (
                        <span>{t("message.readState.true")}</span>
                      ))}
                  </span>
                </Button>
              </li>
            );
          })}
        </ul>
      ) : (
        <div className="grid justify-items-center gap-3 px-6 py-12 text-sm text-muted-foreground">
          <EmptyIcon aria-hidden className="size-6" />
          <p>{t(folder === "sent" ? "emptySent" : "emptyInbox")}</p>
        </div>
      )}
    </Card>
  );
}
