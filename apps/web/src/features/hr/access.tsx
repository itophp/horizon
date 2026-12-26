import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Controller, useForm, useWatch } from "react-hook-form";
import { z } from "zod";
import { zodResolver } from "@hookform/resolvers/zod";
import { RefreshCw, UserPlus } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { EditorDialog, ErrorBanner, Loading } from "@/features/identity/shared";
import {
  accessResult,
  provisionRecord,
  textOf,
  type ProvisionRecord,
} from "./contract";
import { useHR, useScopeKey, type Actions, type RuntimeProps } from "./runtime";

export function Projection({ record }: { record: ProvisionRecord }) {
  const { t } = useTranslation("hr");
  const { profile, employee } = record;
  return (
    <div className="grid gap-2 text-sm">
      <p>{t("projectionHelp")}</p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 rounded-lg bg-muted/50 p-3">
        {Object.entries({
          name: profile.name,
          employeeNo: profile.employeeNo,
          departmentId: record.department,
          job: profile.job,
          mobile: profile.mobile,
        }).map(([k, value]) => (
          <div className="contents" key={k}>
            <dt className="text-muted-foreground">{t("fields." + k)}</dt>
            <dd className="wrap-anywhere">
              {textOf(value) || t("emptyField")}
            </dd>
          </div>
        ))}
      </dl>
      {employee.externalDepartment > 0 && (
        <p>{t("mappedDepartment", { name: record.department })}</p>
      )}
      {employee.preflight && (
        <p role="status" className="font-medium">
          {t("issue." + employee.preflight)}
        </p>
      )}
    </div>
  );
}

export function AccountSetup(props: RuntimeProps) {
  const { t } = useTranslation("hr");
  const scope = useScopeKey();
  const api = useHR(props);
  if (!props.data) return <Loading />;
  const parsed = provisionRecord.safeParse(props.data);
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const record = parsed.data;
  return (
    <Card key={scope + record.id} className="grid min-w-0 gap-4 p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">{textOf(record.profile.name)}</h2>
        <Button
          variant="outline"
          disabled={!!api.busy}
          onClick={() => api.emit("reload")}
        >
          <RefreshCw />
          {t("refresh")}
        </Button>
      </div>
      {!!api.error && <ErrorBanner error={api.error} />}
      <Projection record={record} />
      <Provisioning
        key={record.revision}
        record={record}
        api={api}
        dirty={false}
      />
    </Card>
  );
}

const schema = z.object({ attest: z.boolean() });
export function Provisioning({
  record,
  api,
  dirty,
}: {
  record: ProvisionRecord;
  api: Actions;
  dirty: boolean;
}) {
  const { t } = useTranslation("hr");
  const [open, setOpen] = useState(false);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { attest: false },
  });
  const attested = useWatch({ control: form.control, name: "attest" });
  const { employee } = record;
  const verifyOwner = employee.issue === "verifyOwner";
  const canAct =
    !["complete", "review"].includes(employee.state) &&
    employee.preflight !== "access" &&
    api.can("provision", "hr.provisioning.run");
  const busy = !!api.busy;
  function show(value: boolean) {
    if (!busy) {
      api.clear();
      form.reset();
      setOpen(value);
    }
  }
  const run = form.handleSubmit(({ attest }) =>
    api.run("provision", async (signal) => {
      setOpen(false);
      try {
        await api.request(
          "provision",
          {
            id: record.id,
            revision: record.revision,
            verifiedOwnership: verifyOwner && attest,
          },
          accessResult,
          signal,
          true,
        );
      } finally {
        if (!signal.aborted) await api.emit("reload");
      }
    }),
  );
  return (
    <section className="grid gap-3">
      <div className="grid gap-2 text-sm">
        <h3 className="font-medium">{t("provision." + employee.state)}</h3>
        {!!employee.issue && (
          <p role="status">{t("issue." + employee.issue)}</p>
        )}
        {employee.username && <p>{t("login", { name: employee.username })}</p>}
        {employee.accountStatus && (
          <p>{t("accountStatus." + employee.accountStatus)}</p>
        )}
        {employee.roles && (
          <p>
            {employee.roles.length
              ? t("roles", { roles: employee.roles.join(" · ") })
              : t("noRoles")}
          </p>
        )}
        {employee.activation > 0 && (
          <p>{t("activation." + employee.activation)}</p>
        )}
        {employee.state === "complete" && (
          <p className="text-muted-foreground">{t("permissionHelp")}</p>
        )}
      </div>
      {canAct && (
        <div>
          <Button
            type="button"
            disabled={busy || dirty}
            onClick={() => show(true)}
          >
            <UserPlus />
            {t("resumeAction." + employee.state)}
          </Button>
        </div>
      )}
      {open && (
        <EditorDialog
          open
          onOpenChange={show}
          title={t("resumeAction." + employee.state)}
          description={t("confirmHelp.provision")}
        >
          <form className="grid gap-4" onSubmit={run}>
            <Projection record={record} />
            {verifyOwner && (
              <Controller
                name="attest"
                control={form.control}
                render={({ field }) => (
                  <label className="flex items-start gap-2 text-sm">
                    <Checkbox
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                    {t("attest")}
                  </label>
                )}
              />
            )}
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => show(false)}
              >
                {t("back")}
              </Button>
              <Button
                type="submit"
                disabled={dirty || busy || (verifyOwner && !attested)}
              >
                <UserPlus />
                {t("resumeAction." + employee.state)}
              </Button>
            </div>
          </form>
        </EditorDialog>
      )}
    </section>
  );
}
