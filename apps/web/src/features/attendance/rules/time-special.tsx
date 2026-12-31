import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Eye, Pencil, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Checkbox } from "@/components/ui/checkbox";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { RuleDialog, RuleRow } from "./controls";
import { blankSlot, type SpecialDay, type RuleSectionProps } from "./model";
import { CalendarLink } from "./time-reference";
import { TimePoints } from "./time-points";
import { dayRange, midnight } from "./time-dates";
import { slotLabel, validateSpecial } from "./time-model";

type Item = { work: boolean; index: number; item: SpecialDay };
function SpecialDialog({
  selected,
  value,
  readOnly,
  onClose,
  onApply,
}: {
  selected: Item;
  onClose: () => void;
  onApply: (item: SpecialDay) => void;
} & Pick<RuleSectionProps, "value" | "readOnly">) {
  const { t } = useTranslation("attendanceTime");
  const { work, item } = selected;
  const [draft, setDraft] = useState(item);
  const [{ start, end }, setDates] = useState(() =>
    dayRange(item, value.timezone),
  );
  const [error, setError] = useState("");
  function save() {
    const begin = midnight(start, value.timezone);
    const updated = {
      ...draft,
      timestamp: draft.type === 1 ? 0 : begin,
      begtime: draft.type === 1 ? begin : 0,
      endtime: draft.type === 0 ? 0 : midnight(end, value.timezone),
    };
    const others = [...value.spe_workdays, ...value.spe_offdays].filter(
      (existing) => existing !== item,
    );
    const issue = validateSpecial(updated, work, others, value.timezone, t);
    if (issue) {
      setError(issue);
      return;
    }
    onApply(updated);
  }
  return (
    <RuleDialog
      title={t(work ? "mandatory" : "exemption")}
      open
      readOnly={readOnly}
      onClose={onClose}
      onSave={save}
      error={error}
    >
      <fieldset disabled={readOnly} className="ct-fieldset">
        <RuleRow label={t("dateMode")} required>
          <RadioGroup
            className="ct-checks"
            disabled={readOnly}
            value={draft.type}
            onValueChange={(n) => setDraft({ ...draft, type: Number(n) })}
          >
            {[0, 1, 2].map((n) => (
              <label className="ct-check" key={n}>
                <RadioGroupItem value={n} />
                {t("dateType." + n)}
              </label>
            ))}
          </RadioGroup>
        </RuleRow>
        <RuleRow label={t("date")} required>
          <div className="cr-inline">
            <Input
              type="date"
              aria-label={t("begin")}
              className="w-auto"
              value={start}
              onChange={(e) => setDates({ start: e.target.value, end })}
            />
            {draft.type !== 0 && (
              <>
                {t("until")}
                <Input
                  type="date"
                  aria-label={t("end")}
                  className="w-auto"
                  value={end}
                  onChange={(e) => setDates({ start, end: e.target.value })}
                />
              </>
            )}
          </div>
        </RuleRow>
        {work && (
          <TimePoints
            special
            readOnly={readOnly}
            slots={draft.checkintime}
            onChange={(checkintime) => setDraft({ ...draft, checkintime })}
          />
        )}
        <RuleRow label={t("notes")} required={work}>
          <Input
            aria-label={t("notes")}
            value={draft.notes}
            onChange={(e) => setDraft({ ...draft, notes: e.target.value })}
          />
        </RuleRow>
      </fieldset>
    </RuleDialog>
  );
}

