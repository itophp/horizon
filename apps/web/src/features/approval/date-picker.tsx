import { useId, useState } from "react";
import { format, isValid, parseISO } from "date-fns";
import { CalendarClock, CalendarDays, Check, X } from "lucide-react";
import { enUS, zhCN } from "react-day-picker/locale";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Calendar } from "@/components/ui/calendar";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { useConfiguration } from "@/features/governance/runtime";

function clockOptions(count: number) {
  return Array.from({ length: count }, (_, index) => {
    const value = String(index).padStart(2, "0");
    return { value, label: value };
  });
}
const hours = clockOptions(24);
const minutes = clockOptions(60);

export function ApprovalDatePicker({
  label,
  type,
  value,
  hint,
  required,
  onChange,
}: {
  label: string;
  type: "date" | "datetime";
  value: unknown;
  hint?: string;
  required?: boolean;
  onChange: (value: string | undefined) => void;
}) {
  const { t, i18n } = useTranslation("approval");
  const zone = useConfiguration().value("display.timezone", "Asia/Shanghai");
  const description = useId();
  const withTime = type === "datetime";
  // The channel interprets wall time in its configured zone. Only the day
  // goes through Calendar, so the browser never shifts the submitted clock.
  const [day, clock] = typeof value === "string" ? value.split("T") : [];
  const parsed = day ? parseISO(day) : undefined;
  const selected = isValid(parsed) ? parsed : undefined;
  const [open, setOpen] = useState(false);
  const [date, setDate] = useState<Date>();
  const [hour, setHour] = useState<string | null>(null);
  const [minute, setMinute] = useState<string | null>(null);

  function toggle(next: boolean) {
    if (next) {
      setDate(selected);
      const [h, m] = clock?.split(":") ?? [];
      setHour(h ?? null);
      setMinute(m ?? null);
    }
    setOpen(next);
  }
  function commit(next?: string) {
    onChange(next);
    setOpen(false);
  }
  const display = selected
    ? new Intl.DateTimeFormat(i18n.resolvedLanguage, {
        dateStyle: "medium",
      }).format(selected)
    : hint || t(`datePicker.${type}`);
  return (
    <Popover open={open} onOpenChange={toggle}>
      <PopoverTrigger
        aria-label={label}
        aria-describedby={description}
        render={
          <Button
            type="button"
            variant="outline"
            className="w-full min-w-0 justify-start font-normal"
          />
        }
      >
        {withTime ? <CalendarClock /> : <CalendarDays />}
        <span
          id={description}
          className={selected ? "truncate" : "truncate text-muted-foreground"}
        >
          {display}
          {withTime && selected && clock && ` ${clock}`}
          {required && <span className="sr-only"> {t("required")}</span>}
        </span>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        aria-label={label}
        className="max-h-[var(--available-height)] w-auto max-w-[95vw] overflow-auto"
      >
        <Calendar
          mode="single"
          required
          autoFocus
          locale={i18n.resolvedLanguage?.startsWith("zh") ? zhCN : enUS}
          defaultMonth={selected}
          selected={date}
          onSelect={(next) =>
            withTime ? setDate(next) : commit(format(next, "yyyy-MM-dd"))
          }
        />
        {withTime && (
          <div className="grid grid-cols-2 items-center gap-2 border-t pt-2">
            <ChoiceSelect
              className="w-full"
              aria-label={t("datePicker.hour")}
              placeholder={t("datePicker.hour")}
              value={hour}
              options={hours}
              onChange={setHour}
            />
            <ChoiceSelect
              className="w-full"
              aria-label={t("datePicker.minute")}
              placeholder={t("datePicker.minute")}
              value={minute}
              options={minutes}
              onChange={setMinute}
            />
            <span className="col-span-full text-xs text-muted-foreground">
              {zone}
            </span>
          </div>
        )}
        {(withTime || selected) && (
          <div className="flex justify-end gap-2">
            {selected && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => commit()}
              >
                <X /> {t("datePicker.clear")}
              </Button>
            )}
            {withTime && (
              <Button
                type="button"
                size="sm"
                disabled={!date || !hour || !minute}
                onClick={() =>
                  date &&
                  commit(`${format(date, "yyyy-MM-dd")}T${hour}:${minute}`)
                }
              >
                <Check /> {t("runtime:confirm")}
              </Button>
            )}
          </div>
        )}
      </PopoverContent>
    </Popover>
  );
}
