import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { RuleDialog, RuleRow } from "./controls";
import type { OTDay, OTConfig, RestInfo, RuleSectionProps } from "./model";
import {
  NumberSelect,
  Radios,
  SettingsButton,
  Toggle,
} from "./options-controls";
import { MinuteInput, OvertimeRest } from "./options-rest";
import {
  basisKeys,
  dayError,
  dayKeys,
  type DayKey,
} from "./options-validation";
import { DurationSettings } from "./options-units";

// Keep edits while switching controls inside a dialog. Only copy the active
// branch back to the form. Incomplete, hidden values must never be submitted.
function confirmedDay(original: OTDay, draft: OTDay): OTDay {
  if (!draft.allow_ot) return { ...original, allow_ot: false };
  const key = basisKeys[draft.type];
  const rest = draft[key].restinfo;
  const restinfo = { ...original[key].restinfo, type: rest.type };
  if (rest.type === 1) restinfo.fix_time_rule_list = rest.fix_time_rule_list;
  if (rest.type === 2) restinfo.cal_ottime_rule = rest.cal_ottime_rule;
  return {
    ...original,
    allow_ot: true,
    type: draft.type,
    ot_time_range: draft.ot_time_range,
    [key]: { ...draft[key], restinfo },
    ot_trans_enable: draft.ot_trans_enable,
    ot_trans_type: draft.ot_trans_enable
      ? draft.ot_trans_type
      : original.ot_trans_type,
    vacation:
      draft.ot_trans_enable && draft.ot_trans_type === 1
        ? draft.vacation
        : original.vacation,
  };
}

type DayProps = {
  value: OTDay;
  onChange: (patch: Partial<OTDay>) => void;
  readOnly: boolean;
};
function Compensation({ value, onChange, readOnly }: DayProps) {
  const { t } = useTranslation("attendanceOptions");
  const { vacation } = value;
  return (
    <RuleRow label={t("ot.compensation")}>
      <div className="cr-opt-stack">
        <Toggle
          label={t("ot.enableCompensation")}
          checked={value.ot_trans_enable}
          disabled={readOnly}
          onChange={(ot_trans_enable) => onChange({ ot_trans_enable })}
        />
        {value.ot_trans_enable && (
          <>
            <NumberSelect
              label={t("ot.destination")}
              disabled={readOnly}
              value={value.ot_trans_type}
              onChange={(ot_trans_type) => onChange({ ot_trans_type })}
              options={[
                [1, t("ot.timeOff")],
                [2, t("ot.pay")],
              ]}
            />
            {value.ot_trans_type === 1 && (
              <>
                <label className="cr-opt-label">
                  {t("ot.ratio")}
                  <Input
                    type="number"
                    className="cr-opt-number"
                    min={0}
                    max={30}
                    step={0.01}
                    disabled={readOnly}
                    aria-label={t("ot.ratio")}
                    value={
                      Number.isFinite(vacation.trans_ratio)
                        ? vacation.trans_ratio / 100
                        : ""
                    }
                    onChange={(e) => {
                      const ratio = e.target.valueAsNumber;
                      const percent =
                        ratio === Number(ratio.toFixed(2))
                          ? Math.round(ratio * 100)
                          : ratio * 100;
                      onChange({
                        vacation: { ...vacation, trans_ratio: percent },
                      });
                    }}
                  />
                  {t("ot.multiple")}
                </label>
                <Toggle
                  label={t("ot.sync")}
                  disabled={readOnly}
                  checked={vacation.sync_vacation}
                  onChange={(sync_vacation) =>
                    onChange({ vacation: { ...vacation, sync_vacation } })
                  }
                />
              </>
            )}
          </>
        )}
      </div>
    </RuleRow>
  );
}
function OvertimeDay({
  value,
  onChange,
  readOnly,
  allowRange,
}: DayProps & { allowRange: boolean }) {
  const { t } = useTranslation("attendanceOptions");
  const basis = basisKeys[value.type];
  function changeBreaks(restinfo: RestInfo) {
    onChange({ [basis]: { ...value[basis], restinfo } });
  }
  return (
    <div className="cr-opt-fields">
      <RuleRow label={t("ot.allowed")}>
        <Toggle
          name={t("ot.allowed")}
          label={t("enable")}
          checked={value.allow_ot}
          disabled={readOnly}
          onChange={(allow_ot) => onChange({ allow_ot })}
        />
      </RuleRow>
      {value.allow_ot && (
        <>
          <RuleRow label={t("ot.basis")} required>
            <Radios
              label={t("ot.basis")}
              disabled={readOnly}
              value={value.type}
              onChange={(type) => onChange({ type })}
              options={[
                [2, t("ot.apply")],
                [1, t("ot.checkin")],
                [0, t("ot.applycheckin")],
              ]}
            />
          </RuleRow>
          {allowRange && (
            <RuleRow label={t("ot.range")}>
              <NumberSelect
                label={t("ot.range")}
                disabled={readOnly}
                value={value.ot_time_range}
                onChange={(ot_time_range) => onChange({ ot_time_range })}
                options={[
                  [0, t("ot.all")],
                  [1, t("ot.before")],
                  [2, t("ot.after")],
                ]}
              />
            </RuleRow>
          )}
          {value.type === 1 &&
            (["ot_time_start", "ot_time_min", "ot_time_max"] as const).map(
              (field) => (
                <RuleRow key={field} label={t("ot." + field)} required>
                  <MinuteInput
                    label={t("ot." + field)}
                    readOnly={readOnly}
                    max={720}
                    seconds={value.checkin[field]}
                    onChange={(duration) =>
                      onChange({
                        checkin: { ...value.checkin, [field]: duration },
                      })
                    }
                  />
                </RuleRow>
              ),
            )}
          <OvertimeRest
            value={value[basis].restinfo}
            onChange={changeBreaks}
            readOnly={readOnly}
          />
          <Compensation value={value} onChange={onChange} readOnly={readOnly} />
        </>
      )}
    </div>
  );
}

