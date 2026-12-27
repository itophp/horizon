import { useState } from "react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { CalendarClock } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FormField } from "@/components/shared/form-field";
import { ErrorBanner } from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";

const expiry = ack.extend({ idExpiry: z.string() });
const draft = z.object({ idExpiry: z.iso.date() });

export function ExpiryEditor(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const employee = ack.safeParse(runtime.data);
  if (!employee.success) return null;
  return (
    <Editor
      runtime={runtime}
      employee={employee.data}
      key={identity + employee.data.id}
    />
  );
}

function Editor({
  runtime,
  employee,
}: {
  runtime: RuntimeProps;
  employee: z.infer<typeof ack>;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [record, setRecord] = useState<z.infer<typeof expiry>>();
  const [saved, setSaved] = useState(false);
  const form = useForm({
    resolver: zodResolver(draft),
    defaultValues: { idExpiry: "" },
  });
  if (!api.can("inspect", "hr.reminder.getExpiry")) return null;
  const edit =
    record?.idExpiry === "" && api.can("save", "hr.reminder.setExpiry");
  function close() {
    setRecord(undefined);
    api.clear();
    form.reset();
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        disabled={!!api.busy}
        onClick={() => {
          setSaved(false);
          void api.run("inspect", async (signal) =>
            setRecord(
              await api.request("inspect", { id: employee.id }, expiry, signal),
            ),
          );
        }}
      >
        <CalendarClock aria-hidden />
        {t("reminders.getExpiry")}
      </Button>
      {saved && (
        <span role="status" className="text-sm">
          {t("reminders.saved")}
        </span>
      )}
      {!record && !!api.error && <ErrorBanner error={api.error} />}
      {record && (
        <LifecycleDialog
          title={t("reminders.getExpiry")}
          description={
            edit
              ? t("reminders.hint")
              : t("reminders.current", {
                  date: record.idExpiry || t("roster.empty"),
                })
          }
          action={t(edit ? "reminders.setExpiry" : "reminders.close")}
          api={api}
          dirty={form.formState.isDirty}
          stale={
            record.id !== employee.id || record.revision !== employee.revision
          }
          close={close}
          submit={
            edit
              ? form.handleSubmit((value) =>
                  api.run("save", async (signal) => {
                    await api.request(
                      "save",
                      { id: record.id, revision: record.revision, ...value },
                      ack,
                      signal,
                      true,
                    );
                    close();
                    setSaved(true);
                    await api.emit("reload");
                  }),
                )
              : (event) => {
                  event.preventDefault();
                  close();
                }
          }
        >
          {edit && (
            <FormField
              label={t("fields.idExpiry")}
              error={
                form.formState.errors.idExpiry
                  ? t("reminders.invalidDate")
                  : undefined
              }
            >
              <Input type="date" required {...form.register("idExpiry")} />
            </FormField>
          )}
        </LifecycleDialog>
      )}
    </div>
  );
}
