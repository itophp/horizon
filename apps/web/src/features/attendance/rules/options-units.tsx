import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { Input } from "@/components/ui/input";
import { RuleDialog, RuleRow } from "./controls";
import type { TimeUnitConfig, RuleSectionProps } from "./model";
import { NumberSelect, SettingsButton } from "./options-controls";
import { steps, unitsError } from "./options-validation";

function stepLabel(t: TFunction, unit: number, seconds: number) {
  return unit === 3
    ? t("units.dayStep", { value: seconds / 86400 })
    : t("units.hourStep", { value: seconds / 3600 });
}

function DurationDialog({
  value,
  onChange,
  readOnly,
  onClose,
}: RuleSectionProps & { onClose: () => void }) {
  const { t } = useTranslation("attendanceOptions");
  const [unit, setUnit] = useState(value.ot_info_v2.time_unit_config);
  const [checked, setChecked] = useState(false);
  function change(patch: Partial<TimeUnitConfig>) {
    const next = { ...unit, ...patch };
    const allowed = steps(next);
    if (next.rounding_method !== 1 && !allowed.includes(next.step_size)) {
      const oldIndex = steps(unit).indexOf(unit.step_size);
      next.step_size = allowed[oldIndex] ?? allowed[0];
    }
    setUnit(next);
  }
  function save() {
    if (unitsError(unit, t)) {
      setChecked(true);
      return;
    }
    onChange({ ot_info_v2: { ...value.ot_info_v2, time_unit_config: unit } });
    onClose();
  }
  return (
    <RuleDialog
      title={t("units.title")}
      open
      readOnly={readOnly}
      onClose={onClose}
      onSave={save}
      error={checked ? unitsError(unit, t) : ""}
    >
      <RuleRow label={t("units.unit")} required>
        <NumberSelect
          label={t("units.unit")}
          disabled={readOnly}
          value={unit.ot_time_unit}
          options={[
            [2, t("units.hour")],
            [3, t("units.day")],
          ]}
          onChange={(ot_time_unit) => change({ ot_time_unit })}
        />
      </RuleRow>
      <RuleRow label={t("units.rounding")} required>
        <div className="cr-inline">
          <NumberSelect
            label={t("units.rounding")}
            disabled={readOnly}
            value={unit.rounding_method}
            options={[
              [1, t("units.nearest")],
              [2, t("units.up")],
              [3, t("units.down")],
            ]}
            onChange={(rounding_method) => change({ rounding_method })}
          />
          {unit.rounding_method === 1 ? (
            <NumberSelect
              label={t("units.precision")}
              disabled={readOnly}
              value={unit.rounding_precision}
              options={[
                [0, t("units.integer")],
                [1, t("units.decimal")],
              ]}
              onChange={(rounding_precision) => change({ rounding_precision })}
            />
          ) : (
            <NumberSelect
              label={t("units.step")}
              disabled={readOnly}
              value={unit.step_size}
              options={steps(unit).map((seconds) => [
                seconds,
                stepLabel(t, unit.ot_time_unit, seconds),
              ])}
              onChange={(step_size) => change({ step_size })}
            />
          )}
        </div>
      </RuleRow>
      <RuleRow label={t("units.conversion")} required>
        <label className="cr-opt-label">
          {t("units.oneDay")}
          <Input
            type="number"
            aria-label={t("units.hoursPerDay")}
            className="cr-opt-number"
            value={
              Number.isFinite(unit.perday_duration_secs)
                ? unit.perday_duration_secs / 3600
                : ""
            }
            min={1}
            max={24}
            step={0.1}
            disabled={readOnly}
            onChange={(e) => {
              // 8.2 * 3600 is not an integer in binary floating point.
              // Convert via tenths of an hour without rounding invalid input.
              const tenths = e.target.valueAsNumber * 10;
              change({ perday_duration_secs: tenths * 360 });
            }}
          />
          {t("units.hour")}
        </label>
      </RuleRow>
    </RuleDialog>
  );
}

export function DurationSettings(props: RuleSectionProps) {
  const { t } = useTranslation("attendanceOptions");
  const [open, setOpen] = useState(false);
  const unit = props.value.ot_info_v2.time_unit_config;
  const rounding =
    unit.rounding_method === 1
      ? t("units.nearestSummary", { digits: unit.rounding_precision })
      : t(
          unit.rounding_method === 2 ? "units.upSummary" : "units.downSummary",
          { step: stepLabel(t, unit.ot_time_unit, unit.step_size) },
        );
  return (
    <RuleRow label={t("units.title")}>
      <div className="cr-opt-stack">
        <SettingsButton
          title={t("units.duration")}
          readOnly={props.readOnly}
          onClick={() => setOpen(true)}
        />
        <dl className="cr-summary cr-opt-summary">
          <div>
            <dt>{t("units.unit")}</dt>
            <dd>{t(unit.ot_time_unit === 3 ? "units.day" : "units.hour")}</dd>
          </div>
          <div>
            <dt>{t("units.rounding")}</dt>
            <dd>{rounding}</dd>
          </div>
          <div>
            <dt>{t("units.conversion")}</dt>
            <dd>
              {t("units.equals", { hours: unit.perday_duration_secs / 3600 })}
            </dd>
          </div>
        </dl>
      </div>
      {open && <DurationDialog {...props} onClose={() => setOpen(false)} />}
    </RuleRow>
  );
}
