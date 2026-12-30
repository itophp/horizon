import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { Button } from "@/components/ui/button";
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  ComboboxTrigger,
} from "@/components/ui/combobox";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner } from "@/components/shared/feedback";
import { runtimeRead, type MailboxOption } from "@/lib/capabilities";
import type { ComponentRendererProps } from "./component-registry";

export function useMailScope() {
  const session = useSession();
  const { i18n } = useTranslation();
  return [
    "mail",
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
    i18n.language,
  ] as const;
}

type PickerProps<T> = {
  id?: string;
  label: string;
  placeholder: string;
  disabled?: boolean;
  value: T | null;
  onSelect: (item: T) => void;
  choices: T[];
  queryKey: readonly unknown[];
  search: (query: string, signal: AbortSignal) => Promise<T[]>;
  itemId: (item: T) => number;
  itemLabel: (item: T) => string;
};

export function MailPicker<T extends object>({
  id,
  label,
  placeholder,
  disabled,
  value,
  onSelect,
  choices,
  queryKey,
  search,
  itemId,
  itemLabel,
}: PickerProps<T>) {
  const { t } = useTranslation("mail");
  const scope = useMailScope();
  const [open, setOpen] = useState(false);
  const [composing, setComposing] = useState(false);
  const [input, setInput] = useState("");
  const [term, setTerm] = useState("");
  const query = input.trim();
  useEffect(() => {
    if (!open || composing) return;
    const timer = setTimeout(() => setTerm(query), 250);
    return () => clearTimeout(timer);
  }, [open, composing, query]);
  const ready = open && !composing && !!query && term === query;
  const results = useQuery({
    queryKey: [...scope, ...queryKey, ready ? term : null],
    queryFn: ({ signal }) => search(term, signal),
    enabled: ready && !disabled,
    retry: false,
  });
  const items = !query
    ? choices
    : ready && !results.isError
      ? (results.data ?? [])
      : [];
  return (
    <div className="grid min-w-0 gap-1">
      <Combobox<T>
        items={items}
        value={value}
        disabled={disabled}
        filter={null}
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) setInput("");
        }}
        onInputValueChange={(text, details) => {
          if (
            details.reason === "input-change" ||
            details.reason === "input-clear"
          )
            setInput(text);
        }}
        itemToStringLabel={itemLabel}
        itemToStringValue={(item) => String(itemId(item))}
        isItemEqualToValue={(a, b) => itemId(a) === itemId(b)}
        onValueChange={(item) => {
          if (item) onSelect(item);
        }}
      >
        <ComboboxTrigger
          id={id}
          aria-label={label}
          render={
            <Button
              type="button"
              variant="outline"
              className="w-full min-w-0 justify-between font-normal"
            />
          }
        >
          <span className="truncate">
            {value ? itemLabel(value) : placeholder}
          </span>
        </ComboboxTrigger>
        <ComboboxContent>
          <ComboboxInput
            aria-label={t("shared.search")}
            placeholder={t("shared.search")}
            maxLength={254}
            showTrigger={false}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
          />
          <ComboboxEmpty>
            {t(
              !query && !choices.length
                ? "shared.startSearch"
                : !ready || results.isFetching
                  ? "shared.searching"
                  : results.error
                    ? "shared.searchError"
                    : "shared.noResults",
            )}
          </ComboboxEmpty>
          <ComboboxList>
            {(item: T) => (
              <ComboboxItem key={itemId(item)} value={item}>
                <span className="break-all">{itemLabel(item)}</span>
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
      {ready && results.error && (
        <ErrorBanner
          error={results.error}
          onRetry={() => void results.refetch()}
        />
      )}
    </div>
  );
}

type MailboxPickerProps = {
  id?: string;
  label: string;
  disabled: boolean;
  mailboxes: MailboxOption[];
  folder: string;
  selected: number;
  onChange: (value: number) => void;
};

export function MailboxPicker({
  id,
  label,
  disabled,
  mailboxes,
  folder,
  selected,
  onChange,
}: MailboxPickerProps) {
  const { t } = useTranslation("mail");
  const sending = folder === "compose";
  const permitted = (box: MailboxOption) =>
    sending
      ? box.canSend && box.status === "active"
      : folder === "inbox"
        ? box.canRead
        : folder === "sent"
          ? box.canReadSent || box.canSend
          : box.canSend;
  const personal = { id: 0, name: t("shared.personal") };
  const choices = mailboxes.filter(permitted);
  const current = choices.find((item) => item.id === selected);
  return (
    <MailPicker<MailboxOption | typeof personal>
      id={id}
      label={label}
      disabled={disabled}
      placeholder={t(
        selected
          ? "shared.unavailable"
          : sending
            ? choices.length
              ? "shared.chooseSender"
              : "compose.noMailbox"
            : "shared.personal",
      )}
      value={current ?? null}
      choices={sending ? choices : [personal, ...choices]}
      queryKey={["options", folder]}
      search={async (query, signal) => {
        const result = (await runtimeRead(
          "mail.mailbox.options",
          { query },
          signal,
          "1.0.0",
        )) as { items: MailboxOption[] };
        return result.items.filter(permitted);
      }}
      itemId={(item) => item.id}
      itemLabel={(item) =>
        "emailAddress" in item
          ? t(item.shared ? "shared.businessLabel" : "shared.personalLabel", {
              name: item.name,
              address: item.emailAddress,
            })
          : item.name
      }
      onSelect={(item) => onChange(item.id)}
    />
  );
}

export function MailboxSwitcher({
  data,
  props,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("mail");
  const [params, setParams] = useSearchParams();
  const mailboxes = (data as { items: MailboxOption[] } | null)?.items ?? [];
  if (!mailboxes.length && !params.has("mailboxId")) return null;
  return (
    <div className="w-full min-w-0 max-w-md">
      <MailboxPicker
        mailboxes={mailboxes}
        disabled={readOnly}
        selected={Number(params.get("mailboxId"))}
        folder={String(props.folder)}
        label={t("shared.switch")}
        onChange={(value) => {
          const next = new URLSearchParams(params);
          if (value) next.set("mailboxId", String(value));
          else next.delete("mailboxId");
          next.delete("page");
          setParams(next);
        }}
      />
    </div>
  );
}
