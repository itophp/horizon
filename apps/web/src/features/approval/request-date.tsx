import { useState } from "react";
import { useTranslation } from "react-i18next";
import { format, isValid, parseISO } from "date-fns";
import { enUS, zhCN } from "react-day-picker/locale";
import { CalendarDays, Check, ChevronDown, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import type { Box } from "./request-filters";
export function filterDateKey(box: Box) {
  return box === "submitted"
    ? "feed.submitted"
    : box === "processed"
      ? "feed.processed"
      : "feed.firstSeen";
}
export function DateFilter({
  box,
  from,
  to,
  change,
}: {
  box: Box;
  from: string;
  to: string;
  change: (dates: { from: string; to: string }) => void;
}) {
  const { t, i18n } = useTranslation("approval");
  const [open, setOpen] = useState(false);
  const start = parseISO(from);
  const end = parseISO(to);
  const selected = isValid(start)
    ? { from: start, to: isValid(end) ? end : undefined }
    : undefined;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="max-w-full"
          />
        }
      >
        <CalendarDays />
        <span className="truncate">
          {selected
            ? to && to !== from
              ? t("feed.dateRange", { from, to })
              : from
            : t(filterDateKey(box))}
        </span>
        <ChevronDown />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-auto max-w-[95vw] max-h-[var(--available-height)] overflow-auto"
      >
        <p className="text-sm font-medium">{t(filterDateKey(box))}</p>
        {(box === "pending" || box === "cc") && (
          <p className="max-w-64 text-xs text-muted-foreground">
            {t("feed.observed")}
          </p>
        )}
        <Calendar
          mode="range"
          locale={i18n.resolvedLanguage?.startsWith("zh") ? zhCN : enUS}
          defaultMonth={selected?.from}
          selected={selected}
          resetOnSelect
          onSelect={(range) =>
            change({
              from: range?.from ? format(range.from, "yyyy-MM-dd") : "",
              to: range?.to ? format(range.to, "yyyy-MM-dd") : "",
            })
          }
        />
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              change({ from: "", to: "" });
              setOpen(false);
            }}
          >
            <X />
            {t("datePicker.clear")}
          </Button>
          <Button type="button" size="sm" onClick={() => setOpen(false)}>
            <Check />
            {t("feed.done")}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
