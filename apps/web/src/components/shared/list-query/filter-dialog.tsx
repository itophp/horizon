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
import { Check, Funnel, Plus, Trash2, X } from "lucide-react";
import { ChoiceSelect } from "@/components/shared/choice-select";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";

export function FilterDialog({ state }: { state: ListQueryModel }) {
  const { t } = useTranslation("runtime");
  const [open, setOpen] = useState(false);
  const [error, setError] = useState(false);
  const [rows, setRows] = useState<{ id: number; rule: ListFilter }[]>([]);
  const primary =
    state.fields.find((field) => field.defaultVisible) ?? state.fields[0];
  function addRule() {
    const field =
      state.fields.find((f) => !rows.some(({ rule }) => rule.key === f.key)) ??
      primary;
    setRows([
      ...rows,
      { id: (rows.at(-1)?.id ?? 0) + 1, rule: initialRule(field) },
    ]);
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setError(false);
          setRows(
            (state.filters.length ? state.filters : [initialRule(primary)]).map(
              (rule, id) => ({ rule, id }),
            ),
          );
        }
        setOpen(next);
      }}
    >
      <DialogTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="icon"
            aria-label={t("filters.custom")}
            title={t("filters.custom")}
          />
        }
      >
        <Funnel aria-hidden />
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader className="pr-6">
          <DialogTitle>{t("filters.custom")}</DialogTitle>
          <DialogDescription>{t("filters.matchAll")}</DialogDescription>
        </DialogHeader>
        <form
          className="grid min-h-0 gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            const filters = rows.map(({ rule }) =>
              filterValue(
                state.fields.find((f) => f.key === rule.key)!,
                rule,
              ),
            );
            if (applyListQuery(state, filters)) setOpen(false);
            else setError(true);
          }}
        >
          <div className="grid max-h-[55dvh] gap-2 overflow-y-auto rounded-lg border bg-muted/25 p-3">
            {rows.map(({ id, rule }) => {
              const field = state.fields.find((f) => f.key === rule.key)!;
              function update(rule: ListFilter) {
                setRows(
                  rows.map((row) => (row.id === id ? { id, rule } : row)),
                );
              }
              return (
                <div
                  key={id}
                  className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,.85fr)_minmax(0,1.5fr)_auto]"
                >
                  <ChoiceSelect
                    className="w-full min-w-0 max-sm:col-span-2"
                    aria-label={t("filters.field")}
                    value={field.key}
                    onChange={(key) =>
                      update(
                        initialRule(state.fields.find((f) => f.key === key)!),
                      )
                    }
                    options={state.fields.map((f) => ({
                      value: f.key,
                      label: t(f.labelKey),
                    }))}
                  />
                  <div className="grid min-w-0 grid-cols-2 gap-2 sm:contents">
                    <RuleInputs field={field} rule={rule} onChange={update} />
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t("filters.removeRule")}
                    onClick={() => setRows(rows.filter((r) => r.id !== id))}
                  >
                    <Trash2 />
                  </Button>
                </div>
              );
            })}
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="justify-self-start"
              onClick={addRule}
            >
              <Plus />
              {t("filters.addRule")}
            </Button>
          </div>
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {t("filters.invalid")}
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
            >
              <X />
              {t("common:actions.cancel")}
            </Button>
            <Button type="submit">
              <Check />
              {t("filters.apply")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
