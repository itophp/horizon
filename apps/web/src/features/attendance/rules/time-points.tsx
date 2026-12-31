import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CirclePlus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { RuleRow } from "./controls";
import { blankSlot, type TimeSlot } from "./model";
import { clock, day, timeLabel, weekdays } from "./time-model";

export function Clock({
  value,
  label,
  onChange,
  next = true,
}: {
  value: number;
  label: string;
  onChange: (seconds: number) => void;
  next?: boolean;
}) {
  const { t } = useTranslation("attendanceTime");
  const tomorrow = value >= day;
  return (
    <div className="ct-clock">
      {next && (
        <label className="ct-check">
          <Checkbox
            aria-label={t("nextLabel", { label })}
            checked={tomorrow}
            onCheckedChange={(checked) =>
              onChange(
                (Number.isFinite(value) ? value % day : 0) +
                  (checked ? day : 0),
              )
            }
          />
          {t("next")}
        </label>
      )}
      <Input
        aria-label={label}
        type="time"
        value={clock(value)}
        onChange={(e) => {
          const text = e.target.value;
          if (!text) {
            onChange(Number.NaN);
            return;
          }
          const [h, m] = text.split(":").map(Number);
          onChange(h * 3600 + m * 60 + (tomorrow ? day : 0));
        }}
      />
    </div>
  );
}
export function Week({
  days,
  onChange,
  disabled = false,
}: {
  days: number[];
  onChange: (next: number[]) => void;
  disabled?: boolean;
}) {
  const { t } = useTranslation("attendanceTime");
  return (
    <div className="ct-checks">
      {weekdays.map((day) => (
        <label className="ct-check" key={day}>
          <Checkbox
            checked={days.includes(day)}
            disabled={disabled}
            onCheckedChange={(checked) =>
              onChange(
                weekdays.filter((x) =>
                  x === day ? checked : days.includes(x),
                ),
              )
            }
          />
          {t("week." + day)}
        </label>
      ))}
    </div>
  );
}

type Rest = TimeSlot["rest_times"][number];
function Breaks({
  slot,
  onChange,
}: {
  slot: TimeSlot;
  onChange: (patch: Partial<TimeSlot>) => void;
}) {
  const { t } = useTranslation("attendanceTime");
  const rows: Rest[] = slot.allow_rest
    ? [
        {
          rest_begin_time: slot.rest_begin_time,
          rest_end_time: slot.rest_end_time,
        },
        ...slot.rest_times,
      ]
    : [];
  function replace(next: Rest[]) {
    const [first, ...tail] = next;
    onChange({
      allow_rest: !!first,
      rest_begin_time: first?.rest_begin_time ?? 0,
      rest_end_time: first?.rest_end_time ?? 0,
      rest_times: tail,
    });
  }
  function add() {
    const start = rows.at(-1)?.rest_end_time ?? slot.work_sec;
    const end = slot.off_work_sec;
    const midpoint = Math.floor((start + end) / 120) * 60;
    replace([
      ...rows,
      {
        rest_begin_time: Math.max(start + 60, midpoint - 3600),
        rest_end_time: Math.min(end - 60, midpoint),
      },
    ]);
  }
  return (
    <>
      {rows.map((row, i) => (
        <div key={i} className="cr-inline">
          {(["rest_begin_time", "rest_end_time"] as const).map((k) => (
            <Clock
              key={k}
              value={row[k]}
              label={t(k, { index: i + 1 })}
              onChange={(value) =>
                replace(
                  rows.map((item, j) =>
                    i === j ? { ...item, [k]: value } : item,
                  ),
                )
              }
            />
          ))}
          <Button
            variant="ghost"
            type="button"
            size="icon-sm"
            aria-label={t("removeRest", { index: i + 1 })}
            onClick={() => replace(rows.filter((_, j) => i !== j))}
          >
            <Trash2 />
          </Button>
        </div>
      ))}
      <div className="cr-inline">
        {rows.length < 5 && (
          <Button
            type="button"
            variant="link"
            className="cr-link"
            onClick={add}
          >
            {t("add")}
          </Button>
        )}
        <span className="text-muted-foreground">{t("restHint")}</span>
      </div>
    </>
  );
}

