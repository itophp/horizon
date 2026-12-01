import { useId, type ReactNode } from "react";
import { ArrowLeft, ArrowRight, RotateCcw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { NativeSelect } from "@/components/ui/native-select";

export function SelectField({
  label,
  value,
  children,
  onChange,
}: {
  label: string;
  value: string;
  children: ReactNode;
  onChange: (value: string) => void;
}) {
  const id = useId();
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <NativeSelect
        id={id}
        className="w-full"
        value={value}
        onChange={(event) => onChange(event.target.value)}
      >
        {children}
      </NativeSelect>
    </div>
  );
}

export function QueryState({
  loading,
  error,
  retry,
  empty,
}: {
  loading: boolean;
  error: boolean;
  retry: () => void;
  empty?: boolean;
}) {
  const { t } = useTranslation("ai");
  if (loading)
    return (
      <p role="status" className="py-4 text-sm text-muted-foreground">
        {t("usage.loading")}
      </p>
    );
  if (error)
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t("usage.loadError")}
          <Button variant="ghost" size="sm" onClick={retry}>
            <RotateCcw aria-hidden />
            {t("usage.retry")}
          </Button>
        </AlertDescription>
      </Alert>
    );
  return empty ? (
    <p className="py-4 text-sm text-muted-foreground">{t("usage.empty")}</p>
  ) : null;
}

export function Pager({
  page,
  next,
  onPage,
}: {
  page: number;
  next: boolean;
  onPage: (page: number) => void;
}) {
  const { t } = useTranslation("ai");
  return (
    <div className="flex items-center justify-end gap-2 py-3">
      <Button
        size="sm"
        variant="outline"
        disabled={page === 0}
        onClick={() => onPage(page - 1)}
      >
        <ArrowLeft aria-hidden />
        {t("usage.previous")}
      </Button>
      <span className="text-sm text-muted-foreground">
        {t("usage.page", { page: page + 1 })}
      </span>
      <Button
        size="sm"
        variant="outline"
        disabled={!next}
        onClick={() => onPage(page + 1)}
      >
        {t("usage.next")}
        <ArrowRight aria-hidden />
      </Button>
    </div>
  );
}
