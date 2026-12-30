import { useId, useState, type CSSProperties } from "react";
import { ChevronRight, Clock3 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Sheet, SheetDescription, SheetTrigger } from "@/components/ui/sheet";
import { MobilePanel } from "./panel";
import { DateWheel, rowHeight } from "./date-wheel";

type Parts = {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
};
const dateUnits = ["year", "month", "day"] as const;
const timeUnits = [...dateUnits, "hour", "minute"] as const;

// Only "now" needs a time zone conversion. A saved wall clock is kept at
// minute precision, even when the user is in a different time zone.
function nowIn(zone: string): Parts {
  const pieces = new Intl.DateTimeFormat("en-US", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).formatToParts(new Date());
  const read = (unit: keyof Parts) =>
    Number(pieces.find((p) => p.type === unit)?.value);
  return {
    year: read("year"),
    month: read("month"),
    day: read("day"),
    hour: read("hour"),
    minute: read("minute"),
  };
}

function fromValue(text: string): Parts {
  const [year, month, day, hour = 0, minute = 0] = text
    .split(/[-T:]/)
    .map(Number);
  return { year, month, day, hour, minute };
}

function toValue({ year, month, day, hour, minute }: Parts, withTime: boolean) {
  const pad = (value: number) => String(value).padStart(2, "0");
  const date = [String(year).padStart(4, "0"), pad(month), pad(day)].join("-");
  return withTime ? date + "T" + pad(hour) + ":" + pad(minute) : date;
}

function daysInMonth({ year, month }: Parts) {
  if (month === 2) {
    const leap = year % 4 === 0 && (year % 100 !== 0 || year % 400 === 0);
    return leap ? 29 : 28;
  }
  return [4, 6, 9, 11].includes(month) ? 30 : 31;
}

export function MobileDatePicker({
  label,
  type,
  value,
  placeholder,
  requiredLabel,
  clearLabel,
  zone,
  onChange,
}: {
  label: string;
  type: "date" | "datetime";
  value?: string;
  placeholder: string;
  requiredLabel?: string;
  clearLabel: string;
  zone: string;
  onChange: (value: string | undefined) => void;
}) {
  const { t, i18n } = useTranslation("mobile");
  const description = useId();
  const withTime = type === "datetime";
  const selected = value ?? "";
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<Parts>();

  function toggle(next: boolean) {
    if (next) setDraft(selected ? fromValue(selected) : nowIn(zone));
    setOpen(next);
  }

  function update(unit: keyof Parts, number: number) {
    setDraft((previous) => {
      if (!previous) return previous;
      const next = { ...previous, [unit]: number };
      next.day = Math.min(next.day, daysInMonth(next));
      return next;
    });
  }

  function commit(next?: string) {
    setOpen(false);
    onChange(next);
  }

  const limits = {
    year: [1, 9999],
    month: [1, 12],
    day: [1, draft ? daysInMonth(draft) : 31],
    hour: [0, 23],
    minute: [0, 59],
  };
  return (
    <div className="mobile-date">
      <Sheet open={open} onOpenChange={toggle}>
        <SheetTrigger
          aria-label={label}
          aria-describedby={description}
          render={
            <Button
              type="button"
              variant="ghost"
              className="mobile-picker-trigger"
            />
          }
        >
          <span id={description} data-empty={!selected || undefined}>
            {selected ? selected.replace("T", " ") : placeholder}
            {requiredLabel && <span className="sr-only"> {requiredLabel}</span>}
          </span>
          <ChevronRight aria-hidden />
        </SheetTrigger>
        {draft && (
          <MobilePanel
            title={label}
            size="picker"
            action={
              <Button
                type="button"
                variant="ghost"
                onClick={() => commit(toValue(draft, withTime))}
              >
                {t("date.confirm")}
              </Button>
            }
          >
            <div
              className="mobile-date-wheels"
              style={{ "--wheel-row": rowHeight + "px" } as CSSProperties}
            >
              {(withTime ? timeUnits : dateUnits).map((unit) => (
                <DateWheel
                  key={unit}
                  label={t(`date.${unit}`)}
                  min={limits[unit][0]}
                  max={limits[unit][1]}
                  value={draft[unit]}
                  onChange={(number) => update(unit, number)}
                />
              ))}
            </div>
            <div className="mobile-date-footer">
              <Button
                type="button"
                variant="ghost"
                onClick={() => setDraft(nowIn(zone))}
              >
                <Clock3 aria-hidden />
                {t(withTime ? "date.now" : "date.today")}
              </Button>
              <SheetDescription>
                {new Intl.DateTimeFormat(i18n.resolvedLanguage, {
                  weekday: "long",
                  timeZone: "UTC",
                }).format(new Date(toValue(draft, false)))}
                {withTime && " · " + zone}
              </SheetDescription>
              {selected && (
                <Button type="button" variant="ghost" onClick={() => commit()}>
                  {clearLabel}
                </Button>
              )}
            </div>
          </MobilePanel>
        )}
      </Sheet>
    </div>
  );
}
