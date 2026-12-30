import { useTranslation } from "react-i18next";
import { zodResolver } from "@hookform/resolvers/zod";
import { Plus, Trash2 } from "lucide-react";
import { useFieldArray, useForm } from "react-hook-form";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import {
  contactFields,
  profile,
  profileFields,
  type LinkedEmployee,
  type RequestKind,
  type ServiceRequest,
} from "./self-service-contract";
import type { Actions } from "./runtime";

interface FormProps {
  api: Actions;
  stale: boolean;
  close: () => void;
  saved: () => void;
}

export function RequestEditor({
  api,
  original,
  kind,
  close,
  saved,
  stale,
}: FormProps & {
  original: Pick<LinkedEmployee, "employee" | "profile">;
  kind: RequestKind;
}) {
  const { t } = useTranslation("hr");
  const departure = kind === "departure";
  const personal = kind === "profile";
  const form = useForm({
    resolver: zodResolver(
      z.object({
        profile,
        reason: z.string().trim(),
        lastWorkingDay: z.string(),
        effectiveDate: departure ? z.string().min(1, "required") : z.string(),
      }),
    ),
    defaultValues: {
      profile: original.profile,
      reason: "",
      effectiveDate: "",
      lastWorkingDay: "",
    },
  });
  const contacts = useFieldArray({
    control: form.control,
    name: "profile.contacts",
  });
  const submit = form.handleSubmit(
    ({ profile, reason, effectiveDate, lastWorkingDay }) =>
      api.run("request", async (signal) => {
        await api.request(
          "request",
          {
            revision: original.employee.revision,
            kind,
            ...(personal ? { profile } : {}),
            ...(departure ? { effectiveDate } : {}),
            ...(departure && lastWorkingDay ? { lastWorkingDay } : {}),
            ...(!personal && reason ? { reason } : {}),
          },
          ack,
          signal,
          true,
        );
        saved();
        await api.emit("reload");
      }),
  );
  return (
    <LifecycleDialog
      title={t("selfService.kind." + kind)}
      description={t("selfService.help." + kind, {
        name: original.employee.name,
      })}
      action={t("selfService.request")}
      api={api}
      wide={personal}
      stale={stale}
      dirty={form.formState.isDirty}
      danger={departure}
      close={close}
      submit={submit}
    >
      {personal ? (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            {profileFields.map((key) => (
              <FormField
                key={key}
                label={t("fields." + key)}
                wide={key === "address"}
              >
                <Input
                  type={
                    key === "mobile"
                      ? "tel"
                      : key === "email"
                        ? "email"
                        : "text"
                  }
                  maxLength={255}
                  autoComplete="off"
                  {...form.register(`profile.${key}`)}
                />
              </FormField>
            ))}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="font-medium">{t("groups.contacts")}</h3>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() =>
                contacts.append({
                  name: "",
                  phone: "",
                  relation: "",
                  priority: "",
                })
              }
            >
              <Plus />
              {t("addRow", { label: t("groups.contacts") })}
            </Button>
          </div>
          {contacts.fields.map((field, index) => (
            <fieldset
              key={field.id}
              className="grid min-w-0 gap-3 rounded-lg border p-3 sm:grid-cols-2"
            >
              <legend className="px-1 text-sm text-muted-foreground">
                {t("selfService.contactIndex", { number: index + 1 })}
              </legend>
              {contactFields.map((key) => (
                <FormField key={key} label={t("fields." + key)}>
                  <Input
                    type={key === "phone" ? "tel" : "text"}
                    maxLength={255}
                    autoComplete="off"
                    {...form.register(`profile.contacts.${index}.${key}`)}
                  />
                </FormField>
              ))}
              <Button
                type="button"
                className="justify-self-start text-destructive"
                variant="ghost"
                size="sm"
                onClick={() => contacts.remove(index)}
              >
                <Trash2 />
                {t("selfService.removeContact", { number: index + 1 })}
              </Button>
            </fieldset>
          ))}
        </>
      ) : (
        <>
          {departure && (
            <FormField label={t("departure.lastWorkingDay")}>
              <Input type="date" {...form.register("lastWorkingDay")} />
            </FormField>
          )}
          {departure && (
            <FormField
              label={t("selfService.proposedDate")}
              error={form.formState.errors.effectiveDate?.message}
            >
              <Input type="date" required {...form.register("effectiveDate")} />
            </FormField>
          )}
          {departure && (
            <p className="text-sm text-muted-foreground">
              {t("departure.dateHint")}
            </p>
          )}
          <FormField
            label={t(
              departure ? "fields.leavingReason" : "selfService.purpose",
            )}
          >
            <Textarea rows={4} maxLength={1000} {...form.register("reason")} />
          </FormField>
        </>
      )}
    </LifecycleDialog>
  );
}

export type Decision = "approve" | "reject";

export function ReviewEditor({
  api,
  original,
  decision,
  close,
  stale,
  saved,
}: FormProps & { original: ServiceRequest; decision: Decision }) {
  const { t } = useTranslation("hr");
  const issue = decision === "approve" && original.kind === "certificate";
  const mode = decision === "reject" ? "reject" : original.kind;
  const form = useForm({
    resolver: zodResolver(
      z.object({
        certificate: issue ? z.string().trim().min(1, "required") : z.string(),
        note: z.string().trim(),
      }),
    ),
    defaultValues: { certificate: "", note: "" },
  });
  const submit = form.handleSubmit(({ certificate, note }) =>
    api.run("decide", async (signal) => {
      await api.request(
        "decide",
        {
          id: original.id,
          revision: original.revision,
          decision,
          ...(note ? { note } : {}),
          ...(issue ? { certificate } : {}),
        },
        ack,
        signal,
        true,
      );
      saved();
      await api.emit("reload");
    }),
  );
  const title = t("selfService.decision." + mode);
  return (
    <LifecycleDialog
      title={title}
      action={title}
      description={t("selfService.confirm." + mode, {
        name: original.name,
        kind: t("selfService.kind." + original.kind),
        date: original.effectiveDate,
      })}
      api={api}
      close={close}
      submit={submit}
      dirty={form.formState.isDirty}
      stale={stale}
      danger={decision === "reject"}
    >
      {issue && (
        <FormField
          label={t("selfService.certificate")}
          error={form.formState.errors.certificate?.message}
        >
          <Textarea
            required
            rows={7}
            maxLength={4000}
            {...form.register("certificate")}
          />
        </FormField>
      )}
      <FormField label={t("selfService.note")}>
        <Textarea maxLength={1000} rows={3} {...form.register("note")} />
      </FormField>
    </LifecycleDialog>
  );
}
