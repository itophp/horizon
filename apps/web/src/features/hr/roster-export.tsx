import { useContext, useState } from "react";
import { useTranslation } from "react-i18next";
import { Download, LoaderCircle } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { BindingScope } from "@/features/application-runtime/protocol/layout-renderer";
import { downloadContent } from "@/features/governance/shared";
import { ErrorBanner } from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";

const rows = z.object({
  items: z.array(
    z.object({
      employeeNo: z.string(),
      name: z.string(),
      department: z.string(),
      job: z.string(),
      status: z.enum(["active", "probation", "regular", "departed"]),
      actualDate: z.string(),
    }),
  ),
});

// Escape spreadsheet formulas as text even when preceded by whitespace.
function csvRow(cells: string[]) {
  return cells
    .map((cell) => {
      const value = /^\s*[=+@-]/.test(cell) ? "'" + cell : cell;
      return '"' + value.replaceAll('"', '""') + '"';
    })
    .join(",");
}

export function RosterExport(props: RuntimeProps) {
  const identity = useScopeKey();
  const binding = useContext(BindingScope).roster;
  const filters = binding?.listFilter?.filters;
  if (
    !filters ||
    binding.listFilter?.invalid ||
    binding.error ||
    binding.placeholder ||
    binding.pending
  )
    return null;
  return (
    <DownloadButton
      key={identity + JSON.stringify(filters)}
      filters={filters}
      runtime={props}
    />
  );
}

function DownloadButton({
  filters,
  runtime,
}: {
  filters: unknown[];
  runtime: RuntimeProps;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [count, setCount] = useState<number>();
  if (!api.can("export", "hr.employee.export")) return null;
  function save() {
    setCount(undefined);
    void api.run("export", async (signal) => {
      const result = await api.request("export", { filters }, rows, signal);
      const header = csvRow([
        t("fields.employeeNo"),
        t("fields.name"),
        t("roster.department"),
        t("roster.job"),
        t("roster.status"),
        t("actualDate"),
      ]);
      const csv = result.items.map((row) =>
        csvRow([
          row.employeeNo,
          row.name,
          row.department,
          row.job,
          t("roster.states." + row.status),
          row.actualDate,
        ]),
      );
      downloadContent(
        "employees.csv",
        "\ufeff" + [header, ...csv].join("\r\n"),
        "text/csv;charset=utf-8",
      );
      setCount(csv.length);
    });
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        disabled={!!api.busy}
        onClick={save}
      >
        {api.busy ? (
          <LoaderCircle aria-hidden className="animate-spin" />
        ) : (
          <Download aria-hidden />
        )}
        {t(api.busy ? "roster.exporting" : "roster.export")}
      </Button>
      {count !== undefined && (
        <span role="status" className="text-sm text-muted-foreground">
          {t("roster.exported", { rows: count })}
        </span>
      )}
      {!!api.error && <ErrorBanner error={api.error} />}
    </div>
  );
}
