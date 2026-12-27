import { useMemo, useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { ClipboardPaste } from "lucide-react";
import { Controller, useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import {
  type AdminColumn,
  DataTable,
  ErrorBanner,
} from "@/features/identity/shared";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { type Actions, type RuntimeProps, useHR, useScopeKey } from "./runtime";
import {
  readSalaryRows,
  salaryHeader,
  type SalaryRow,
} from "./salary-import-rows";

const batch = z.object({
  payerId: z.number().positive(),
  text: z.string().trim().min(1),
});
const receipt = z.object({ count: z.number().int().positive() });

export function SalaryImport(runtime: RuntimeProps) {
  const scope = useScopeKey();
  return <ImportAction key={scope} runtime={runtime} />;
}

function ImportAction({ runtime }: { runtime: RuntimeProps }) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [open, setOpen] = useState(false);
  const [count, setCount] = useState<number>();
  if (
    !api.can("import", "hr.salary.import") ||
    !api.permissions.includes("hr.salary.get") ||
    !api.directory("payer").allowed
  )
    return null;
  return (
    <>
      <Button
        variant="outline"
        disabled={!!api.busy}
        onClick={() => {
          api.clear();
          setCount(undefined);
          setOpen(true);
        }}
      >
        <ClipboardPaste aria-hidden />
        {t("salaryImport.title")}
      </Button>
      {count !== undefined && (
        <p role="status" className="text-sm text-muted-foreground">
          {t("salaryImport.success", { count })}
        </p>
      )}
      {open ? (
        <ImportForm
          api={api}
          close={(result) => {
            api.clear();
            setOpen(false);
            setCount(result);
          }}
        />
      ) : api.error ? (
        <ErrorBanner error={api.error} />
      ) : null}
    </>
  );
}

function ImportForm({
  api,
  close,
}: {
  api: Actions;
  close: (result?: number) => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(batch),
    defaultValues: { payerId: 0, text: "" },
  });
  const text = useWatch({ control: form.control, name: "text" });
  const { rows, issue } = useMemo(() => readSalaryRows(text), [text]);
  const submit = form.handleSubmit(({ payerId }) => {
    if (issue) return;
    return api.run("import", async (signal) => {
      const result = await api.request(
        "import",
        { payerId, rows },
        receipt,
        signal,
        true,
      );
      close(result.count);
      await api.emit("reload");
    });
  });
  return (
    <LifecycleDialog
      title={t("salaryImport.title")}
      description={t("salaryImport.help")}
      action={t("salaryImport.submit")}
      api={api}
      dirty={form.formState.isDirty}
      stale={false}
      close={() => close()}
      submit={submit}
      wide
    >
      <Controller
        control={form.control}
        name="payerId"
        render={({ field, fieldState }) => (
          <DirectoryField
            required
            label={t("salaryImport.payer")}
            api={api}
            source="payer"
            id={field.value}
            invalid={fieldState.invalid}
            onChange={field.onChange}
          />
        )}
      />
      <div className="grid min-w-0 gap-2">
        <p className="text-sm text-muted-foreground">
          {t("salaryImport.format")}
        </p>
        <code className="overflow-x-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre select-all">
          {salaryHeader}
        </code>
        <p className="text-sm text-muted-foreground">
          {t("salaryImport.fixedHelp")}
        </p>
      </div>
      <FormField
        label={t("salaryImport.input")}
        error={form.formState.errors.text ? "required" : undefined}
      >
        <Textarea
          rows={5}
          spellCheck={false}
          autoComplete="off"
          className="max-h-56 font-mono text-sm whitespace-pre"
          {...form.register("text")}
        />
      </FormField>
      {text && issue && (
        <Alert variant="destructive">
          {t("salaryImport.error", {
            line: issue.line,
            detail: t("salaryImport.issues." + issue.field),
          })}
        </Alert>
      )}
      {rows.length > 0 && <Preview rows={rows} />}
    </LifecycleDialog>
  );
}

function Preview({ rows }: { rows: SalaryRow[] }) {
  const { t } = useTranslation("hr");
  const columns = useMemo<AdminColumn<SalaryRow>[]>(
    () => [
      {
        id: "employeeNo",
        header: t("salaryImport.employeeNo"),
        cell: (r) => r.employeeNo,
      },
      { id: "day", header: t("salaryImport.day"), cell: (r) => r.day },
      {
        id: "plan",
        header: t("salaryImport.plan"),
        cell: (r) =>
          t("salaryImport.planVersion", {
            code: r.planCode,
            version: r.version,
          }),
      },
      {
        id: "standard",
        header: t("salaryImport.standard"),
        cell: (r) => r.standard,
      },
      {
        id: "target",
        header: t("salaryImport.target"),
        cell: (r) => r.target ?? t("salaryImport.blank"),
      },
      {
        id: "fixed",
        header: t("salaryImport.fixed"),
        cell: (r) =>
          r.fixed.length
            ? r.fixed.map((item) => (
                <div key={item.code}>
                  {t("salaryImport.fixedAmount", {
                    code: item.code,
                    amount: item.amount,
                  })}
                </div>
              ))
            : t("salaryImport.blank"),
      },
      {
        id: "reason",
        header: t("salaryImport.reason"),
        cell: (r) => r.reason || t("salaryImport.blank"),
      },
    ],
    [t],
  );
  return (
    <div className="grid min-w-0 gap-2">
      <p role="status" className="text-sm font-medium">
        {t("salaryImport.preview", { count: rows.length })}
      </p>
      <div className="max-h-64 overflow-auto">
        <DataTable
          rows={rows.map((row) => ({ ...row, id: row.employeeNo }))}
          columns={columns}
          emptyMessage={t("salaryImport.issues.empty")}
        />
      </div>
    </div>
  );
}
