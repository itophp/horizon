import { useTranslation } from "react-i18next";
import { CirclePlus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { RuleRow } from "./controls";
import type { RestInfo } from "./model";
import { NumberSelect } from "./options-controls";
import { Clock } from "./time-points";
import { timeLabel } from "./time-model";

type RestProps = {
  value: RestInfo;
  onChange: (rest: RestInfo) => void;
  readOnly: boolean;
};

export function MinuteInput({
  label,
  seconds,
  onChange,
  readOnly,
  step = 1,
  max,
}: {
  label: string;
  seconds: number;
  onChange: (seconds: number) => void;
  readOnly: boolean;
  step?: number;
  max?: number;
}) {
  const { t } = useTranslation("attendanceOptions");
  return (
    <label className="cr-opt-label">
      <Input
        type="number"
        className="cr-opt-number"
        aria-label={label}
        value={Number.isFinite(seconds) ? seconds / 60 : ""}
        disabled={readOnly}
        step={step}
        min={0}
        max={max}
        onChange={(e) => onChange(e.target.valueAsNumber * 60)}
      />
      {t("ot.minutes")}
    </label>
  );
}

function FixedBreaks({ value, onChange, readOnly }: RestProps) {
  const { t } = useTranslation("attendanceOptions");
  const rows = value.fix_time_rule_list;
  function replace(fix_time_rule_list: typeof rows) {
    onChange({ ...value, fix_time_rule_list });
  }
  function add() {
    replace([
      ...rows,
      { fix_time_begin_sec: Number.NaN, fix_time_end_sec: Number.NaN },
    ]);
  }
  return (
    <div className="cr-opt-stack">
      {rows.map((item, i) => (
        <div className="cr-inline" key={i}>
          {(["fix_time_begin_sec", "fix_time_end_sec"] as const).map(
            (field, index) => (
              <div className="cr-inline" key={field}>
                {index === 1 && <span>{t("ot.to")}</span>}
                {readOnly ? (
                  <span>{timeLabel(item[field], t)}</span>
                ) : (
                  <Clock
                    value={item[field]}
                    label={t(index === 0 ? "ot.startRest" : "ot.endRest", {
                      row: i + 1,
                    })}
                    onChange={(seconds) =>
                      replace(
                        rows.map((row, n) =>
                          i === n ? { ...row, [field]: seconds } : row,
                        ),
                      )
                    }
                  />
                )}
              </div>
            ),
          )}
          {!readOnly && (
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t("ot.removeRest", { row: i + 1 })}
              onClick={() => replace(rows.filter((_, n) => n !== i))}
            >
              <Trash2 />
            </Button>
          )}
        </div>
      ))}
      {!readOnly && rows.length < 10 && (
        <Button type="button" variant="link" className="cr-link" onClick={add}>
          <CirclePlus />
          {t("ot.addRest")}
        </Button>
      )}
    </div>
  );
}

function TieredBreaks({ value, onChange, readOnly }: RestProps) {
  const { t } = useTranslation("attendanceOptions");
  const rows = value.cal_ottime_rule.items;
  function replace(items: typeof rows) {
    onChange({ ...value, cal_ottime_rule: { items } });
  }
  function add() {
    replace([...rows, { ot_time: Number.NaN, rest_time: Number.NaN }]);
  }
  return (
    <div className="cr-opt-stack">
      {rows.map((item, i) => (
        <div className="cr-inline" key={i}>
          {t("ot.reaches")}
          <MinuteInput
            seconds={item.ot_time}
            label={t("ot.threshold", { row: i + 1 })}
            step={15}
            readOnly={readOnly}
            onChange={(ot_time) =>
              replace(
                rows.map((row, n) => (n === i ? { ...row, ot_time } : row)),
              )
            }
          />
          {t("ot.deduct")}
          <MinuteInput
            seconds={item.rest_time}
            label={t("ot.deduction", { row: i + 1 })}
            step={15}
            max={360}
            readOnly={readOnly}
            onChange={(rest_time) =>
              replace(
                rows.map((row, n) => (n === i ? { ...row, rest_time } : row)),
              )
            }
          />
          {!readOnly && (
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t("ot.removeTier", { row: i + 1 })}
              onClick={() => replace(rows.filter((_, n) => n !== i))}
            >
              <Trash2 />
            </Button>
          )}
        </div>
      ))}
      {!readOnly && rows.length < 5 && (
        <Button type="button" variant="link" className="cr-link" onClick={add}>
          <CirclePlus />
          {t("ot.addTier")}
        </Button>
      )}
    </div>
  );
}

export function OvertimeRest(props: RestProps) {
  const { value, onChange, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  return (
    <RuleRow label={t("ot.breaks")}>
      <div className="cr-opt-stack">
        <NumberSelect
          label={t("ot.breaks")}
          value={value.type}
          disabled={readOnly}
          onChange={(type) => onChange({ ...value, type })}
          options={[
            [0, t("ot.noDeduct")],
            [1, t("ot.fixed")],
            [2, t("ot.tiered")],
          ]}
        />
        {value.type === 1 && <FixedBreaks {...props} />}
        {value.type === 2 && <TieredBreaks {...props} />}
      </div>
    </RuleRow>
  );
}
