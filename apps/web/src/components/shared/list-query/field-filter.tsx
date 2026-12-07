import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { RuleInputs } from "./rule-inputs";
import {
  applyListQuery,
  filterValue,
  initialRule,
  type ListFilter,
  type ListQueryModel,
} from "./model";
import type { RuntimeListFilterField } from "@/api/generated/runtime";
import { Check, Funnel, Plus, Trash2 } from "lucide-react";
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover";

export function FieldFilter({
  state,
  field,
  compact = false,
}: {
  state: ListQueryModel;
  field: RuntimeListFilterField;
  compact?: boolean;
}) {
  const { t } = useTranslation("runtime");
  const [open, setOpen] = useState(false);
  const [error, setError] = useState(false);
  const [rows, setRows] = useState<{ id: number; rule: ListFilter }[]>([]);
  const current = state.filters.filter((item) => item.key === field.key);
  const active = current.length > 0;
  const name = t(field.labelKey);
  function save(filters: ListFilter[]) {
    if (applyListQuery(state, filters)) setOpen(false);
    else setError(true);
  }
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setRows(
            (active ? current : [initialRule(field)]).map((rule, id) => ({
              id,
              rule,
            })),
          );
          setError(false);
        }
        setOpen(next);
      }}
    >
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant={compact ? "ghost" : "outline"}
            size={compact ? "icon-xs" : "sm"}
            aria-label={t("filters.by", { field: name })}
            title={t("filters.by", { field: name })}
            className={active ? "text-foreground" : "text-muted-foreground"}
          />
        }
      >
        <Funnel
          aria-hidden
          className={active ? "fill-current/25 stroke-[2.25]" : undefined}
        />
        {!compact && name}
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-72 max-w-[calc(100vw-2rem)] gap-3 p-3"
      >
        <div className="flex items-center justify-between gap-2">
          <PopoverTitle>{t("filters.by", { field: name })}</PopoverTitle>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t("filters.addRule")}
            title={t("filters.addRule")}
            onClick={() => {
              setRows((previous) => [
                ...previous,
                {
                  id: (previous.at(-1)?.id ?? 0) + 1,
                  rule: initialRule(field),
                },
              ]);
              setError(false);
            }}
          >
            <Plus aria-hidden />
          </Button>
        </div>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            save([
              ...state.filters.filter((item) => item.key !== field.key),
              ...rows.map(({ rule }) => filterValue(field, rule)),
            ]);
          }}
        >
          {rows.length > 1 && (
            <p className="text-xs text-muted-foreground">
              {t("filters.matchAll")}
            </p>
          )}
          <div className="grid max-h-[45dvh] gap-2 overflow-y-auto">
            {rows.map(({ id, rule }) => (
              <div
                key={id}
                className="grid grid-flow-col auto-cols-max grid-cols-[minmax(5rem,0.8fr)_minmax(0,1.2fr)] items-center gap-2"
              >
                <RuleInputs
                  field={field}
                  rule={rule}
                  onChange={(updated) => {
                    setRows((previous) =>
                      previous.map((row) =>
                        row.id === id ? { id, rule: updated } : row,
                      ),
                    );
                    setError(false);
                  }}
                />
                {rows.length > 1 && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t("filters.removeRule")}
                    title={t("filters.removeRule")}
                    onClick={() => {
                      setRows((previous) =>
                        previous.filter((row) => row.id !== id),
                      );
                      setError(false);
                    }}
                  >
                    <Trash2 aria-hidden />
                  </Button>
                )}
              </div>
            ))}
          </div>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {t("filters.invalid")}
            </p>
          )}
          <div className="flex items-center justify-end gap-2 border-t pt-2">
            {active && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() =>
                  save(state.filters.filter((item) => item.key !== field.key))
                }
              >
                <Trash2 />
                {t("filters.clear")}
              </Button>
            )}
            <Button type="submit" size="sm">
              <Check />
              {t("filters.apply")}
            </Button>
          </div>
        </form>
      </PopoverContent>
    </Popover>
  );
}
