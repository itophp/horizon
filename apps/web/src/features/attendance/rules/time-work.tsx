import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy, Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { RuleRow, RuleDialog } from "./controls";
import { blankFlex, blankGroup, type WorkGroup, type LateRule } from "./model";
import { halfDay, timeLabel, validateWork } from "./time-model";
import { Clock, TimePoints, Week } from "./time-points";
import { CopyDialog } from "./time-reference";

type Edit = {
  value: WorkGroup;
  change: (patch: Partial<WorkGroup>) => void;
  readOnly: boolean;
};

function FlexPanel({ value, change, readOnly }: Edit) {
  const { t } = useTranslation("attendanceTime");
  const [mode, setMode] = useState(
    !value.allow_flex
      ? 0
      : value.max_allow_arrive_early || value.max_allow_arrive_late
        ? 2
        : 1,
  );
  const [expanded, setExpanded] = useState(readOnly);
  const late = value.late_rule;
  const list = late.timerules.length
    ? late.timerules
    : [
        {
          offwork_after_time: late.offwork_after_time,
          onwork_flex_time: late.onwork_flex_time,
        },
      ];
  function updateLate(rules: LateRule["timerules"]) {
    change({
      late_rule: {
        allow_offwork_after_time: true,
        timerules: rules,
        offwork_after_time: 0,
        onwork_flex_time: 0,
      },
    });
  }
  const half = value.half_day;
  const fields =
    mode === 1
      ? (["flex_on_duty_time", "flex_off_duty_time"] as const)
      : (["max_allow_arrive_early", "max_allow_arrive_late"] as const);
  return (
    <>
      <RuleRow label={t("flex")}>
        <RadioGroup
          className="ct-checks"
          disabled={readOnly}
          value={mode}
          onValueChange={(n) => {
            setMode(Number(n));
            change({ ...blankFlex(), allow_flex: n !== 0, late_rule: late });
          }}
        >
          {[0, 1, 2].map((n) => (
            <label key={n} className="ct-check">
              <RadioGroupItem value={n} />
              {t("flexMode." + n)}
            </label>
          ))}
        </RadioGroup>
        {mode !== 0 && (
          <div className="ct-box cr-inline">
            {fields.map((key) => (
              <label key={key} className="ct-check">
                {t(key)}
                <Input
                  type="number"
                  aria-label={t(key)}
                  className="w-20"
                  value={Number.isFinite(value[key]) ? value[key] / 60 : ""}
                  min={0}
                  max={360}
                  step={5}
                  onChange={(e) =>
                    change({ [key]: e.target.valueAsNumber * 60 })
                  }
                />
                {t("minute")}
              </label>
            ))}
          </div>
        )}
      </RuleRow>
      <RuleRow label={t("late")}>
        <label className="ct-check">
          <Checkbox
            disabled={readOnly}
            checked={late.allow_offwork_after_time}
            onCheckedChange={(checked) =>
              checked
                ? updateLate([
                    { offwork_after_time: 3600, onwork_flex_time: 3600 },
                  ])
                : change({ late_rule: blankFlex().late_rule })
            }
          />
          {t("lateLabel")}
        </label>
        {late.allow_offwork_after_time && (
          <div className="ct-box ct-stack">
            {list.map((row, i) => (
              <div className="cr-inline" key={i}>
                {(["offwork_after_time", "onwork_flex_time"] as const).map(
                  (key) => (
                    <label className="ct-check" key={key}>
                      {t(key)}
                      <Input
                        aria-label={t("tier", { index: i + 1, field: t(key) })}
                        type="number"
                        min={15}
                        max={600}
                        step={15}
                        className="w-20"
                        value={Number.isFinite(row[key]) ? row[key] / 60 : ""}
                        onChange={(e) =>
                          updateLate(
                            list.map((r, j) =>
                              j === i
                                ? { ...r, [key]: e.target.valueAsNumber * 60 }
                                : r,
                            ),
                          )
                        }
                      />
                      {t("minute")}
                    </label>
                  ),
                )}
                {list.length > 1 && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("removeTier", { index: i + 1 })}
                    onClick={() => updateLate(list.filter((_, j) => j !== i))}
                  >
                    <Trash2 />
                  </Button>
                )}
              </div>
            ))}
            <Button
              type="button"
              variant="link"
              className="cr-link"
              onClick={() =>
                updateLate([
                  ...list,
                  { offwork_after_time: 0, onwork_flex_time: 0 },
                ])
              }
            >
              <Plus />
              {t("addTier")}
            </Button>
          </div>
        )}
      </RuleRow>
      <RuleRow label={t("halfDay")}>
        <div className="cr-inline">
          {t("halfLabel", {
            a: timeLabel(half.morning_start, t),
            b: timeLabel(half.morning_end, t),
            c: timeLabel(half.afternoon_start, t),
            d: timeLabel(half.afternoon_end, t),
          })}
          {!readOnly && (
            <Button
              type="button"
              variant="link"
              className="cr-link"
              aria-expanded={expanded}
              onClick={() => setExpanded(!expanded)}
            >
              {t(expanded ? "collapse" : "edit")}
            </Button>
          )}
        </div>
        {expanded && (
          <div className="ct-box ct-pairs">
            {(
              [
                "morning_start",
                "morning_end",
                "afternoon_start",
                "afternoon_end",
              ] as const
            ).map((key) => (
              <div key={key}>
                {t(key)}
                <Clock
                  label={t(key)}
                  value={half[key]}
                  onChange={(v) => change({ half_day: { ...half, [key]: v } })}
                />
              </div>
            ))}
          </div>
        )}
      </RuleRow>
    </>
  );
}

