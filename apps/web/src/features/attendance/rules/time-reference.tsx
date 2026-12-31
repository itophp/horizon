import { useContext, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { ChevronLeft, ChevronRight, CalendarDays } from "lucide-react";
import { RulePreview, useRuleScope } from "./directory";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { RuleDialog } from "./controls";
import { calendarEntries, getRule, listRules, type RuleListItem } from "./api";
import type { WorkGroup } from "./model";
import { calendarDays, localDate, shiftMonth } from "./time-dates";
import { slotLabel, toGroup, weekLabel } from "./time-model";

function useKey() {
  return ["attendanceTime", useRuleScope()];
}

export function CopyDialog({
  onPick,
  onClose,
  shift,
}: {
  onPick: (group: WorkGroup) => void;
  onClose: () => void;
  shift: boolean;
}) {
  const { t } = useTranslation("attendanceTime");
  const [keyword, setKeyword] = useState("");
  const [source, setSource] = useState<RuleListItem>();
  const [page, setPage] = useState(1);
  const key = useKey();
  const list = useQuery({
    queryKey: [...key, "list", keyword, page],
    queryFn: ({ signal }) => listRules(keyword, page, 10, signal),
    retry: false,
    gcTime: 0,
  });
  const detail = useQuery({
    queryKey: [...key, "copy", source?.id, source?.revision],
    enabled: !!source,
    queryFn: ({ signal }) => getRule(source!.id, source!.revision, signal),
    retry: false,
    gcTime: 0,
  });
  const config = detail.data?.config;
  const options = shift
    ? config?.schedulelist
        .filter((item) => item.schedule_id !== 0)
        .map((item) => ({ name: item.schedule_name, group: toGroup(item) }))
    : config?.checkindate.map((group) => ({
        name: weekLabel(group, t),
        group,
      }));
  return (
    <RuleDialog
      open
      title={t("copy")}
      onClose={onClose}
      onSave={() => {}}
      readOnly
      error={list.isError || detail.isError ? t("loadFailed") : ""}
    >
      <div className="ct-stack">
        <Input
          type="search"
          maxLength={160}
          aria-label={t("searchRules")}
          placeholder={t("searchRules")}
          value={keyword}
          onChange={(e) => {
            setPage(1);
            setSource(undefined);
            setKeyword(e.target.value);
          }}
        />
        {list.isPending && t("loading")}
        {list.data?.items.length === 0 && t("emptyRules")}
        {list.data?.items.map((item) => (
          <div key={item.id}>
            <Button
              type="button"
              variant="link"
              className="cr-link"
              disabled={item.grouptype !== (shift ? 2 : 1)}
              aria-expanded={item.id === source?.id}
              onClick={() => setSource(item)}
            >
              {t("copyFrom", {
                name: item.name,
                type: t("mode." + item.grouptype + ".name"),
              })}
            </Button>
            {item.id === source?.id && (
              <div className="ct-box ct-stack">
                {detail.isPending && t("loading")}
                {options?.map(({ name, group }, index) => (
                  <Button
                    type="button"
                    variant="outline"
                    className="h-auto whitespace-normal"
                    key={index}
                    onClick={() => onPick(group)}
                  >
                    {t("copyHours", {
                      name,
                      hours: group.checkintime
                        .map((s) => slotLabel(s, t))
                        .join(t("separator")),
                    })}
                  </Button>
                ))}
              </div>
            )}
          </div>
        ))}
        <div className="cr-inline justify-end">
          <Button
            type="button"
            size="icon-sm"
            variant="outline"
            aria-label={t("roster.prevPage")}
            disabled={page === 1}
            onClick={() => {
              setPage(page - 1);
              setSource(undefined);
            }}
          >
            <ChevronLeft />
          </Button>
          {t("roster.page", {
            page,
            last: Math.max(1, Math.ceil((list.data?.total ?? 0) / 10)),
          })}
          <Button
            type="button"
            size="icon-sm"
            variant="outline"
            aria-label={t("roster.nextPage")}
            disabled={page * 10 >= (list.data?.total ?? 0)}
            onClick={() => {
              setPage(page + 1);
              setSource(undefined);
            }}
          >
            <ChevronRight />
          </Button>
        </div>
      </div>
    </RuleDialog>
  );
}

export function CalendarLink({ zone }: { zone: string }) {
  const { t } = useTranslation("attendanceTime");
  const [open, setOpen] = useState(false);
  if (useContext(RulePreview)) return null;
  return (
    <>
      <Button
        type="button"
        variant="link"
        className="cr-link"
        onClick={() => setOpen(true)}
      >
        <CalendarDays />
        {t("localCalendar")}
      </Button>
      {open && <CalendarView zone={zone} onClose={() => setOpen(false)} />}
    </>
  );
}
function CalendarView({
  zone,
  onClose,
}: {
  zone: string;
  onClose: () => void;
}) {
  const { t } = useTranslation("attendanceTime");
  const [month, setMonth] = useState(() => localDate(zone).slice(0, 7));
  const dates = calendarDays(month);
  const key = useKey();
  const result = useQuery({
    queryKey: [...key, "calendar", month],
    queryFn: ({ signal }) =>
      calendarEntries(dates[0], dates.at(-1)!, 1, 31, signal),
    gcTime: 0,
    retry: false,
  });
  return (
    <RuleDialog
      title={t("localCalendar")}
      open
      width={540}
      onClose={onClose}
      readOnly
      onSave={() => {}}
      error={result.isError ? t("loadFailed") : ""}
    >
      <div className="ct-stack">
        <div className="cr-inline">
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={t("roster.prevMonth")}
            onClick={() => setMonth(shiftMonth(month, -1))}
          >
            <ChevronLeft />
          </Button>
          <Input
            className="w-auto"
            type="month"
            aria-label={t("roster.month")}
            value={month}
            onChange={(e) => {
              if (e.target.value) setMonth(e.target.value);
            }}
          />
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            aria-label={t("roster.nextMonth")}
            onClick={() => setMonth(shiftMonth(month, 1))}
          >
            <ChevronRight />
          </Button>
        </div>
        <span className="text-muted-foreground">{t("calendarHint")}</span>
        {result.isPending && t("loading")}
        {result.data && !result.data.items.length && t("noCalendar")}
        {result.data?.items.map((item) => (
          <div className="ct-box" key={item.date}>
            {t("holidayEntry", {
              date: item.date,
              label: item.label,
              period: t("period." + item.period),
            })}
          </div>
        ))}
      </div>
    </RuleDialog>
  );
}
