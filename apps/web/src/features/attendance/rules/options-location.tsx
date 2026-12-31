import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { Input } from "@/components/ui/input";
import { RuleDialog, RuleRow } from "./controls";
import type { LocationInfo } from "./model";
import { NumberSelect, OptionEntry } from "./options-controls";

const distances = [
  100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1500, 2000, 2500, 3000,
];
export function locationError(entry: LocationInfo, t: TFunction) {
  if (!entry.loc_title.trim() || Array.from(entry.loc_title.trim()).length > 40)
    return t("attendanceOptions:error.locationName");
  if (
    !entry.loc_detail.trim() ||
    Array.from(entry.loc_detail.trim()).length > 40
  )
    return t("attendanceOptions:error.address");
  if (
    !Number.isInteger(entry.lat) ||
    !Number.isInteger(entry.lng) ||
    Math.abs(entry.lat) > 90000000 ||
    Math.abs(entry.lng) > 180000000 ||
    !distances.includes(entry.distance)
  )
    return t("attendanceOptions:error.location");
  return "";
}

export function LocationPicker({
  value,
  onChange,
  readOnly,
}: {
  value: LocationInfo[];
  onChange: (next: LocationInfo[]) => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation("attendanceOptions");
  const [draft, setDraft] = useState<{
    index: number;
    item: LocationInfo;
  } | null>(null);
  const [showError, setShowError] = useState(false);
  function change(patch: Partial<LocationInfo>) {
    if (draft) setDraft({ ...draft, item: { ...draft.item, ...patch } });
  }
  function save() {
    if (!draft || readOnly) return;
    if (locationError(draft.item, t)) {
      setShowError(true);
      return;
    }
    const { index, item } = draft;
    onChange(
      value.map((old, i) =>
        i === index
          ? {
              ...item,
              loc_title: item.loc_title.trim(),
              loc_detail: item.loc_detail.trim(),
            }
          : old,
      ),
    );
    setDraft(null);
  }
  return (
    <RuleRow
      label={t("punch.location")}
      help={t("attendanceEditor:help.location")}
    >
      <div className="cr-opt-stack">
        {value.map((item, index) => (
          <OptionEntry
            key={index}
            title={item.loc_title}
            readOnly={readOnly}
            info={t("punch.locationSummary", {
              address: item.loc_detail,
              meters: item.distance,
            })}
            onEdit={() => {
              setShowError(false);
              setDraft({ index, item });
            }}
            onRemove={() => onChange(value.filter((_, i) => i !== index))}
          />
        ))}
        {!readOnly && <span className="cr-opt-hint">{t("punch.noMap")}</span>}
        {readOnly && !value.length && (
          <span className="cr-opt-hint">{t("none")}</span>
        )}
      </div>
      {draft && (
        <RuleDialog
          open
          title={t("punch.editLocation")}
          onClose={() => setDraft(null)}
          onSave={save}
          error={showError ? locationError(draft.item, t) : ""}
        >
          <RuleRow label={t("punch.locationName")} required>
            <Input
              aria-label={t("punch.locationName")}
              value={draft.item.loc_title}
              onChange={(e) => change({ loc_title: e.target.value })}
            />
          </RuleRow>
          <RuleRow label={t("punch.address")} required>
            <Input
              aria-label={t("punch.address")}
              value={draft.item.loc_detail}
              onChange={(e) => change({ loc_detail: e.target.value })}
            />
          </RuleRow>
          <RuleRow label={t("punch.radius")} required>
            <NumberSelect
              label={t("punch.radius")}
              value={draft.item.distance}
              onChange={(distance) => change({ distance })}
              options={distances.map((meters) => [
                meters,
                t("punch.meters", { meters }),
              ])}
            />
          </RuleRow>
        </RuleDialog>
      )}
    </RuleRow>
  );
}