function DaysDialog({
  value,
  onChange,
  readOnly,
  onClose,
}: RuleSectionProps & { onClose: () => void }) {
  const { t } = useTranslation("attendanceOptions");
  const [tab, setTab] = useState<DayKey>("workdayconf");
  const [draft, setDraft] = useState<OTConfig>(value.ot_info_v2);
  const [checked, setChecked] = useState(false);
  function save() {
    const next = { ...value.ot_info_v2 };
    for (const key of dayKeys) {
      if (dayError(draft[key], t)) {
        setTab(key);
        setChecked(true);
        return;
      }
      next[key] = confirmedDay(next[key], draft[key]);
    }
    onChange({ ot_info_v2: next });
    onClose();
  }
  return (
    <RuleDialog
      open
      title={t("ot.title")}
      onClose={onClose}
      onSave={save}
      readOnly={readOnly}
      error={checked ? dayError(draft[tab], t) : ""}
    >
      <Tabs value={tab} onValueChange={(next) => setTab(next as DayKey)}>
        <TabsList variant="line" aria-label={t("ot.dayType")}>
          {dayKeys.map((key) => (
            <TabsTrigger value={key} key={key}>
              {t("ot." + key)}
            </TabsTrigger>
          ))}
        </TabsList>
        {dayKeys.map((key) => (
          <TabsContent value={key} key={key}>
            <OvertimeDay
              value={draft[key]}
              allowRange={value.grouptype !== 3}
              readOnly={readOnly}
              onChange={(patch) =>
                setDraft({ ...draft, [key]: { ...draft[key], ...patch } })
              }
            />
          </TabsContent>
        ))}
      </Tabs>
    </RuleDialog>
  );
}

export function OvertimeSettings(props: RuleSectionProps) {
  const { value, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  const [open, setOpen] = useState(false);
  return (
    <section className="cr-card" data-rule-section="overtime">
      <h2>{t("ot.title")}</h2>
      <RuleRow label={t("ot.title")}>
        <div className="cr-opt-stack">
          <SettingsButton
            title={t("ot.title")}
            readOnly={readOnly}
            onClick={() => setOpen(true)}
          />
          <dl className="cr-summary cr-opt-summary">
            {dayKeys.map((key) => {
              const day = value.ot_info_v2[key];
              return (
                <div key={key}>
                  <dt>{t("ot." + key)}</dt>
                  <dd>
                    {day.allow_ot
                      ? t("ot." + basisKeys[day.type])
                      : t("ot.disallowed")}
                  </dd>
                </div>
              );
            })}
          </dl>
        </div>
      </RuleRow>
      {open && <DaysDialog {...props} onClose={() => setOpen(false)} />}
      <DurationSettings {...props} />
    </section>
  );
}
