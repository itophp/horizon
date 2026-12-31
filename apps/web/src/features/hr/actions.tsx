import { useState } from "react";
import { Link } from "react-router";
import { zodResolver } from "@hookform/resolvers/zod";
import { Controller, useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { FilePlus2, UserPlus, Check, LoaderCircle } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import { EditorDialog, ErrorBanner } from "@/features/identity/shared";
import { cancellationTarget, CancelOnboarding } from "./cancel-onboarding";
import { NewHire } from "./new-hire";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";

const create = z.object({
  hrManagerId: z.number(),
});
const template = z.object({ templateCode: z.string(), revision: z.number() });

export function OnboardingActions(props: RuntimeProps) {
  const id = useScopeKey();
  return <Intake key={id} {...props} />;
}
function Intake(props: RuntimeProps) {
  const { t } = useTranslation("hr");
  const api = useHR(props);
  const [mode, setMode] = useState<"new" | "template">();
  const [prepared, setPrepared] = useState(false);
  const form = useForm({
    resolver: zodResolver(create),
    defaultValues: { hrManagerId: 0 },
  });
  function close() {
    api.clear();
    form.reset();
    setPrepared(false);
    setMode(undefined);
  }
  const submit = form.handleSubmit((input) =>
    api.run("create", async (signal) => {
      if (!input.hrManagerId) {
        form.setError("hrManagerId", { message: "required" });
        return;
      }
      await api.request(
        "template",
        { hrManagerId: input.hrManagerId },
        template,
        signal,
        true,
      );
      setPrepared(true);
    }),
  );
  const canCreate =
    api.can("create", "hr.onboarding.create") &&
    api.permissions.includes("hr.onboarding.get");
  const canTemplate =
    api.can("template", "hr.template.create") &&
    api.permissions.includes("approval.template.create");
  const target = cancellationTarget.safeParse(
    props.dataMap?._onboardingCancellation,
  ).data;
  if (target && api.can("cancel", "hr.onboarding.cancel")) {
    return (
      <CancelOnboarding
        key={target.id}
        api={api}
        target={target}
        close={() => {
          api.clear();
          void api.emit("dismiss", {});
        }}
      />
    );
  }
  if (!canCreate && !canTemplate) return null;
  return (
    <div className="flex flex-wrap gap-2">
      {canTemplate && (
        <Button
          type="button"
          variant="outline"
          onClick={() => setMode("template")}
        >
          <FilePlus2 />
          {t("template")}
        </Button>
      )}
      {canCreate && (
        <Button type="button" onClick={() => setMode("new")}>
          <UserPlus />
          {t("new")}
        </Button>
      )}
      {mode === "new" && <NewHire runtime={props} close={close} />}
      <EditorDialog
        open={mode === "template"}
        onOpenChange={(open) => {
          if (!open && !api.busy) close();
        }}
        title={t("template")}
        description={t("intake.templateHelp")}
      >
        {prepared ? (
          <div className="grid gap-4">
            <p role="status">{t("intake.prepared")}</p>
            {api.permissions.includes("approval.template.list") && (
              <Link
                className="text-sm font-medium text-primary underline-offset-4 hover:underline"
                to="/approval/templates"
              >
                {t("intake.openTemplates")}
              </Link>
            )}
            <Button type="button" onClick={close}>
              <Check />
              {t("done")}
            </Button>
          </div>
        ) : (
          <form className="grid gap-4" onSubmit={submit}>
            <Controller
              control={form.control}
              name="hrManagerId"
              render={({ field, fieldState }) => (
                <div className="grid gap-1.5">
                  <span className="text-sm font-medium">
                    {t("intake.hrManager")}
                  </span>
                  <DirectoryReference
                    label={t("intake.hrManager")}
                    source={api.directory("accounts")}
                    id={field.value}
                    disabled={!!api.busy}
                    onChange={field.onChange}
                  />
                  {fieldState.error && (
                    <p role="alert" className="text-sm text-destructive">
                      {t("intake.managerMissing")}
                    </p>
                  )}
                </div>
              )}
            />
            {!!api.error && <ErrorBanner error={api.error} />}
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                disabled={!!api.busy}
                onClick={close}
              >
                {t("back")}
              </Button>
              <Button type="submit" disabled={!!api.busy}>
                {api.busy ? (
                  <LoaderCircle className="animate-spin" />
                ) : (
                  <FilePlus2 />
                )}
                {t("intake.createDraft")}
              </Button>
            </div>
          </form>
        )}
      </EditorDialog>
    </div>
  );
}
