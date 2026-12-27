import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Calculator, Check, ClipboardCheck, Plus } from "lucide-react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { Textarea } from "@/components/ui/textarea";
import { EditorDialog, ErrorBanner, Loading } from "@/features/identity/shared";
import { type Actions, type RuntimeProps, useHR, useScopeKey } from "./runtime";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import { type Plan, source } from "./payplan-schema";
import { PlanForm } from "./payplan-forms";
import { PayPlanTrial } from "./payplan-trial";

export function PayPlanEditor(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const { t } = useTranslation("hr");
  if (!runtime.data) return <Loading />;
  const result = source.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const plan = "id" in result.data ? result.data : undefined;
  return (
    <PlanActions key={identity + plan?.id} runtime={runtime} plan={plan} />
  );
}

type Session =
  | { mode: "edit"; plan?: Plan }
  | { mode: "decide" | "apply" | "trial"; plan: Plan };

function PlanActions({
  runtime,
  plan,
}: {
  runtime: RuntimeProps;
  plan?: Plan;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [session, setSession] = useState<Session>();
  const edit =
    (!plan || plan.latest) &&
    api.can("preview", "hr.payPlan.preview") &&
    api.can("request", "hr.payPlan.request") &&
    api.directory("payer").allowed &&
    (!plan?.departmentId || api.directory("departments").allowed) &&
    (!plan?.jobId || api.directory("job").allowed);
  const decide =
    plan?.stage === "pending" &&
    !plan.own &&
    api.can("decide", "hr.payPlan.review");
  const apply =
    plan?.stage === "approved" &&
    plan.due &&
    api.can("apply", "hr.payPlan.apply");
  function close() {
    api.clear();
    setSession(undefined);
  }
  const stale = !!session?.plan && session.plan.revision !== plan?.revision;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {plan && (
        <Button
          type="button"
          variant="outline"
          onClick={() => setSession({ mode: "trial", plan })}
        >
          <Calculator />
          {t("payplan.trial")}
        </Button>
      )}
      {edit && (
        <Button
          type="button"
          variant={decide || apply ? "outline" : "default"}
          onClick={() => setSession({ mode: "edit", plan })}
        >
          <Plus />
          {t(plan ? "payplan.revise" : "payplan.create")}
        </Button>
      )}
      {decide && (
        <Button
          type="button"
          onClick={() => setSession({ mode: "decide", plan })}
        >
          <ClipboardCheck />
          {t("payplan.review")}
        </Button>
      )}
      {apply && (
        <Button
          type="button"
          onClick={() => setSession({ mode: "apply", plan })}
        >
          <Check />
          {t("payplan.apply")}
        </Button>
      )}
      {plan?.stage === "pending" && plan.own && (
        <span className="text-sm text-muted-foreground">
          {t("payplan.waiting")}
        </span>
      )}
      {plan?.stage === "approved" && !plan.due && (
        <span className="text-sm text-muted-foreground">
          {t("payplan.future")}
        </span>
      )}
      {!session && !!api.error && <ErrorBanner error={api.error} />}
      {session?.mode === "edit" && (
        <PlanForm
          api={api}
          plan={session.plan}
          close={close}
          stale={stale || !edit}
        />
      )}
      {session?.mode === "trial" && (
        <EditorDialog
          open
          wide
          onOpenChange={(open) => {
            if (!open) close();
          }}
          title={t("payplan.versionLabel", {
            name: session.plan.name,
            version: session.plan.version,
          })}
          description={t("payplan.bases." + session.plan.basis)}
        >
          <PayPlanTrial
            trial={session.plan.trial}
            basis={session.plan.basis}
            items={session.plan.items}
          />
        </EditorDialog>
      )}
      {(session?.mode === "decide" || session?.mode === "apply") && (
        <Decision
          api={api}
          plan={session.plan}
          mode={session.mode}
          close={close}
          stale={stale || !(session.mode === "decide" ? decide : apply)}
        />
      )}
    </div>
  );
}

const decision = z.object({
  decision: z.string().min(1, "required"),
  note: z.string(),
});
function Decision({
  api,
  plan,
  mode,
  stale,
  close,
}: {
  api: Actions;
  plan: Plan;
  mode: "decide" | "apply";
  stale: boolean;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const review = mode === "decide";
  const form = useForm({
    resolver: zodResolver(decision),
    defaultValues: { decision: "", note: "" },
  });
  const submit = (fields: Record<string, unknown>) =>
    api.run(mode, async (signal) => {
      await api.request(
        mode,
        { id: plan.id, revision: plan.revision, ...fields },
        ack,
        signal,
        true,
      );
      close();
      await api.emit("reload");
    });
  const action = t(review ? "payplan.review" : "payplan.apply");
  return (
    <LifecycleDialog
      api={api}
      wide
      title={t("payplan.versionLabel", {
        name: plan.name,
        version: plan.version,
      })}
      description={t(review ? "payplan.decisionHint" : "payplan.applyHint")}
      action={action}
      dirty={form.formState.isDirty}
      stale={stale}
      close={close}
      submit={
        review
          ? form.handleSubmit((v) =>
              submit({ approve: v.decision === "approve", note: v.note }),
            )
          : (e) => {
              e.preventDefault();
              void submit({});
            }
      }
    >
      <PayPlanTrial trial={plan.trial} basis={plan.basis} items={plan.items} />
      {review && (
        <>
          <FormField
            label={t("payplan.decision")}
            error={form.formState.errors.decision?.message}
          >
            <NativeSelect
              className="w-full"
              {...form.register("decision")}
              required
            >
              <NativeSelectOption value="">
                {t("payplan.choose")}
              </NativeSelectOption>
              {["approve", "reject"].map((key) => (
                <NativeSelectOption key={key} value={key}>
                  {t("payplan." + key)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </FormField>
          <FormField label={t("payplan.note")}>
            <Textarea {...form.register("note")} />
          </FormField>
        </>
      )}
    </LifecycleDialog>
  );
}
