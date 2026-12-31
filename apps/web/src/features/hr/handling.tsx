import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Projection, Provisioning } from "./access";
import { Route } from "./approval-route";
import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { z } from "zod";
import {
  CalendarClock,
  CheckCircle2,
  FileSearch,
  RefreshCw,
  Send,
  XCircle,
} from "lucide-react";
import { FormField } from "@/components/shared/form-field";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import { EditorDialog, ErrorBanner } from "@/features/identity/shared";
import { CancelOnboarding } from "./cancel-onboarding";
import { ack, accessResult, type Dossier, isFilled, textOf } from "./contract";
import type { Actions } from "./runtime";

type Decision = "submit" | "confirm" | "reschedule" | "cancel";
const fields = z.object({
  applicant: z.number(),
  actualDate: z.string(),
  arrivalDate: z.string(),
  reason: z.string().trim(),
});

export function Handling({
  record,
  api,
  dirty,
}: {
  record: Dossier;
  api: Actions;
  dirty: boolean;
}) {
  const { t } = useTranslation("hr");
  const { employee, status, stage, approval, assignments, registration } =
    record;
  const [decision, setDecision] = useState<Decision>();
  const form = useForm({
    resolver: zodResolver(fields),
    defaultValues: {
      applicant:
        assignments.length === 1
          ? assignments[0].id
          : (assignments.find((d) => d.main)?.id ?? 0),
      actualDate: "",
      arrivalDate: "",
      reason: "",
    },
  });
  const key = { id: record.id, revision: record.revision };

  const busy = !!api.busy;
  const locked = dirty || busy;
  const canProvision =
    api.can("provision", "hr.provisioning.run") &&
    employee.preflight !== "access";
  const withSetup = canProvision && !employee.preflight;
  const maySubmit = approval.applicantId === api.accountId;

  const missing = (keys: string[]) =>
    keys.some((k) => !isFilled(record.profile[k]));
  function show(action: Decision | undefined) {
    api.clear();
    form.reset();
    setDecision(action);
  }
  const preview = form.handleSubmit(({ applicant }) =>
    api.run("preview", async (signal) => {
      if (!applicant) {
        form.setError("applicant", { message: "required" });
        return;
      }
      await api.request(
        "preview",
        { ...key, applicantDepartmentId: applicant },
        ack,
        signal,
        true,
      );
      await api.emit("reload");
    }),
  );
  const act = form.handleSubmit((input) =>
    api.run(decision ?? "", async (signal) => {
      if (!decision || decision === "cancel") return;
      if (
        (decision === "confirm" && !input.actualDate) ||
        (decision === "reschedule" && (!input.arrivalDate || !input.reason))
      ) {
        form.setError("root", { message: "required" });
        return;
      }
      if (decision === "confirm") {
        const receipt = await api.request(
          "confirm",
          { ...key, actualDate: input.actualDate },
          ack,
          signal,
          true,
        );
        if (withSetup) {
          setDecision(undefined);
          try {
            await api.request("provision", receipt, accessResult, signal, true);
          } finally {
            if (!signal.aborted) await api.emit("reload");
          }
          return;
        }
      } else {
        const extra =
          decision === "submit"
            ? { previewId: approval.previewId }
            : { arrivalDate: input.arrivalDate, reason: input.reason };
        await api.request(decision, { ...key, ...extra }, ack, signal, true);
      }
      setDecision(undefined);
      await api.emit("reload");
    }),
  );
  return (
    <div className="grid min-w-0 gap-5">
      <p className="text-sm text-muted-foreground">{t("guidance." + status)}</p>
      {dirty && (
        <p role="status" className="text-sm font-medium">
          {t("saveFirst")}
        </p>
      )}
      <Route record={record} api={api} />
      {status === "ready" && <Projection record={record} />}
      {stage === "confirmed" && (
        <Provisioning
          record={record}
          api={api}
          dirty={dirty}
          key={record.revision}
        />
      )}
      {(status === "draft" || status === "preview") &&
        api.can("preview", "hr.onboarding.preview") && (
          <form className="flex flex-wrap items-end gap-3" onSubmit={preview}>
            <Controller
              control={form.control}
              name="applicant"
              render={({ field, fieldState }) => (
                <div className="grid gap-1.5">
                  <span className="text-sm font-medium">
                    {t("applicantDepartment")}
                  </span>
                  <DirectoryReference
                    source={api.directory("assignments")}
                    id={field.value}
                    onChange={field.onChange}
                    label={t("applicantDepartment")}
                    disabled={locked}
                  />
                  {fieldState.error && (
                    <p role="alert" className="text-sm text-destructive">
                      {t("selectAssignment")}
                    </p>
                  )}
                </div>
              )}
            />
            <Button
              type="submit"
              disabled={
                locked ||
                missing(registration.approvalFields) ||
                !assignments.length
              }
              variant={status === "preview" ? "outline" : "default"}
            >
              <FileSearch />
              {t("preview")}
            </Button>
            {!assignments.length && (
              <span className="text-sm text-muted-foreground">
                {t("noAssignment")}
              </span>
            )}
          </form>
        )}
      <div className="flex flex-wrap items-center gap-2">
        {status === "preview" &&
          maySubmit &&
          api.can("submit", "hr.onboarding.submit") && (
            <Button
              type="button"
              disabled={locked}
              onClick={() => show("submit")}
            >
              <Send />
              {t("submit")}
            </Button>
          )}
        {status === "ready" && api.can("confirm", "hr.onboarding.confirm") && (
          <Button
            type="button"
            disabled={locked || missing(registration.arrivalFields)}
            onClick={() => show("confirm")}
          >
            <CheckCircle2 />
            {t("confirm")}
          </Button>
        )}
        {status === "ready" &&
          api.can("reschedule", "hr.onboarding.reschedule") && (
            <Button
              type="button"
              variant="outline"
              disabled={locked}
              onClick={() => show("reschedule")}
            >
              <CalendarClock />
              {t("reschedule")}
            </Button>
          )}
        {api.can("reload", "hr.onboarding.get") && (
          <Button
            type="button"
            variant="outline"
            disabled={locked}
            onClick={() => api.emit("reload")}
          >
            <RefreshCw />
            {t("refresh")}
          </Button>
        )}
        {stage !== "confirmed" &&
          stage !== "cancelled" &&
          api.can("cancel", "hr.onboarding.cancel") && (
            <Button
              type="button"
              variant="ghost"
              className="text-destructive"
              disabled={locked}
              onClick={() => show("cancel")}
            >
              <XCircle />
              {t("cancel")}
            </Button>
          )}
      </div>
      {decision === "cancel" && (
        <CancelOnboarding
          api={api}
          target={{ ...key, name: textOf(record.profile.name) }}
          close={() => show(undefined)}
        />
      )}
      {decision && decision !== "cancel" && (
        <EditorDialog
          open
          onOpenChange={(open) => {
            if (!busy && !open) show(undefined);
          }}
          title={t(decision)}
          description={t(
            decision === "confirm" && !withSetup
              ? "confirmHelp.pending"
              : "confirmHelp." + decision,
          )}
        >
          <form className="grid gap-4" onSubmit={act}>
            {decision === "confirm" && (
              <FormField label={t("actualDate")}>
                <Input type="date" required {...form.register("actualDate")} />
              </FormField>
            )}
            {decision === "confirm" && <Projection record={record} />}
            {decision === "reschedule" && (
              <FormField label={t("newDate")}>
                <Input type="date" required {...form.register("arrivalDate")} />
              </FormField>
            )}
            {decision === "reschedule" && (
              <FormField label={t("reason")}>
                <Textarea
                  required
                  maxLength={1000}
                  {...form.register("reason")}
                />
              </FormField>
            )}
            {form.formState.errors.root && (
              <p role="alert" className="text-sm text-destructive">
                {t("required")}
              </p>
            )}
            {!!api.error && <ErrorBanner error={api.error} />}
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => show(undefined)}
              >
                {t("back")}
              </Button>
              <Button type="submit" disabled={busy}>
                <CheckCircle2 />
                {t(decision)}
              </Button>
            </div>
          </form>
        </EditorDialog>
      )}
    </div>
  );
}
