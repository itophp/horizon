import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { Plus } from "lucide-react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { RuleDialog, RuleRow } from "./controls";
import type { CheckinRule, RuleSectionProps, WifiInfo } from "./model";
import { OptionEntry, Radios } from "./options-controls";
import { locationError, LocationPicker } from "./options-location";

const mac = (address: string) =>
  address.trim().toUpperCase().replaceAll("-", ":");
const wifiSchema = z.object({
  wifiname: z
    .string()
    .trim()
    .refine(
      (value) => value.length > 0 && Array.from(value).length <= 40,
      "error.wifiName",
    ),
  wifimac: z
    .string()
    .transform(mac)
    .pipe(
      z.string().regex(/^(?:[0-9A-F]{2}:){5}[0-9A-F]{2}$/, "error.wifiAddress"),
    ),
});
export function punchError(value: CheckinRule, t: TFunction) {
  if (value.type === 2) return "";
  if (!value.loc_infos.length && !value.wifimac_infos.length)
    return t("attendanceOptions:error.mobile");
  for (const item of value.loc_infos) {
    const issue = locationError(item, t);
    if (issue) return issue;
  }
  const seen = new Set<string>();
  for (const point of value.wifimac_infos) {
    const result = wifiSchema.safeParse(point);
    if (!result.success)
      return t("attendanceOptions:" + result.error.issues[0].message);
    if (seen.has(result.data.wifimac))
      return t("attendanceOptions:error.duplicate");
    seen.add(result.data.wifimac);
  }
  return "";
}

function WifiDialog({
  points,
  index,
  onClose,
  onSave,
}: {
  points: WifiInfo[];
  index: number;
  onClose: () => void;
  onSave: (points: WifiInfo[]) => void;
}) {
  const { t } = useTranslation("attendanceOptions");
  const editing = index < points.length;
  const form = useForm<WifiInfo>({
    defaultValues: editing ? points[index] : { wifiname: "", wifimac: "" },
    resolver: zodResolver(
      wifiSchema.refine(
        (item) =>
          !points.some(
            (other, i) => i !== index && mac(other.wifimac) === item.wifimac,
          ),
        { path: ["wifimac"], message: "error.duplicate" },
      ),
    ),
  });
  const { errors } = form.formState;
  const error = errors.wifiname?.message ?? errors.wifimac?.message;
  const save = form.handleSubmit((item) => {
    const next = points.slice();
    next[index] = item;
    onSave(next);
  });
  return (
    <RuleDialog
      title={t(editing ? "punch.editWifi" : "punch.addWifi")}
      open
      onClose={onClose}
      onSave={() => void save()}
      error={error ? t(error) : ""}
    >
      <RuleRow label={t("punch.wifiName")} required>
        <Input
          aria-label={t("punch.wifiName")}
          aria-invalid={!!errors.wifiname}
          autoComplete="off"
          placeholder={t("punch.wifiPlaceholder")}
          {...form.register("wifiname")}
        />
      </RuleRow>
      <RuleRow
        label={t("punch.addressWifi")}
        required
        hint={t("punch.addressHint")}
      >
        <Input
          aria-label={t("punch.addressWifi")}
          aria-invalid={!!errors.wifimac}
          autoComplete="off"
          placeholder={t("punch.addressExample")}
          {...form.register("wifimac")}
        />
      </RuleRow>
    </RuleDialog>
  );
}

function WifiPicker({ value, onChange, readOnly }: RuleSectionProps) {
  const { t } = useTranslation("attendanceOptions");
  const [index, setIndex] = useState<number | null>(null);
  const points = value.wifimac_infos;
  return (
    <RuleRow label={t("punch.wifi")}>
      <div className="cr-opt-stack">
        {points.map((point, i) => (
          <OptionEntry
            key={point.wifimac}
            readOnly={readOnly}
            title={point.wifiname}
            info={point.wifimac}
            onEdit={() => setIndex(i)}
            onRemove={() =>
              onChange({ wifimac_infos: points.filter((_, n) => n !== i) })
            }
          />
        ))}
        {!readOnly && (
          <Button
            type="button"
            className="cr-btn"
            variant="outline"
            aria-label={t("punch.addWifi")}
            disabled={points.length >= 500}
            onClick={() => setIndex(points.length)}
          >
            <Plus aria-hidden />
            {t("add")}
          </Button>
        )}
        {readOnly && !points.length && (
          <span className="cr-opt-hint">{t("none")}</span>
        )}
      </div>
      {index !== null && !readOnly && (
        <WifiDialog
          points={points}
          index={index}
          onClose={() => setIndex(null)}
          onSave={(wifimac_infos) => {
            onChange({ wifimac_infos });
            setIndex(null);
          }}
        />
      )}
    </RuleRow>
  );
}

export function PunchMethods(props: RuleSectionProps) {
  const { value, onChange, readOnly } = props;
  const { t } = useTranslation("attendanceOptions");
  return (
    <section className="cr-card" data-rule-section="method">
      <header>
        <h2 className="cr-opt-heading">
          <span aria-hidden className="cr-required">
            {t("required")}
          </span>
          {t("punch.title")}
        </h2>
        <p className="cr-opt-hint">{t("punch.hint")}</p>
      </header>
      <RuleRow
        label={t("punch.choose")}
        required
        help={t("attendanceEditor:help.method")}
      >
        <Radios
          label={t("punch.choose")}
          value={value.type}
          disabled={readOnly}
          onChange={(type) => onChange({ type })}
          options={[
            [0, t("punch.phone"), t("punch.phoneHint")],
            [2, t("punch.clock"), t("punch.clockHint")],
            [3, t("punch.both"), t("punch.bothHint")],
          ]}
        />
      </RuleRow>
      {value.type !== 2 && (
        <>
          <LocationPicker
            value={value.loc_infos}
            onChange={(loc_infos) => onChange({ loc_infos })}
            readOnly={readOnly}
          />
          <WifiPicker {...props} />
        </>
      )}
      {value.type !== 0 && (
        <RuleRow label={t("punch.clock")}>
          <span className="cr-opt-hint">{t("punch.noDeviceDirectory")}</span>
        </RuleRow>
      )}
    </section>
  );
}
