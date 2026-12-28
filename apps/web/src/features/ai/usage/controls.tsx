import { useId, type ReactNode } from "react";
import { RotateCcw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel } from "@/components/ui/field";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { CardComponent } from "@/features/application-runtime/protocol/content-components";
import type { ProtocolRecord } from "@/features/application-runtime/protocol/types";
import { PageControls } from "@/components/shared/page-controls";
import { EmptyDescription } from "@/components/ui/empty";
import { Spinner } from "@/components/ui/spinner";

export const usageLabel = (key: string) => `ai:usage.${key}`;

export function AgentNameRetry({ retry }: { retry: () => void }) {
  const { t } = useTranslation("ai");
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      className="w-fit"
      onClick={retry}
    >
      <RotateCcw aria-hidden />
      {t("usage.retryName")}
    </Button>
  );
}

export function UsageCard({
  titleKey,
  children,
}: {
  titleKey?: string;
  children: ReactNode;
}) {
  return (
    <CardComponent
      props={{ titleKey, className: "min-w-0" }}
      readOnly={false}
      emit={() => undefined}
    >
      <div className="grid min-w-0 gap-3 p-4">{children}</div>
    </CardComponent>
  );
}

export function usageTableProps<T>({
  rows,
  columns,
  openField,
  onOpenRow,
}: {
  rows: readonly T[];
  columns: { field: string; cell: (row: T) => string; prefixKey?: string }[];
  openField?: string;
  onOpenRow?: (row: T) => void;
}) {
  return {
    props: {
      className: "overflow-hidden",
      search: false,
      cursorPagination: true,
      columns: columns.map(({ field, prefixKey }) => ({
        name: field,
        labelKey: usageLabel(field),
        display:
          field === openField && onOpenRow
            ? "entity-link"
            : prefixKey
              ? "enumBadge"
              : undefined,
        prefixKey,
      })),
    },
    data: rows.map((row, index) => ({
      ...Object.fromEntries(
        columns.map(({ field, cell }) => [field, cell(row)]),
      ),
      id: index,
    })),
    readOnly: false,
    emit: () => undefined,
    onOpenRow:
      onOpenRow &&
      ((record: ProtocolRecord) => onOpenRow(rows[Number(record.id)])),
  };
}

export function SelectField({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
}) {
  const id = useId();
  return (
    <Field className="w-auto min-w-0">
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <ChoiceSelect
        id={id}
        aria-label={label}
        value={value}
        options={options}
        onChange={onChange}
      />
    </Field>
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
        <Spinner aria-hidden className="mr-2 inline-block" />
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
    <EmptyDescription className="py-4">{t("usage.empty")}</EmptyDescription>
  ) : null;
}

export function Pager({
  page,
  next,
  loading,
  onPage,
}: {
  page: number;
  next: boolean;
  loading?: boolean;
  onPage: (page: number) => void;
}) {
  const { t } = useTranslation("ai");
  return (
    <PageControls
      className="table-pagination"
      compact
      current={t("usage.page", { page: page + 1 })}
      previous={{
        label: t("usage.previous"),
        disabled: loading || page === 0,
        onClick: () => onPage(page - 1),
      }}
      next={{
        label: t("usage.next"),
        disabled: loading || !next,
        onClick: () => onPage(page + 1),
      }}
    />
  );
}
