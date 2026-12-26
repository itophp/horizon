import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { ChevronRight, ClipboardList } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Empty, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import { ShortDate } from "@/features/identity/shared";
import { useConfiguration } from "@/features/governance/runtime";
import {
  useActions,
  useWorkspaceKey,
  type RuntimeProps,
} from "./runtime-actions";
import { RequestFilters, type Box } from "./request-filters";

import { filterDateKey } from "./request-date";
import {
  boxes,
  submitted,
  received,
  type Item,
  timeOf,
  statusKey,
  Summary,
  RequestHeading,
  Refresh,
} from "./request-record";
export { ApprovalInboxDetail } from "./request-record";
export function ApprovalRequestFeed(runtime: RuntimeProps) {
  const { t } = useTranslation("approval");
  const identity = useWorkspaceKey(runtime);
  const box = boxes.parse(runtime.props.box);
  const result = z
    .object({ items: z.array(box === "submitted" ? submitted : received) })
    .safeParse(runtime.data);
  if (!result.success)
    return runtime.data == null ? (
      <p role="status">{t("busy")}</p>
    ) : (
      <p role="alert">{t("invalid")}</p>
    );
  return (
    <Feed
      key={identity + box}
      runtime={runtime}
      box={box}
      items={result.data.items}
    />
  );
}

function Feed({
  runtime,
  items,
  box,
}: {
  runtime: RuntimeProps;
  items: Item[];
  box: Box;
}) {
  const { t } = useTranslation("approval");
  const { can } = useActions(runtime);
  const [params, setParams] = useSearchParams();
  const zone = useConfiguration().value("display.timezone", "Asia/Shanghai");
  const day = new Intl.DateTimeFormat("sv-SE", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: String(zone),
  });
  const query = params.get("q")?.trim().toLowerCase();
  const status = box !== "pending" && params.get("status");
  const template = params.get("template");
  const applicant = box !== "submitted" && params.get("applicant");
  const from = params.get("from");
  const to = params.get("to") || from;
  const reset = {
    q: "",
    status: "",
    template: "",
    applicant: "",
    from: "",
    to: "",
  };
  const active = Object.keys(reset).some((key) => params.has(key));
  function change(values: Record<string, string>) {
    const next = new URLSearchParams(params);
    for (const [key, value] of Object.entries(values)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    setParams(next, { replace: true });
  }
  const statuses = new Map(
    items.map((item) => [statusKey(item), t(statusKey(item))]),
  );
  const filtered = items.filter((item) => {
    if (status && status !== statusKey(item)) return false;
    if (template && template !== item.templateCode) return false;
    if (
      applicant &&
      "applicantId" in item &&
      String(item.applicantId) !== applicant
    )
      return false;
    if (from || to) {
      const at = timeOf(box, item);
      if (!at) return false;
      const date = day.format(new Date(at));
      if ((from && date < from) || (to && date > to)) return false;
    }
    return (
      !query ||
      [
        item.title,
        item.templateCode,
        item.externalNo,
        "applicantName" in item ? item.applicantName : "",
        ...item.summary.map((field) => field.value),
      ].some((text) => text.toLowerCase().includes(query))
    );
  });
  filtered.sort((a, b) => timeOf(box, b).localeCompare(timeOf(box, a)));
  const open = can(
    "open",
    box === "submitted" ? "approval.instance.get" : "approval.inbox.get",
  );
  return (
    <section aria-busy={runtime.dataRefreshing} className="min-w-0">
      <div className="flex items-start gap-1 border-b pb-3">
        <div className="min-w-0 flex-1">
          <RequestFilters
            runtime={runtime}
            box={box}
            items={items}
            statuses={statuses}
            params={params}
            change={change}
            active={active}
            clear={() => change(reset)}
          />
        </div>
        <Refresh runtime={runtime} />
      </div>
      {box === "pending" && (
        <p className="pt-3 text-xs text-muted-foreground">{t("feed.wecom")}</p>
      )}
      {!filtered.length ? (
        <Empty role="status" className="min-h-72">
          <EmptyMedia>
            <ClipboardList
              aria-hidden="true"
              className="size-14 text-primary/50"
              strokeWidth={1}
            />
          </EmptyMedia>
          <EmptyTitle className="text-muted-foreground">
            {t(active ? "feed.noMatch" : "feed.empty")}
          </EmptyTitle>
        </Empty>
      ) : (
        <ul className="divide-y">
          {filtered.map((item) => {
            const date = timeOf(box, item);
            return (
              <li
                key={item.instanceId}
                className="relative min-w-0 space-y-2 py-4 pe-7 text-sm has-[button]:hover:bg-muted/35"
              >
                <RequestHeading item={item} />
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                  <span>
                    {t(filterDateKey(box))}{" "}
                    {date ? <ShortDate value={date} /> : t("feed.unrecorded")}
                  </span>
                  {box === "processed" && "myStatus" in item && (
                    <span>
                      {t("feed.myAction", {
                        status: t(`business.${item.myStatus}`),
                      })}
                    </span>
                  )}
                  {item.externalNo && (
                    <span className="wrap-anywhere">
                      {t("serial", { serial: item.externalNo })}
                    </span>
                  )}
                </div>
                <Summary item={item} compact />
                {open && (
                  <Button
                    type="button"
                    variant="ghost"
                    className="absolute inset-0 h-full w-full justify-end px-1 text-muted-foreground hover:bg-transparent"
                    aria-label={t("feed.open", { title: item.title })}
                    onClick={() =>
                      void runtime.emit("open", { instanceId: item.instanceId })
                    }
                  >
                    <ChevronRight />
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
