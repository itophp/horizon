import { useId, useState } from "react";
import { ArrowDownToLine, Filter, RotateCcw, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { SelectField, UsageCard } from "./controls";
import { UsageFilter } from "./filter";
import {
  dateOnly,
  displayedDateRange,
  grains,
  periods,
  requestStates,
  shiftDay,
  usageStates,
  type Patch,
  type Range,
} from "./dashboard-state";

export function UsageFilters({
  base,
  period,
  grain,
  from,
  to,
  text,
  status,
  canSelectWorkspace,
  lastAt,
  formatTime,
  canReset,
  reset,
  update,
  exportAction,
  notice,
}: {
  base: Range;
  period: string;
  grain: string;
  from: string;
  to: string;
  text: (label: string) => string;
  status: (value: string) => string;
  canSelectWorkspace: boolean;
  lastAt?: string;
  formatTime: (value: string) => string;
  canReset: boolean;
  reset: () => void;
  update: (patch: Patch) => void;
  exportAction?: { disabled: boolean; run: () => void };
  notice?: string;
}) {
  const { t } = useTranslation("ai");
  const dateId = useId();
  const displayed = displayedDateRange(from, to, base.zone);
  const [advanced, setAdvanced] = useState(false);
  const [dateError, setDateError] = useState(false);
  const options = (values: readonly string[]) =>
    values.map((value) => ({ value, label: text(value) }));
  const statusOptions = (values: readonly string[]) => [
    { value: "", label: text("all") },
    ...values.map((value) => ({ value, label: status(value) })),
  ];
  const clearDrilldown = {
    bucketFrom: undefined,
    bucketTo: undefined,
    runRef: undefined,
  };
  const bucketActive = base.from !== from || base.to !== to;
  return (
    <UsageCard>
      <div className="flex flex-wrap items-end gap-3">
        <SelectField
          label={text("range")}
          value={period}
          options={options(periods)}
          onChange={(range) =>
            update({ range, from: undefined, to: undefined, ...clearDrilldown })
          }
        />
        <SelectField
          label={text("grain")}
          value={grain}
          options={options(["auto", ...grains])}
          onChange={(value) =>
            update({ grain: value === "auto" ? undefined : value })
          }
        />
        <UsageFilter
          field="agent"
          label={text("agent")}
          base={base}
          value={base.agent ?? ""}
          onChange={(agent) =>
            update({ agent, agentVersion: undefined, runRef: undefined })
          }
        />
        {(canSelectWorkspace || base.scope === "workspace") && (
          <SelectField
            label={text("scope")}
            value={base.scope ?? "own"}
            options={options(["own", "workspace"])}
            onChange={(scope) =>
              update({
                scope,
                agent: undefined,
                agentVersion: undefined,
                runRef: undefined,
              })
            }
          />
        )}
        <Button
          variant="outline"
          aria-expanded={advanced}
          onClick={() => setAdvanced(!advanced)}
        >
          <Filter aria-hidden />
          {text("advanced")}
        </Button>
        {canReset && (
          <Button
            variant="ghost"
            onClick={() => {
              reset();
              setDateError(false);
            }}
          >
            <RotateCcw aria-hidden />
            {text("reset")}
          </Button>
        )}
        {exportAction && (
          <Button
            className="md:ml-auto"
            variant="outline"
            disabled={exportAction.disabled}
            onClick={exportAction.run}
          >
            <ArrowDownToLine aria-hidden />
            {text("export")}
          </Button>
        )}
      </div>
      {period === "custom" && (
        <form
          key={from + to}
          className="flex flex-wrap items-end gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            const data = new FormData(event.currentTarget);
            const start = String(data.get("from") ?? "");
            const end = String(data.get("to") ?? "");
            if (!dateOnly(start) || !dateOnly(end) || end < start) {
              setDateError(true);
              return;
            }
            setDateError(false);
            update({ from: start, to: shiftDay(end, 1), ...clearDrilldown });
          }}
        >
          <Field className="w-auto" data-invalid={dateError || undefined}>
            <FieldLabel htmlFor={`${dateId}-from`}>{text("from")}</FieldLabel>
            <Input
              id={`${dateId}-from`}
              name="from"
              type="date"
              defaultValue={displayed.start}
              aria-invalid={dateError || undefined}
              aria-describedby={dateError ? `${dateId}-error` : undefined}
              required
            />
          </Field>
          <Field className="w-auto" data-invalid={dateError || undefined}>
            <FieldLabel htmlFor={`${dateId}-to`}>{text("to")}</FieldLabel>
            <Input
              id={`${dateId}-to`}
              name="to"
              type="date"
              defaultValue={displayed.end}
              aria-invalid={dateError || undefined}
              aria-describedby={dateError ? `${dateId}-error` : undefined}
              required
            />
          </Field>
          <Button type="submit">
            <Filter aria-hidden />
            {text("apply")}
          </Button>
          {dateError && (
            <p id={`${dateId}-error`} role="alert" className="text-destructive">
              {text("dateError")}
            </p>
          )}
        </form>
      )}
      {advanced && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {(["version", "origin", "provider", "model", "scene"] as const).map(
            (field) => {
              const name = field === "version" ? "agentVersion" : field;
              return (
                <UsageFilter
                  key={field}
                  field={field}
                  label={text(field)}
                  base={base}
                  value={base[name] ?? ""}
                  onChange={(value) =>
                    update({ [name]: value, runRef: undefined })
                  }
                />
              );
            },
          )}
          <SelectField
            label={text("status")}
            value={base.status ?? ""}
            options={statusOptions(requestStates)}
            onChange={(value) => update({ status: value })}
          />
          <SelectField
            label={text("usageStatus")}
            value={base.usageStatus ?? ""}
            options={statusOptions(usageStates)}
            onChange={(value) => update({ usageStatus: value })}
          />
          {base.scope === "workspace" &&
            (["organization", "department", "account"] as const).map(
              (field) => {
                const name = `${field}Id` as const;
                return (
                  <UsageFilter
                    key={field}
                    field={field}
                    label={text(field)}
                    base={base}
                    value={base[name]?.toString() ?? ""}
                    onChange={(value) =>
                      update({ [name]: value, runRef: undefined })
                    }
                  />
                );
              },
            )}
          <FieldLabel>
            <Checkbox
              checked={!base.agentOnly}
              onCheckedChange={(checked) =>
                update({ calls: checked ? "all" : undefined })
              }
            />
            {text("allAI")}
          </FieldLabel>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
        <span>
          {text("zone")} {base.zone}
        </span>
        {lastAt && (
          <span>{t("usage.updated", { date: formatTime(lastAt) })}</span>
        )}
        {(bucketActive || base.runRef) && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => update(clearDrilldown)}
          >
            <X aria-hidden />
            {base.runRef
              ? text("runFilter")
              : t("usage.bucketFilter", {
                  from: formatTime(base.from),
                  to: formatTime(base.to),
                })}
          </Button>
        )}
      </div>
      {notice && (
        <p role="status" className="text-sm">
          {notice}
        </p>
      )}
    </UsageCard>
  );
}
