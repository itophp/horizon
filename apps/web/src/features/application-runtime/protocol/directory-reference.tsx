import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox";
import { ErrorBanner } from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import { identityAccountOptions } from "@/lib/capabilities";
import { Button } from "@/components/ui/button";
import { X } from "lucide-react";
import { runtimeAllows } from "./permission";

export function AccountReference(props: {
  id: number;
  label: string;
  disabled: boolean;
  onChange: (id: number) => void;
}) {
  return (
    <DirectoryReference
      {...props}
      source={{
        permission: "identity.account.options",
        source: "accounts",
        load: identityAccountOptions,
      }}
    />
  );
}

type Option = { id: number; label: string; code: string };
type Source = {
  permission: string;
  source: string;
  load: (
    input: { search: string; ids: number[] },
    signal: AbortSignal,
  ) => Promise<{ data: { items: Option[] } }>;
};
function name(item: Option) {
  return item.label ? `${item.label} · ${item.code}` : item.code;
}

export function useReferences(
  { permission, source, load }: Source,
  input: { search: string; ids: number[] },
  enabled: boolean,
) {
  const session = useSession();
  const { i18n } = useTranslation();
  return useQuery({
    queryKey: [
      permission,
      source,
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
      i18n.language,
      input,
    ],
    queryFn: ({ signal }) => load(input, signal),
    enabled,
    retry: false,
  });
}

export function DirectoryReference({
  showClear = true,
  source,
  label,
  id,
  disabled,
  onChange,
}: {
  source: Source;
  showClear?: boolean;
  label: string;
  id: number;
  disabled: boolean;
  onChange: (id: number, selection?: Option) => void;
}) {
  const { t } = useTranslation("admin", { keyPrefix: "directoryPicker" });
  const allowed = runtimeAllows(useSession().permissions, source.permission);
  const [open, setOpen] = useState(false);
  const [composing, setComposing] = useState(false);
  const [term, setTerm] = useState("");
  const [search, setSearch] = useState("");
  useEffect(() => {
    if (!open || composing) return;
    const timer = setTimeout(() => setSearch(term), 300);
    return () => clearTimeout(timer);
  }, [open, term, composing]);
  const ready = allowed && !disabled && open && !composing && term === search;
  const selected = useReferences(
    source,
    { search: "", ids: [id] },
    allowed && !disabled && id > 0,
  );
  const results = useReferences(source, { search, ids: [] }, ready);
  const item = selected.data?.data.items[0] ?? null;
  const missing = id > 0 && selected.isSuccess && !item;
  const failed = ready && results.error ? results : selected;
  return (
    <div className="min-w-40 flex-1 space-y-1">
      <div className="flex items-center gap-1">
        <Combobox
          disabled={disabled || !allowed}
          items={ready ? (results.data?.data.items ?? []) : []}
          filter={null}
          open={open}
          onOpenChange={(next) => {
            setOpen(next);
            if (!next) {
              setTerm("");
              setSearch("");
            }
          }}
          onInputValueChange={(text, details) => {
            if (
              details.reason === "input-change" ||
              details.reason === "input-clear"
            )
              setTerm(text.trim());
          }}
          value={item}
          onValueChange={(next) =>
            next ? onChange(next.id, next) : onChange(0)
          }
          itemToStringLabel={name}
          itemToStringValue={(option) => String(option.id)}
          isItemEqualToValue={(a, b) => a.id === b.id}
        >
          <ComboboxInput
            aria-label={label}
            placeholder={label}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
          />
          <ComboboxContent>
            <ComboboxEmpty>
              {t(
                !ready || results.isFetching
                  ? "searching"
                  : results.error
                    ? "searchFailed"
                    : "empty",
              )}
            </ComboboxEmpty>
            <ComboboxList>
              {(option: Option) => (
                <ComboboxItem key={option.id} value={option}>
                  {name(option)}
                </ComboboxItem>
              )}
            </ComboboxList>
          </ComboboxContent>
        </Combobox>
        {showClear && id > 0 && allowed && !disabled && (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t("clear", { label })}
            onClick={() => {
              setOpen(false);
              setSearch("");
              setTerm("");
              onChange(0);
            }}
          >
            <X />
          </Button>
        )}
      </div>
      {failed.error && (
        <ErrorBanner
          error={failed.error}
          onRetry={() => void failed.refetch()}
        />
      )}
      {!disabled && (!allowed || missing) && (
        <p className="text-xs text-muted-foreground">
          {t(!allowed ? "forbidden" : "missing", {
            label,
          })}
        </p>
      )}
    </div>
  );
}
