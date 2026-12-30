import type { ComponentProps } from "react";
import { useTranslation } from "react-i18next";
import type { ApprovalDatePicker as RuntimeDatePicker } from "@/features/approval/date-picker";
import { useConfiguration } from "@/features/governance/runtime";
import { MobileDatePicker } from "../ui/date-picker";

export function ApprovalDatePicker({
  label,
  type,
  value,
  hint,
  required,
  onChange,
}: ComponentProps<typeof RuntimeDatePicker>) {
  const { t } = useTranslation("approval");
  const zone = String(
    useConfiguration().value("display.timezone", "Asia/Shanghai"),
  );
  return (
    <MobileDatePicker
      label={label}
      type={type}
      value={typeof value === "string" ? value : undefined}
      placeholder={hint || t(`datePicker.${type}`)}
      requiredLabel={required ? t("required") : undefined}
      clearLabel={t("datePicker.clear")}
      zone={zone}
      onChange={onChange}
    />
  );
}
