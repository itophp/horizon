import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Separator } from "@/components/ui/separator";
import { RuleRow } from "./controls";
import { PeoplePicker } from "./directory";
import type { RuleSectionProps } from "./model";
import { NumberSelect, Radios, Toggle } from "./options-controls";

function ZonePicker({
  value,
  onChange,
  readOnly,
  timezoneLocked,
}: RuleSectionProps) {
  const { t, i18n } = useTranslation("attendanceOptions");
  const options = useMemo(() => {
    const zones = new Set([
      "UTC",
      ...Intl.supportedValuesOf("timeZone"),
      value.timezone,
    ]);
    const today = new Date();
    return Array.from(zones, (zone) => {
      if (zone === "Asia/Shanghai")
        return { value: zone, label: t("more.beijing") };
      const formatter = new Intl.DateTimeFormat(i18n.language, {
        timeZone: zone,
        timeZoneName: "longOffset",
      });
      const offset = formatter
        .formatToParts(today)
        .find((part) => part.type === "timeZoneName")?.value;
      return { value: zone, label: t("more.zoneName", { zone, offset }) };
    });
  }, [i18n.language, t, value.timezone]);
  return (
    <RuleRow label={t("more.zone")} required hint={t("more.zoneHelp")}>
      <ChoiceSelect
        value={value.timezone}
        options={options}
        className="cr-opt-zone"
        aria-label={t("more.zone")}
        disabled={readOnly || timezoneLocked}
        onChange={(timezone) => onChange({ timezone })}
      />
    </RuleRow>
  );
}

function PhoneReminders({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceOptions");
  const common: [number, string][] = [
    [-1, t("correction.noReminder")],
    [0, t("more.onTime")],
  ];
  const choices = (values: number[], key: string): [number, string][] => [
    ...common,
    ...values.map((minutes): [number, string] => [
      minutes * 60,
      t(key, { minutes }),
    ]),
  ];
  return (
    <RuleRow label={t("more.reminder")}>
      <div className="cr-inline">
        {t("more.arrival")}
        <NumberSelect
          label={t("more.arrival")}
          options={choices([5, 10, 15, 20], "more.before")}
          value={value.remind_before}
          disabled={readOnly}
          onChange={(remind_before) => onChange({ remind_before })}
        />
        {t("more.departure")}
        <NumberSelect
          label={t("more.departure")}
          options={choices([10, 20, 30, 60], "more.after")}
          value={value.remind_after}
          disabled={readOnly}
          onChange={(remind_after) => onChange({ remind_after })}
        />
      </div>
    </RuleRow>
  );
}

function Management({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceOptions");
  const targets = value.reporterinfo.reporters;
  const tagTargets = targets.filter((item) => item.tagid !== 0);
  return (
    <>
      <RuleRow
        label={t("more.exempt")}
        help={t("attendanceEditor:help.exempt")}
      >
        <PeoplePicker
          title={t("more.exempt")}
          ids={value.white_users}
          onChange={(white_users) => onChange({ white_users })}
          readOnly={readOnly}
        />
      </RuleRow>
      <RuleRow
        label={t("more.reports")}
        help={t("attendanceEditor:help.reports")}
      >
        <PeoplePicker
          title={t("more.reports")}
          ids={targets.flatMap((item) => (item.userid ? [item.userid] : []))}
          onChange={(ids) =>
            onChange({
              reporterinfo: {
                reporters: [
                  ...ids.map((userid) => ({ userid, tagid: 0 })),
                  ...tagTargets,
                ],
              },
            })
          }
          readOnly={readOnly}
        />
        {tagTargets.length > 0 && (
          <p className="cr-opt-hint">{t("more.tagsUnavailable")}</p>
        )}
      </RuleRow>
      <RuleRow label={t("more.managers")}>
        <PeoplePicker
          title={t("more.managers")}
          actionLabel={t("attendanceEditor:set")}
          ids={value.managers}
          onChange={(managers) => onChange({ managers })}
          readOnly={readOnly}
        />
      </RuleRow>
    </>
  );
}

export function MoreSettings(props: RuleSectionProps) {
  const { value, onChange, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  return (
    <section className="cr-card" data-rule-section="more">
      <h2>{t("more.title")}</h2>
      <ZonePicker {...props} />
      {value.grouptype !== 3 && <PhoneReminders {...props} />}
      <RuleRow label={t("more.photos")}>
        <div className="cr-opt-stack">
          <Toggle
            label={t("more.takePhoto")}
            checked={value.need_photo}
            disabled={readOnly}
            onChange={(need_photo) => onChange({ need_photo })}
          />
          <Toggle
            label={t("more.face")}
            checked={value.use_face_detect}
            disabled={readOnly}
            onChange={(use_face_detect) =>
              onChange(
                use_face_detect
                  ? { use_face_detect }
                  : { use_face_detect, open_face_live_detect: false },
              )
            }
          />
          {value.use_face_detect && (
            <div className="pl-6">
              <Toggle
                label={t("more.liveCheck")}
                checked={value.open_face_live_detect}
                disabled={readOnly}
                onChange={(open_face_live_detect) =>
                  onChange({ open_face_live_detect })
                }
              />
            </div>
          )}
          <Toggle
            label={t("more.cameraOnly")}
            checked={!value.note_can_use_local_pic}
            disabled={readOnly}
            onChange={(cameraOnly) =>
              onChange({ note_can_use_local_pic: !cameraOnly })
            }
          />
        </div>
      </RuleRow>
      <RuleRow label={t("more.outside")}>
        <Radios
          label={t("more.outside")}
          disabled={readOnly}
          value={value.option_out_range}
          onChange={(option_out_range) => onChange({ option_out_range })}
          options={[
            [0, t("more.markException")],
            [1, t("more.markOffsite")],
            [2, t("more.prohibit"), t("more.approvalHint")],
          ]}
        />
      </RuleRow>
      <RuleRow label={t("more.sync")}>
        <div className="cr-inline">
          <Toggle
            name={t("more.sync")}
            label={t("enable")}
            disabled={readOnly}
            checked={value.sync_out_checkin}
            onChange={(sync_out_checkin) => onChange({ sync_out_checkin })}
          />
          <span className="cr-opt-hint">{t("more.syncHint")}</span>
        </div>
      </RuleRow>
      <Separator />
      <Management {...props} />
    </section>
  );
}
