import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Badge } from "@/components/ui/badge";
import { Card } from "@/components/ui/card";
import type { ReactNode } from "react";
export function Choice({
  labelKey,
  value,
  options,
  onChange,
}: {
  labelKey: string;
  value: string;
  options: readonly string[];
  onChange: (value: string) => void;
}) {
  const { t } = useTranslation("showcase");
  return (
    <ChoiceSelect
      aria-label={t(labelKey)}
      value={value}
      options={options.map((value) => ({ value, label: t(value) }))}
      onChange={onChange}
    />
  );
}
export function Status({ value }: { value: string }) {
  const { t } = useTranslation("showcase");
  return (
    <Badge variant="secondary" className={`sc-status sc-${value}`}>
      {t(value)}
    </Badge>
  );
}
export function Panel({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  return (
    <Card render={<section />} variant="flush" className="sc-panel">
      <h2>{title}</h2>
      {children}
    </Card>
  );
}
