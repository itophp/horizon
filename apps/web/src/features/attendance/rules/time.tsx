import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Eye, Pencil, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { RuleRow } from "./controls";
import {
  blankGroup,
  type CheckinRule,
  type RuleSectionProps,
  type WorkGroup,
} from "./model";
import {
  numberSlots,
  slotLabel,
  stageMode,
  timeLabel,
  validateWeek,
  weekdays,
  weekLabel,
} from "./time-model";
import { rezoneSpecialDays } from "./time-dates";
import { Clock, Week } from "./time-points";
import { WorkDialog } from "./time-work";
import { SpecialDates, RestDay } from "./time-special";
import { Schedule } from "./schedule";
import "./time.css";

function Fixed({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceTime");
  const [active, setActive] = useState<number>();
  const groups = value.checkindate;
  function apply(group: WorkGroup) {
    const checkindate = [...groups];
    checkindate[active!] = group;
    const issue = validateWeek(checkindate, t);
    if (issue) return issue;
    onChange({ checkindate });
    setActive(undefined);
    return "";
  }
  function initial() {
    const group = blankGroup();
    if (groups.length) {
      group.workdays = weekdays.filter(
        (day) =>
          !groups.some(
            (g) =>
              g.workdays.includes(day) ||
              g.biweekly.odd_workdays.includes(day) ||
              g.biweekly.even_workdays.includes(day),
          ),
      );
    }
    return group;
  }
  return (
    <RuleRow label={t("time")} required>
      <div className="ct-stack">
        {groups.map((group, i) => (
          <div key={i} className="cr-summary ct-stack">
            <div className="cr-inline">
              <strong>{weekLabel(group, t)}</strong>
              <Button
                type="button"
                variant="link"
                className="cr-link"
                onClick={() => setActive(i)}
              >
                {readOnly ? <Eye /> : <Pencil />}
                {t(readOnly ? "view" : "edit")}
              </Button>
              {!readOnly && (
                <Button
                  variant="link"
                  className="cr-link"
                  type="button"
                  onClick={() =>
                    onChange({ checkindate: groups.filter((_, j) => i !== j) })
                  }
                >
                  <Trash2 />
                  {t("remove")}
                </Button>
              )}
            </div>
            {group.checkintime.map((slot) => (
              <div className="cr-inline" key={slot.time_id}>
                {slotLabel(slot, t)}
                {slot.no_need_checkon && t("exemptStart")}
                {slot.no_need_checkoff && t("exemptEnd")}
                {slot.allow_rest &&
                  t("restLabel", {
                    hours: [slot, ...slot.rest_times]
                      .map((r) =>
                        t("interval", {
                          start: timeLabel(r.rest_begin_time, t),
                          end: timeLabel(r.rest_end_time, t),
                        }),
                      )
                      .join(t("separator")),
                  })}
              </div>
            ))}
            <div className="cr-inline">
              {group.allow_flex &&
                t(
                  group.max_allow_arrive_early || group.max_allow_arrive_late
                    ? "flexMode.2"
                    : "flexMode.1",
                )}
              {group.late_rule.allow_offwork_after_time && t("lateLabel")}
            </div>
          </div>
        ))}
        {!readOnly && groups.length < 7 && (
          <div className="cr-inline">
            <Button
              type="button"
              variant="outline"
              className="cr-btn"
              onClick={() => setActive(groups.length)}
            >
              {t("add")}
            </Button>
            {!groups.length && (
              <span className="text-muted-foreground">{t("timeHint")}</span>
            )}
          </div>
        )}
      </div>
      {active !== undefined && (
        <WorkDialog
          initial={groups[active] ?? initial()}
          onClose={() => setActive(undefined)}
          onApply={apply}
          readOnly={readOnly}
        />
      )}
    </RuleRow>
  );
}

function Free({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceTime");
  const group = value.checkindate[0];
  const hours = [-1, ...Array.from({ length: 47 }, (_, i) => (i + 2) * 1800)];
  return (
    <RuleRow label={t("time")}>
      <div className="cr-summary ct-freedom">
        <RuleRow label={t("workdays")} required>
          <Week
            days={group.workdays}
            onChange={(workdays) =>
              onChange({ checkindate: [{ ...group, workdays }] })
            }
            disabled={readOnly}
          />
        </RuleRow>
        <RuleRow label={t("duration")}>
          <div className="cr-inline">
            <ChoiceSelect
              aria-label={t("duration")}
              className="w-28"
              disabled={readOnly}
              value={String(value.standard_work_duration)}
              onChange={(v) => onChange({ standard_work_duration: Number(v) })}
              options={hours.map((sec) => ({
                value: String(sec),
                label:
                  sec === -1
                    ? t("unlimited")
                    : t("hourCount", { amount: sec / 3600 }),
              }))}
            />
            <span className="text-muted-foreground">{t("durationHint")}</span>
          </div>
        </RuleRow>
        <RuleRow label={t("startDay")}>
          <fieldset disabled={readOnly} className="cr-inline">
            {t("eachDay")}
            <Clock
              label={t("startDay")}
              next={false}
              value={value.span_day_time}
              onChange={(span_day_time) => onChange({ span_day_time })}
            />
            {t("dayHint")}
          </fieldset>
        </RuleRow>
      </div>
    </RuleRow>
  );
}

// Switching a card changes only its own fields. Shared people, places and
// overtime settings continue to belong to the main editor.
function timeDraft(value: CheckinRule) {
  const {
    checkindate,
    schedulelist,
    schedule_managers,
    self_select,
    auto_match,
    allow_swap,
    cycles,
    roster,
    spe_workdays,
    spe_offdays,
    sync_holidays,
    span_day_time,
    standard_work_duration,
    checkin_method_type,
    offwork_interval_time,
    allow_checkin_offworkday,
  } = value;
  return {
    checkindate,
    schedulelist,
    schedule_managers,
    self_select,
    auto_match,
    allow_swap,
    cycles,
    roster,
    spe_workdays,
    spe_offdays,
    sync_holidays,
    span_day_time,
    standard_work_duration,
    checkin_method_type,
    offwork_interval_time,
    allow_checkin_offworkday,
  };
}
type LocalMode = { time: ReturnType<typeof timeDraft>; zone: string };
export function RuleTime({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceTime");
  const [drafts, setDrafts] = useState<Record<number, LocalMode>>({});
  function update(patch: Partial<CheckinRule>) {
    if (readOnly) return;
    const next = { ...value, ...patch };
    onChange({ ...patch, ...numberSlots(next) });
  }
  function switchMode(mode: number) {
    if (mode === value.grouptype || readOnly) return;
    setDrafts({
      ...drafts,
      [value.grouptype]: { time: timeDraft(value), zone: value.timezone },
    });
    const saved = drafts[mode];
    const next = saved ? { ...saved.time } : stageMode(value, mode, t);
    if (saved && saved.zone !== value.timezone) {
      next.spe_workdays = rezoneSpecialDays(
        saved.time.spe_workdays,
        saved.zone,
        value.timezone,
      );
      next.spe_offdays = rezoneSpecialDays(
        saved.time.spe_offdays,
        saved.zone,
        value.timezone,
      );
    }
    update({ ...next, grouptype: mode });
  }
  const props = { value, onChange: update, readOnly };
  return (
    <>
      <RuleRow label={t("ruleType")} required>
        <RadioGroup
          className="ct-modes"
          disabled={readOnly}
          aria-label={t("ruleType")}
          value={value.grouptype}
          onValueChange={(n) => switchMode(Number(n))}
        >
          {[1, 2, 3].map((mode) => (
            <label className="ct-mode" key={mode}>
              <RadioGroupItem
                value={mode}
                className="sr-only"
                aria-label={t("mode." + mode + ".name")}
              />
              <div className="cr-inline">
                <strong>{t("mode." + mode + ".name")}</strong>
                {mode !== 3 && <span className="ct-badge">{t("flex")}</span>}
              </div>
              <div className="ct-caption">
                {t("mode." + mode + ".description")}
              </div>
              {value.grouptype === mode && (
                <span className="ct-corner">
                  <Check aria-hidden />
                </span>
              )}
            </label>
          ))}
        </RadioGroup>
      </RuleRow>
      {value.grouptype === 1 ? (
        <Fixed {...props} />
      ) : value.grouptype === 2 ? (
        <Schedule {...props} />
      ) : (
        <Free {...props} />
      )}
      <SpecialDates {...props} />
      <RestDay {...props} />
    </>
  );
}
