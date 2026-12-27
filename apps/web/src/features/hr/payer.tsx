import { zodResolver } from "@hookform/resolvers/zod";
import { Plus, UserRoundPlus, Users } from "lucide-react";
import { useState } from "react";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Input } from "@/components/ui/input";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { ack } from "./contract";
import { DirectoryField, LifecycleDialog } from "./lifecycle-dialog";
import { type Actions, type RuntimeProps, useHR, useScopeKey } from "./runtime";

const payer = z.object({ id: z.string(), name: z.string(), code: z.string() });
const grant = z.object({
  id: z.number(),
  name: z.string(),
  code: z.string(),
  changedAt: z.string(),
});
const detail = payer.extend({
  grants: z.array(grant),
  assignments: z.array(z.object({ id: z.string() })).optional(),
});
const source = z.union([detail, z.object({ items: z.array(payer) })]);
const selection = z.object({
  payer: z.string(),
  account: z.number(),
  changedAt: z.string(),
});
const field = z.string().trim().min(1, "required").max(255);
const register = z.object({ code: field, name: field });
const authorize = z.object({ accountId: z.number().positive("required") });

export function PayerActions(runtime: RuntimeProps) {
  const { t } = useTranslation("hr");
  const scope = useScopeKey();
  if (!runtime.data) return <Loading />;
  const record = source.safeParse(runtime.data);
  if (!record.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const data = "id" in record.data ? record.data : undefined;
  return <PayerEditor key={scope + data?.id} data={data} runtime={runtime} />;
}

function PayerEditor({
  data,
  runtime,
}: {
  data?: z.infer<typeof detail>;
  runtime: RuntimeProps;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [open, setOpen] = useState<"editor" | "assign">();
  const canAssign = !!data?.assignments && api.can("assign", "hr.payer.assign");
  const event = data ? "authorize" : "create";
  const allowed = api.can(event, "hr.payer." + event);
  const canAdd =
    allowed &&
    (!data ||
      (api.directory("accounts").allowed &&
        api.permissions.includes("identity.accounts.read")));
  const selected = selection.safeParse(runtime.dataMap?._revocation).data;
  const target =
    data && selected?.payer === data.id
      ? data.grants.find(
          (row) =>
            row.id === selected.account && row.changedAt === selected.changedAt,
        )
      : undefined;
  const revoke = !!target && allowed;
  function close() {
    api.clear();
    setOpen(undefined);
    if (selected) void api.emit("dismiss", {});
  }
  function save(input: Record<string, unknown>, eventName: string = event) {
    return api.run(eventName, async (signal) => {
      await api.request(eventName, input, ack, signal, true);
      close();
      await api.emit("reload");
    });
  }
  return (
    <>
      {canAdd && (
        <Button
          type="button"
          disabled={!!api.busy}
          onClick={() => {
            api.clear();
            setOpen("editor");
          }}
        >
          {data ? <UserRoundPlus /> : <Plus />}
          {t(data ? "payer.grant" : "payer.create")}
        </Button>
      )}
      {canAssign && (
        <Button
          type="button"
          variant="outline"
          disabled={!!api.busy}
          onClick={() => {
            api.clear();
            setOpen("assign");
          }}
        >
          <Users />
          {t("payer.assign")}
        </Button>
      )}
      {revoke && data ? (
        <LifecycleDialog
          api={api}
          title={t("payer.revoke")}
          description={t("payer.revokeHint", {
            name: target.name,
            code: target.code,
            payer: data.name,
          })}
          danger
          action={t("payer.confirmRevoke")}
          dirty={false}
          stale={false}
          close={close}
          submit={(e) => {
            e.preventDefault();
            void save({
              payerId: Number(data.id),
              accountId: target.id,
              granted: false,
            });
          }}
        />
      ) : open === "assign" && data && canAssign ? (
        <AssignmentForm
          data={data}
          api={api}
          save={(input) => save(input, "assign")}
          close={close}
        />
      ) : open === "editor" && canAdd ? (
        <PayerForm api={api} data={data} save={save} close={close} />
      ) : api.error ? (
        <ErrorBanner error={api.error} />
      ) : null}
    </>
  );
}

function PayerForm({
  api,
  data,
  save,
  close,
}: {
  api: Actions;
  data?: z.infer<typeof detail>;
  save: (input: Record<string, unknown>) => void;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const create = useForm({
    resolver: zodResolver(register),
    defaultValues: { code: "", name: "" },
  });
  const grant = useForm({
    resolver: zodResolver(authorize),
    defaultValues: { accountId: 0 },
  });
  return data ? (
    <LifecycleDialog
      title={t("payer.grant")}
      description={t("payer.grantHint", { payer: data.name, code: data.code })}
      action={t("payer.confirmGrant")}
      api={api}
      dirty={grant.formState.isDirty}
      stale={false}
      close={close}
      submit={grant.handleSubmit(({ accountId }) =>
        save({ payerId: Number(data.id), accountId, granted: true }),
      )}
    >
      <Controller
        control={grant.control}
        name="accountId"
        render={({ field, fieldState }) => (
          <DirectoryField
            label={t("payer.operator")}
            api={api}
            source="accounts"
            id={field.value}
            onChange={field.onChange}
            required
            invalid={!!fieldState.error}
          />
        )}
      />
    </LifecycleDialog>
  ) : (
    <LifecycleDialog
      title={t("payer.create")}
      description={t("payer.createHint")}
      action={t("catalog.submit")}
      api={api}
      dirty={create.formState.isDirty}
      stale={false}
      close={close}
      submit={create.handleSubmit(save)}
    >
      {(["code", "name"] as const).map((key) => (
        <FormField
          key={key}
          label={t("payer." + key)}
          error={create.formState.errors[key]?.message}
        >
          <Input {...create.register(key)} maxLength={255} required />
        </FormField>
      ))}
    </LifecycleDialog>
  );
}

const assignments = z.object({
  day: z.string().min(1, "required"),
  employeeNos: z.string().trim().min(1, "required"),
});
function AssignmentForm({
  api,
  data,
  save,
  close,
}: {
  api: Actions;
  data: z.infer<typeof detail>;
  save: (input: Record<string, unknown>) => void;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const form = useForm({
    resolver: zodResolver(assignments),
    defaultValues: { day: "", employeeNos: "" },
  });
  const { errors } = form.formState;
  return (
    <LifecycleDialog
      title={t("payer.assign")}
      description={t("payer.assignHint", { payer: data.name, code: data.code })}
      action={t("payer.confirmAssign")}
      api={api}
      dirty={form.formState.isDirty}
      stale={false}
      close={close}
      submit={form.handleSubmit(({ day, employeeNos }) =>
        save({
          payerId: Number(data.id),
          day,
          employeeNos: employeeNos
            .split(/\r?\n/)
            .map((no) => no.trim())
            .filter(Boolean),
        }),
      )}
    >
      <FormField label={t("payer.since")} error={errors.day?.message}>
        <Input type="date" required {...form.register("day")} />
      </FormField>
      <FormField
        label={t("payer.employeeNos")}
        error={errors.employeeNos?.message}
      >
        <Textarea rows={6} required {...form.register("employeeNos")} />
      </FormField>
    </LifecycleDialog>
  );
}