export function SpecialDates({ value, readOnly, onChange }: RuleSectionProps) {
  const { t } = useTranslation("attendanceTime");
  const [selected, setSelected] = useState<Item>();
  const kinds = value.grouptype === 1 ? [true, false] : [false];
  function source(work: boolean) {
    return work ? value.spe_workdays : value.spe_offdays;
  }
  function update(work: boolean, list: SpecialDay[]) {
    onChange(work ? { spe_workdays: list } : { spe_offdays: list });
  }
  return (
    <>
      <RuleRow label={t("special")}>
        <div className="ct-stack">
          <div className="cr-inline">
            {!readOnly &&
              kinds.map((work) => (
                <Button
                  type="button"
                  className="cr-btn"
                  variant="outline"
                  key={String(work)}
                  disabled={source(work).length >= 366}
                  onClick={() =>
                    setSelected({
                      work,
                      index: -1,
                      item: {
                        type: 0,
                        timestamp: 0,
                        begtime: 0,
                        endtime: 0,
                        notes: "",
                        checkintime: work
                          ? [{ ...blankSlot(), time_id: 0 }]
                          : [],
                      },
                    })
                  }
                >
                  {t(work ? "addRequired" : "addExempt")}
                </Button>
              ))}
            {readOnly &&
              !value.spe_workdays.length &&
              !value.spe_offdays.length &&
              t("none")}
          </div>
          {kinds.map((work) =>
            source(work).map((item, index) => {
              const range = dayRange(item, value.timezone);
              return (
                <div key={String(work) + index} className="cr-inline ct-box">
                  <strong>{t(work ? "mandatory" : "exemption")}</strong>
                  <span>{t("range." + item.type, range)}</span>
                  <span>
                    {item.checkintime
                      .map((slot) => slotLabel(slot, t))
                      .join(t("separator"))}
                  </span>
                  <span>{item.notes}</span>
                  <Button
                    type="button"
                    variant="link"
                    className="cr-link"
                    onClick={() => setSelected({ work, index, item })}
                  >
                    {readOnly ? <Eye /> : <Pencil />}
                    {t(readOnly ? "view" : "edit")}
                  </Button>
                  {!readOnly && (
                    <Button
                      type="button"
                      variant="link"
                      className="cr-link"
                      onClick={() =>
                        update(
                          work,
                          source(work).filter((_, i) => i !== index),
                        )
                      }
                    >
                      <Trash2 />
                      {t("remove")}
                    </Button>
                  )}
                </div>
              );
            }),
          )}
        </div>
      </RuleRow>
      {value.grouptype !== 2 && (
        <RuleRow label={t("holidays")}>
          <div className="cr-inline">
            <label className="ct-check">
              <Checkbox
                disabled={readOnly}
                checked={value.sync_holidays}
                onCheckedChange={(sync_holidays) => onChange({ sync_holidays })}
              />
              {t("skipHolidays")}
            </label>
            <span className="text-muted-foreground">{t("holidaysHint")}</span>
            <CalendarLink zone={value.timezone} />
          </div>
        </RuleRow>
      )}
      {selected && (
        <SpecialDialog
          selected={selected}
          value={value}
          readOnly={readOnly}
          onClose={() => setSelected(undefined)}
          onApply={(item) => {
            const items = source(selected.work);
            update(
              selected.work,
              selected.index === -1
                ? [...items, item]
                : items.map((entry, i) =>
                    i === selected.index ? item : entry,
                  ),
            );
            setSelected(undefined);
          }}
        />
      )}
    </>
  );
}
export function RestDay({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceTime");
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(value);
  const [error, setError] = useState("");
  const free = value.grouptype === 3;
  const title = t(free ? "checkinSettings" : "restDay");
  const method = draft.checkin_method_type;
  function save() {
    const seconds = draft.offwork_interval_time;
    if (
      method !== 2 &&
      (!Number.isFinite(seconds) ||
        seconds < 0 ||
        seconds > 86100 ||
        seconds % 300)
    ) {
      setError(t("error.gap"));
      return;
    }
    onChange({
      checkin_method_type: method,
      offwork_interval_time:
        method === 2 ? value.offwork_interval_time : seconds,
      allow_checkin_offworkday: draft.allow_checkin_offworkday,
    });
    setOpen(false);
  }
  const description = t("method." + value.checkin_method_type);
  return (
    <RuleRow label={title}>
      <div className="cr-inline">
        <Button
          className="cr-btn"
          variant="outline"
          type="button"
          onClick={() => {
            setDraft(value);
            setError("");
            setOpen(true);
          }}
        >
          {t(readOnly ? "view" : "set")}
        </Button>
        <span className="text-muted-foreground">
          {value.grouptype === 1 && !value.allow_checkin_offworkday
            ? t("noRestPunch")
            : value.checkin_method_type === 2
              ? description
              : t("restSummary", {
                  description,
                  interval: value.offwork_interval_time / 60,
                })}
        </span>
      </div>
      {open && (
        <RuleDialog
          open
          title={title}
          onSave={save}
          onClose={() => setOpen(false)}
          width={640}
          error={error}
          readOnly={readOnly}
        >
          <fieldset className="ct-fieldset" disabled={readOnly}>
            {value.grouptype === 1 && (
              <RuleRow label={t("restDay")}>
                <label className="ct-check">
                  <Checkbox
                    disabled={readOnly}
                    checked={draft.allow_checkin_offworkday}
                    onCheckedChange={(allow_checkin_offworkday) =>
                      setDraft({ ...draft, allow_checkin_offworkday })
                    }
                  />
                  {t("allowRestPunch")}
                </label>
              </RuleRow>
            )}
            {(value.grouptype !== 1 || draft.allow_checkin_offworkday) && (
              <>
                <RuleRow label={t("alternate")} required>
                  <RadioGroup
                    className="ct-checks"
                    disabled={readOnly}
                    value={method}
                    onValueChange={(v) =>
                      setDraft({ ...draft, checkin_method_type: Number(v) })
                    }
                  >
                    {(free ? [0, 1, 2] : [0, 1]).map((n) => (
                      <label key={n} className="ct-check">
                        <RadioGroupItem value={n} />
                        {t("method." + n)}
                      </label>
                    ))}
                  </RadioGroup>
                </RuleRow>
                {method !== 2 && (
                  <RuleRow label={t("gap")} required>
                    <div className="cr-inline">
                      <Input
                        className="w-24"
                        type="number"
                        aria-label={t("gap")}
                        min={0}
                        max={1435}
                        step={5}
                        value={
                          Number.isFinite(draft.offwork_interval_time)
                            ? draft.offwork_interval_time / 60
                            : ""
                        }
                        onChange={(e) =>
                          setDraft({
                            ...draft,
                            offwork_interval_time: e.target.valueAsNumber * 60,
                          })
                        }
                      />
                      {t("minute")}
                    </div>
                  </RuleRow>
                )}
              </>
            )}
          </fieldset>
        </RuleDialog>
      )}
    </RuleRow>
  );
}
