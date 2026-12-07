import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ArrowRight, Search } from "lucide-react";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { applyListQuery, conditionLabels, type ListQueryModel } from "./model";

export function QuickSearch({
  state,
  primary,
  onResult,
}: {
  state: ListQueryModel;
  primary: RuntimeListFilterField;
  onResult: (ok: boolean) => void;
}) {
  const { t } = useTranslation("runtime");
  const [key, setKey] = useState(primary.key);
  const [text, setText] = useState("");
  const fields = state.fields.filter((field) => field.valueType === "string");
  const search = fields.find((field) => field.key === key) ?? primary;
  return (
    <form
      className="flex h-8 w-64 min-w-0 max-w-full items-center gap-2 rounded-lg border border-input bg-background ps-2.5 pe-1 transition-colors focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/20"
      onSubmit={(event) => {
        event.preventDefault();
        if (!text.trim()) return;
        const rule = {
          key: search.key,
          condition: search.defaultCondition,
          value: text.trim(),
        };
        const exists = state.filters.some(
          (f) =>
            f.key === rule.key &&
            f.condition === rule.condition &&
            f.value === rule.value,
        );
        const ok = exists || applyListQuery(state, [...state.filters, rule]);
        onResult(ok);
        if (ok) setText("");
      }}
    >
      <Search aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
      {fields.length > 1 && (
        <ChoiceSelect
          size="sm"
          className="h-6 max-w-[45%] shrink-0 rounded-none border-0 border-e border-border bg-transparent ps-0 pe-2 shadow-none dark:bg-transparent"
          aria-label={t("filters.searchScope")}
          value={search.key}
          onChange={setKey}
          options={fields.map((f) => ({
            value: f.key,
            label: t(f.labelKey),
          }))}
        />
      )}
      <Input
        className="h-full min-w-0 flex-1 border-0 bg-transparent p-0 text-sm shadow-none focus-visible:ring-0 dark:bg-transparent"
        aria-label={t(search.labelKey)}
        title={t("filters.searchTarget", {
          field: t(search.labelKey),
          condition: t(conditionLabels[search.defaultCondition]),
        })}
        placeholder={
          fields.length > 1
            ? t("filters.keywordPlaceholder")
            : t(search.labelKey)
        }
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          onResult(true);
        }}
      />
      {text.trim() && (
        <Button
          type="submit"
          variant="ghost"
          size="icon-xs"
          aria-label={t("filters.search")}
        >
          <ArrowRight />
        </Button>
      )}
    </form>
  );
}