function WorkingDays({ value, change, readOnly }: Edit) {
  const { t } = useTranslation("attendanceTime");
  const b = value.biweekly;
  const [otherWeek, setOtherWeek] = useState<number[]>();
  function toggle() {
    if (b.enable_weekday_recurrence) {
      setOtherWeek(b.even_workdays);
      change({ workdays: b.odd_workdays, biweekly: blankGroup().biweekly });
    } else {
      change({
        workdays: [],
        biweekly: {
          enable_weekday_recurrence: true,
          odd_workdays: value.workdays,
          even_workdays: otherWeek ?? value.workdays,
        },
      });
    }
  }
  return (
    <RuleRow label={t("workdays")} required>
      <div className="ct-box ct-stack">
        {b.enable_weekday_recurrence ? (
          (["odd_workdays", "even_workdays"] as const).map((key) => (
            <div
              className="ct-stack"
              key={key}
              role="group"
              aria-label={t(key)}
            >
              {t(key)}
              <Week
                disabled={readOnly}
                days={b[key]}
                onChange={(days) => change({ biweekly: { ...b, [key]: days } })}
              />
            </div>
          ))
        ) : (
          <Week
            disabled={readOnly}
            days={value.workdays}
            onChange={(workdays) => change({ workdays })}
          />
        )}
        {!readOnly && (
          <div className="ct-split">
            {t(b.enable_weekday_recurrence ? "weekAnchor" : "weekHint")}
            <Button
              type="button"
              variant="link"
              className="cr-link"
              onClick={toggle}
            >
              {t(b.enable_weekday_recurrence ? "weekly" : "biweekly")}
            </Button>
          </div>
        )}
      </div>
    </RuleRow>
  );
}

type Props = {
  initial: WorkGroup;
  name?: string;
  onClose: () => void;
  onApply: (value: WorkGroup, name: string) => string;
  readOnly: boolean;
};
export function WorkDialog({
  initial,
  name,
  onClose,
  onApply,
  readOnly,
}: Props) {
  const { t } = useTranslation("attendanceTime");
  const shift = name !== undefined;
  const [value, setValue] = useState(initial);
  const [title, setTitle] = useState(name ?? "");
  const [error, setError] = useState("");
  const [copy, setCopy] = useState(false);
  const [source, setSource] = useState(0);
  function change(patch: Partial<WorkGroup>) {
    setError("");
    setValue({ ...value, ...patch });
  }
  function apply() {
    const issue = validateWork(value, t, shift);
    setError(issue || onApply(value, title.trim()));
  }
  return (
    <RuleDialog
      open
      title={t(shift ? "shift.edit" : "time")}
      onClose={onClose}
      onSave={apply}
      error={error}
      readOnly={readOnly}
      extra={
        !readOnly && (
          <Button
            className="cr-link"
            variant="link"
            type="button"
            onClick={() => setCopy(true)}
          >
            <Copy />
            {t("copy")}
          </Button>
        )
      }
    >
      <fieldset key={source} disabled={readOnly} className="ct-fieldset">
        {shift ? (
          <RuleRow label={t("shift.name")} required>
            <Input
              value={title}
              aria-label={t("shift.name")}
              onChange={(e) => setTitle(e.target.value)}
            />
          </RuleRow>
        ) : (
          <WorkingDays value={value} change={change} readOnly={readOnly} />
        )}
        <TimePoints
          slots={value.checkintime}
          readOnly={readOnly}
          shift={shift}
          onChange={(slots) => {
            const first = slots[0],
              last = slots.at(-1)!;
            const boundsChanged =
              value.checkintime[0].work_sec !== first.work_sec ||
              value.checkintime.at(-1)!.off_work_sec !== last.off_work_sec;
            const previous = halfDay(value.checkintime);
            const automatic = Object.entries(previous).every(([key, sec]) =>
              Object.is(value.half_day[key as keyof typeof previous], sec),
            );
            change({
              checkintime: slots,
              ...(automatic && boundsChanged && { half_day: halfDay(slots) }),
            });
          }}
        />
        <FlexPanel value={value} change={change} readOnly={readOnly} />
      </fieldset>
      {copy && (
        <CopyDialog
          shift={shift}
          onClose={() => setCopy(false)}
          onPick={(group) => {
            setValue({
              ...group,
              checkintime: group.checkintime.map((slot) => ({
                ...slot,
                time_id: 0,
              })),
            });
            setCopy(false);
            setError("");
            setSource(source + 1);
          }}
        />
      )}
    </RuleDialog>
  );
}