const bounds = [
  "earliest_work_sec",
  "latest_work_sec",
  "earliest_off_work_sec",
  "latest_off_work_sec",
] as const;
function updatePoint(
  slot: TimeSlot,
  key: "work_sec" | "off_work_sec",
  v: number,
  shift: boolean,
) {
  const patch: Partial<TimeSlot> = { [key]: v };
  const start = key === "work_sec" ? v : slot.work_sec;
  const end = key === "off_work_sec" ? v : slot.off_work_sec;
  // The time and next-day checkbox can be edited in either order. Never
  // derive new windows from an incomplete or temporarily reversed period.
  if (!(end - start > 60 && end - start < day)) return patch;
  if (
    slot.earliest_work_sec > start ||
    (shift && slot.earliest_work_sec < start - 14400)
  )
    patch.earliest_work_sec = Math.max(0, start - (shift ? 14400 : 18000));
  if (slot.latest_work_sec < start || slot.latest_work_sec >= end)
    patch.latest_work_sec = end - 60;
  if (slot.earliest_off_work_sec <= start || slot.earliest_off_work_sec > end)
    patch.earliest_off_work_sec = start + 60;
  if (slot.latest_off_work_sec < end)
    patch.latest_off_work_sec = Math.min(day * 2 - 60, end + 3600);
  return patch;
}
export function TimePoints({
  slots,
  onChange,
  shift = false,
  special = false,
  readOnly = false,
}: {
  slots: TimeSlot[];
  onChange: (next: TimeSlot[]) => void;
  shift?: boolean;
  special?: boolean;
  readOnly?: boolean;
}) {
  const { t } = useTranslation("attendanceTime");
  const [windows, setWindows] = useState(readOnly);
  function edit(index: number, patch: Partial<TimeSlot>) {
    onChange(
      slots.map((slot, i) => (i === index ? { ...slot, ...patch } : slot)),
    );
  }
  function add() {
    const last = slots.at(-1)!;
    const start = Math.min(last.off_work_sec + 3600, day);
    const end = Math.min(start + 4 * 3600, day * 2 - 120);
    const next = blankSlot(start, end);
    next.time_id = 0;
    const split = Math.floor((last.off_work_sec + start) / 120) * 60;
    next.earliest_work_sec = Math.max(split + 60, next.earliest_work_sec);
    onChange([
      ...slots.slice(0, -1),
      {
        ...last,
        latest_off_work_sec: Math.min(split, last.latest_off_work_sec),
      },
      next,
    ]);
  }
  return (
    <>
      <RuleRow label={t("hours")} required>
        <div className="ct-stack">
          {slots.map((slot, index) => (
            <div key={index} className="ct-box ct-stack">
              {(["work_sec", "off_work_sec"] as const).map((k) => {
                const need =
                  k === "work_sec" ? "no_need_checkon" : "no_need_checkoff";
                return (
                  <div key={k} className="ct-point">
                    <span>{t(k)}</span>
                    <Clock
                      label={t("slotField", { index: index + 1, field: t(k) })}
                      value={slot[k]}
                      onChange={(seconds) =>
                        edit(
                          index,
                          updatePoint(slot, k, seconds, shift && index === 0),
                        )
                      }
                      next={k === "off_work_sec" || index > 0 || slot[k] >= day}
                    />
                    {!special && (
                      <NativeSelect
                        aria-label={t("slotField", {
                          index: index + 1,
                          field: t(need),
                        })}
                        value={Number(slot[need])}
                        onChange={(e) =>
                          edit(index, { [need]: e.target.value === "1" })
                        }
                      >
                        <NativeSelectOption value="0">
                          {t("needed")}
                        </NativeSelectOption>
                        <NativeSelectOption value="1">
                          {t("exempt")}
                        </NativeSelectOption>
                      </NativeSelect>
                    )}
                    {slots.length > 1 && k === "work_sec" && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t("removeSlot", { index: index + 1 })}
                        onClick={() =>
                          onChange(slots.filter((_, i) => index !== i))
                        }
                      >
                        <Trash2 />
                      </Button>
                    )}
                  </div>
                );
              })}
              {!special && (
                <div className="ct-point ct-break">
                  <span>{t("restTime")}</span>
                  <div className="ct-stack">
                    <Breaks
                      slot={slot}
                      onChange={(patch) => edit(index, patch)}
                    />
                  </div>
                </div>
              )}
            </div>
          ))}
          {!readOnly && slots.length < 4 && (
            <div className="cr-inline">
              <Button
                className="cr-btn"
                variant="secondary"
                type="button"
                onClick={add}
              >
                <CirclePlus />
                {t("addSlot")}
              </Button>
              <span className="text-muted-foreground">{t("several")}</span>
            </div>
          )}
        </div>
      </RuleRow>
      {!special && (
        <RuleRow label={t("windows")}>
          <div className="ct-stack">
            <div className="cr-inline">
              {t("interval", {
                start: timeLabel(slots[0].earliest_work_sec, t),
                end: timeLabel(slots.at(-1)!.latest_off_work_sec, t),
              })}
              {!readOnly && (
                <Button
                  variant="link"
                  className="cr-link"
                  type="button"
                  aria-expanded={windows}
                  onClick={() => setWindows(!windows)}
                >
                  {t(windows ? "collapse" : "edit")}
                </Button>
              )}
            </div>
            {windows &&
              slots.map((slot, index) => (
                <div key={index} className="ct-box ct-pairs">
                  {bounds.map((k) => (
                    <div key={k}>
                      <div>{t(k)}</div>
                      <Clock
                        label={t("slotField", {
                          index: index + 1,
                          field: t(k),
                        })}
                        value={slot[k]}
                        onChange={(value) => edit(index, { [k]: value })}
                      />
                    </div>
                  ))}
                </div>
              ))}
          </div>
        </RuleRow>
      )}
    </>
  );
}
