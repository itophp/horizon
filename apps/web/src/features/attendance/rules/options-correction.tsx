import { useTranslation } from "react-i18next";
import { RuleRow } from "./controls";
import type { RuleSectionProps } from "./model";
import { NumberSelect, Toggle } from "./options-controls";

const kinds = ["missing", "late", "early", "other"] as const;
const options = (
  from: number,
  to: number,
  label: (n: number) => string,
): [number, string][] =>
  Array.from({ length: to - from + 1 }, (_, i) => [i + from, label(i + from)]);

function Restrictions({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceOptions");
  const limits = value.buka_restriction;
  return (
    <div className="cr-opt-checks">
      {kinds.map((kind, index) => {
        const bit = 1 << index;
        return (
          <Toggle
            key={kind}
            label={t("correction." + kind)}
            disabled={readOnly}
            checked={(limits & bit) === 0}
            onChange={(enabled) =>
              onChange({
                buka_restriction: enabled ? limits & ~bit : limits | bit,
              })
            }
          />
        );
      })}
      <Toggle
        label={t("correction.normal")}
        checked={value.allow_normal_correction}
        disabled={readOnly}
        onChange={(allow_normal_correction) =>
          onChange({ allow_normal_correction })
        }
      />
    </div>
  );
}

function Limits(props: RuleSectionProps) {
  const { value, onChange, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  const { open_remind, buka_remind_day, buka_remind_month } = value.buka_remind;
  const reminder = open_remind ? buka_remind_month * 100 + buka_remind_day : -1;
  const reminderDays: [number, string][] = [
    [-1, t("correction.noReminder")],
    ...options(15, 30, (day) => t("correction.thisMonth", { day })),
    ...options(101, 126, (day) =>
      t("correction.nextMonth", { day: day - 100 }),
    ),
  ];
  return (
    <div className="cr-summary cr-opt-limits">
      <RuleRow label={t("correction.types")} required>
        <Restrictions {...props} />
      </RuleRow>
      <RuleRow label={t("correction.window")}>
        <NumberSelect
          label={t("correction.window")}
          value={value.allow_apply_bk_day_limit}
          disabled={readOnly}
          options={[
            [-1, t("correction.unlimited")],
            ...options(1, 180, (days) => t("correction.days", { days })),
          ]}
          onChange={(allow_apply_bk_day_limit) =>
            onChange({ allow_apply_bk_day_limit })
          }
        />
      </RuleRow>
      <RuleRow label={t("correction.count")}>
        <NumberSelect
          label={t("correction.count")}
          value={value.allow_apply_bk_cnt}
          disabled={readOnly}
          options={[
            [-1, t("correction.unlimited")],
            ...options(1, 99, (times) => t("correction.times", { times })),
          ]}
          onChange={(allow_apply_bk_cnt) => onChange({ allow_apply_bk_cnt })}
        />
      </RuleRow>
      <RuleRow label={t("correction.cutoff")}>
        <div className="cr-inline">
          <NumberSelect
            label={t("correction.cutoff")}
            value={value.buka_limit_next_month}
            disabled={readOnly}
            options={[
              [-1, t("correction.noCutoff")],
              ...options(1, 28, (day) => t("correction.nextMonth", { day })),
            ]}
            onChange={(buka_limit_next_month) =>
              onChange({ buka_limit_next_month })
            }
          />
          <span className="cr-opt-hint">{t("correction.cutoffHint")}</span>
        </div>
      </RuleRow>
      <RuleRow label={t("correction.remind")}>
        <div className="cr-inline">
          <NumberSelect
            label={t("correction.remind")}
            value={reminder}
            disabled={readOnly}
            options={reminderDays}
            onChange={(next) =>
              onChange({
                buka_remind: {
                  open_remind: next !== -1,
                  buka_remind_day: next === -1 ? 0 : next % 100,
                  buka_remind_month: next >= 100 ? 1 : 0,
                },
              })
            }
          />
          <span className="cr-opt-hint">{t("correction.remindHint")}</span>
        </div>
      </RuleRow>
    </div>
  );
}

export function CorrectionSettings(props: RuleSectionProps) {
  const { value, onChange, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  return (
    <section className="cr-card" data-rule-section="correction">
      <h2>
        {t(
          value.grouptype === 3 ? "correction.title" : "correction.leaveTitle",
        )}
      </h2>
      <RuleRow
        label={t("correction.request")}
        help={t("attendanceEditor:help.correction")}
      >
        <div className="cr-opt-stack">
          <div className="cr-inline">
            <Toggle
              label={t("enable")}
              name={t("correction.request")}
              disabled={readOnly}
              checked={value.allow_apply_offworkday}
              onChange={(allow_apply_offworkday) =>
                onChange({ allow_apply_offworkday })
              }
            />
            <span className="cr-opt-hint">{t("correction.requestHint")}</span>
          </div>
          {value.allow_apply_offworkday && <Limits {...props} />}
        </div>
      </RuleRow>
      <RuleRow
        label={t("correction.approval")}
        help={t("attendanceEditor:help.approval")}
      >
        <div className="cr-inline">
          <Toggle
            label={t("enable")}
            name={t("correction.approval")}
            disabled={readOnly}
            checked={value.open_sp_checkin}
            onChange={(open_sp_checkin) => onChange({ open_sp_checkin })}
          />
          <span className="cr-opt-hint">{t("correction.approvalHint")}</span>
        </div>
      </RuleRow>
      {value.grouptype !== 3 && (
        <RuleRow label={t("correction.leave")}>
          <div className="cr-opt-stack">
            <Toggle
              label={t("correction.halfDay")}
              disabled={readOnly}
              checked={value.leave_half}
              onChange={(leave_half) => onChange({ leave_half })}
            />
            <Toggle
              label={t("correction.hourly")}
              disabled={readOnly}
              checked={value.leave_hour}
              onChange={(leave_hour) => onChange({ leave_hour })}
            />
          </div>
        </RuleRow>
      )}
    </section>
  );
}
