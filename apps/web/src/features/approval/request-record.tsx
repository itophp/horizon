import { useTranslation } from "react-i18next";
import { RefreshCw } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { ShortDate } from "@/features/identity/shared";
import { InstancePerson } from "./instance-flow";
import type { RuntimeProps } from "./runtime-actions";
import type { Box } from "./request-filters";
import { filterDateKey } from "./request-date";
export const submitted = z.object({
  instanceId: z.string(),
  title: z.string(),
  templateCode: z.string(),
  groupName: z.string(),
  externalNo: z.string(),
  submittedAt: z.string(),
  submissionStatus: z.string(),
  businessStatus: z.string(),
  syncStatus: z.string(),
  summary: z.array(z.object({ label: z.string(), value: z.string() })),
});
export const received = submitted.extend({
  applicantName: z.string(),
  applicantId: z.number(),
  myStatus: z.string(),
  firstSeenAt: z.string(),
  processedAt: z.string(),
});
const inboxDetail = received.extend({
  syncedAt: z.string(),
  actualActions: z.array(
    z.object({ status: z.string(), time: z.string(), opinion: z.string() }),
  ),
});
export const boxes = z.enum(["submitted", "pending", "processed", "cc"]);
export type Item = z.infer<typeof submitted> | z.infer<typeof received>;

export function statusKey(item: Item) {
  if (item.submissionStatus === "accepted")
    return "business." + item.businessStatus;
  return item.submissionStatus === "unknown"
    ? "feed.receiptUnknown"
    : "submission." + item.submissionStatus;
}
export function timeOf(box: Box, item: Item) {
  if (!("applicantId" in item)) return item.submittedAt;
  return box === "processed" ? item.processedAt : item.firstSeenAt;
}

export function RequestHeading({ item }: { item: Item }) {
  const { t } = useTranslation("approval");
  const key = statusKey(item);
  const failed = key === "business.rejected" || key === "submission.failed";
  const successful = key === "business.approved" || key === "business.paid";
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <strong className="min-w-0 font-semibold wrap-anywhere">
        {"applicantName" in item
          ? t("feed.name", {
              name: item.applicantName || t("unknownPerson"),
              title: item.title,
            })
          : item.title}
      </strong>
      <Badge
        variant={failed ? "destructive" : "secondary"}
        className={
          successful
            ? "bg-emerald-600/10 text-emerald-700 dark:text-emerald-300"
            : key === "business.pending"
              ? "bg-sky-600/10 text-sky-800 dark:text-sky-200"
              : undefined
        }
      >
        {t(key)}
      </Badge>
      {item.submissionStatus === "accepted" && item.syncStatus !== "synced" && (
        <span className="text-xs text-muted-foreground">
          {t(`sync.${item.syncStatus}`)}
        </span>
      )}
    </div>
  );
}

export function Summary({
  item,
  compact = false,
}: {
  item: Item;
  compact?: boolean;
}) {
  return (
    item.summary.length > 0 && (
      <dl className="grid min-w-0 gap-1 text-sm text-muted-foreground">
        {item.summary.map(({ label, value }, index) => (
          <div key={index} className="flex min-w-0 gap-2">
            <dt className="max-w-[40%] shrink-0 wrap-anywhere">{label}</dt>
            <dd
              className={
                compact
                  ? "line-clamp-2 wrap-anywhere"
                  : "whitespace-pre-wrap wrap-anywhere"
              }
            >
              {value}
            </dd>
          </div>
        ))}
      </dl>
    )
  );
}

export function Refresh({ runtime }: { runtime: RuntimeProps }) {
  const { t } = useTranslation("approval");
  return (
    !runtime.readOnly &&
    runtime.events?.includes("reload") && (
      <Button
        size="icon-sm"
        type="button"
        variant="ghost"
        disabled={runtime.dataRefreshing}
        aria-label={t("reloadList")}
        title={t("reloadList")}
        onClick={() => void runtime.emit("reload")}
      >
        <RefreshCw
          className={runtime.dataRefreshing ? "animate-spin" : undefined}
        />
      </Button>
    )
  );
}

export function ApprovalInboxDetail(runtime: RuntimeProps) {
  const { t } = useTranslation("approval");
  const box = boxes.parse(runtime.props.box);
  const parsed = inboxDetail.safeParse(runtime.data);
  if (!parsed.success)
    return runtime.data == null ? (
      <p role="status">{t("busy")}</p>
    ) : (
      <p role="alert">{t("invalid")}</p>
    );
  const item = parsed.data;
  const at = timeOf(box, item);
  return (
    <section className="mx-auto w-full max-w-[920px] space-y-5 pb-12 text-sm">
      <div className="space-y-4 rounded-xl border bg-card p-5">
        <header className="flex items-center justify-between gap-2">
          <RequestHeading item={item} />
          <Refresh runtime={runtime} />
        </header>
        <dl className="grid gap-3 sm:grid-cols-2 [&_dt]:mb-1 [&_dt]:text-xs [&_dt]:text-muted-foreground">
          <div>
            <dt>{t("applicant")}</dt>
            <dd>
              <InstancePerson name={item.applicantName || t("unknownPerson")} />
            </dd>
          </div>
          <div>
            <dt>{t("externalNo")}</dt>
            <dd className="wrap-anywhere">{item.externalNo}</dd>
          </div>
          <div>
            <dt>{t("submittedAt")}</dt>
            <dd>
              <ShortDate value={item.submittedAt} />
            </dd>
          </div>
          <div>
            <dt>{t(filterDateKey(box))}</dt>
            <dd>{at ? <ShortDate value={at} /> : t("feed.unrecorded")}</dd>
          </div>
        </dl>
        <Summary item={item} />
        <p className="border-t pt-3 text-xs text-muted-foreground">
          {t("feed.syncedAt")} <ShortDate value={item.syncedAt} />
        </p>
      </div>
      {!!item.actualActions.length && (
        <section className="space-y-3 rounded-xl border bg-card p-5">
          <h2 className="font-semibold">{t("feed.history")}</h2>
          {item.actualActions.map((action, index) => (
            <div key={index} className="space-y-1">
              <span className="me-3 font-medium">
                {t(`business.${action.status}`)}
              </span>
              {action.time && <ShortDate value={action.time} />}
              {action.opinion && (
                <p className="whitespace-pre-wrap wrap-anywhere">
                  {action.opinion}
                </p>
              )}
            </div>
          ))}
        </section>
      )}
      <p className="text-muted-foreground">
        {t(box === "pending" ? "feed.wecom" : "feed.detailsHint")}
      </p>
    </section>
  );
}
