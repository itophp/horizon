import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ErrorBanner } from "@/features/identity/shared";
import { DepartmentPicker } from "./department-picker";
import { useSession } from "@/features/identity/auth";
import { approvalTemplateReferences } from "@/lib/capabilities";
import {
  DirectoryReference,
  useReferences,
} from "@/features/application-runtime/protocol/directory-reference";
type Query = Parameters<typeof approvalTemplateReferences>[0];
function directory(source: Query["source"], purpose?: Query["purpose"]) {
  return {
    permission: "approval.template.references",
    source: purpose ? `${purpose}:${source}` : source,
    load: (input: Pick<Query, "search" | "ids">, signal: AbortSignal) =>
      approvalTemplateReferences({ ...input, source, purpose }, signal),
  };
}
// Resolve only labels needed by the visible branch. A disabled preview must not read the directory.
export function useNodeLabels(
  source: Query["source"],
  ids: number[],
  disabled: boolean,
  purpose?: Query["purpose"],
) {
  const allowed = useSession().permissions.includes(
    "approval.template.references",
  );
  const selected = [...new Set(ids.filter((id) => id > 0))];
  const enabled =
    allowed && !disabled && selected.length > 0 && selected.length <= 200;
  const query = useReferences(
    directory(source, purpose),
    { search: "", ids: selected },
    enabled,
  );
  return enabled ? query.data?.data.items : undefined;
}

function DepartmentReference({
  label,
  id,
  disabled,
  onChange,
}: {
  label: string;
  id: number;
  disabled: boolean;
  onChange: (id: number) => void;
}) {
  const { t } = useTranslation("admin", { keyPrefix: "directoryPicker" });
  const [open, setOpen] = useState(false);
  const source = directory("departments");
  const allowed = useSession().permissions.includes(source.permission);
  const enabled = allowed && !disabled;
  const selected = useReferences(
    source,
    { search: "", ids: [id] },
    enabled && id > 0,
  );
  const results = useReferences(
    source,
    { search: "", ids: [] },
    enabled && open,
  );
  const item = enabled ? selected.data?.data.items[0] : undefined;
  return (
    <div className="min-w-40 flex-1 space-y-1">
      <DepartmentPicker
        items={enabled ? (results.data?.data.items ?? []) : []}
        selected={item}
        id={id}
        label={label}
        disabled={!enabled}
        onChange={onChange}
        onOpenChange={setOpen}
        status={
          results.error ? (
            <ErrorBanner
              error={results.error}
              onRetry={() => void results.refetch()}
            />
          ) : results.isPending ? (
            <p
              role="status"
              className="p-3 text-center text-xs text-muted-foreground"
            >
              {t("searching")}
            </p>
          ) : undefined
        }
      />
      {enabled && id > 0 && selected.error && (
        <ErrorBanner
          error={selected.error}
          onRetry={() => void selected.refetch()}
        />
      )}
      {!disabled && (!allowed || (id > 0 && selected.isSuccess && !item)) && (
        <p className="text-xs text-muted-foreground">
          {t(!allowed ? "forbidden" : "missing", { label })}
        </p>
      )}
    </div>
  );
}

export function Reference({
  showClear,
  source,
  label,
  id,
  disabled,
  onChange,
}: {
  source: Query["source"];
  showClear?: boolean;
  label: string;
  id: number;
  disabled: boolean;
  onChange: (id: number) => void;
}) {
  if (source === "departments")
    return (
      <DepartmentReference
        label={label}
        id={id}
        disabled={disabled}
        onChange={onChange}
      />
    );
  return (
    <DirectoryReference
      source={directory(source, "design")}
      showClear={showClear}
      label={label}
      id={id}
      disabled={disabled}
      onChange={onChange}
    />
  );
}
