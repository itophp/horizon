import { useForm, useWatch } from "react-hook-form";
import { flushSync } from "react-dom";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Play, X, Pause } from "lucide-react";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { FormField } from "@/components/shared/form-field";
import { ErrorBanner } from "@/components/shared/feedback";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { useEmployeeText } from "./aiva";
import {
  runs,
  useCommand,
  useAccess,
  type PostRow,
  type Start,
  type Source,
} from "./workspace-api";

const mailSamples = ["H01", "H02", "H03", "H04", "H05", "H06", "H07", "C01"];
const orderSamples = ["F01", "F02", "F03", "F04", "F05", "F06", "F07"];
export function SamplePicker({
  source,
  value,
  change,
}: {
  source: Source;
  value: string;
  change: (sample: string) => void;
}) {
  const { t } = useTranslation("digitalEmployees");
  const label = useEmployeeText();
  return (
    <FormField label={label("sample")}>
      <ChoiceSelect
        value={value || null}
        onChange={change}
        options={(source === "mail" ? mailSamples : orderSamples).map(
          (code) => ({ value: code, label: t("samples." + code) }),
        )}
      />
    </FormField>
  );
}

export type Action = {
  post: Pick<
    PostRow,
    "id" | "name" | "revision" | "source" | "enabled" | "triggers"
  >;
  action: Start["trigger"] | "enable" | "pause";
};
export function ActionDialog({
  post,
  action,
  close,
  dismiss,
  saved = false,
}: { close: () => void; dismiss?: () => void; saved?: boolean } & Action) {
  const { invokeAI, write } = useAccess();
  const label = useEmployeeText();
  const navigate = useNavigate();
  const active = useWorkspaceActive();
  const event = action === "event";
  const change = action === "enable" || action === "pause";
  const update = useCommand(action === "enable" ? "post.enable" : "post.pause");
  const start = useCommand("run.start");
  const busy = update.isPending || start.isPending;
  const observation = z.string().trim().min(1, "required");
  const schema = z.object({
    eventKey: event ? observation.max(120) : z.string().optional(),
    objectRef: event ? observation.max(120) : z.string().optional(),
    observedAt: event
      ? observation.refine(
          (value) => Number.isFinite(Date.parse(value)),
          "invalid",
        )
      : z.string().optional(),
    sample: change ? z.string().optional() : observation,
  });
  const form = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
  });
  const sample = useWatch({ control: form.control, name: "sample" }) ?? "";
  const allowed = change
    ? action === "enable"
      ? invokeAI("post.enable") && invokeAI("run.start")
      : write("post.pause")
    : invokeAI("run.start") &&
      (action === "test" ||
        (post.enabled &&
          (action === "event" || post.triggers.includes("manual"))));
  const submit = form.handleSubmit((values) => {
    if (!allowed || busy) return;
    const request = { id: post.id, revision: post.revision };
    if (change) update.mutate(request, { onSuccess: close });
    else
      start.mutate(
        {
          ...request,
          trigger: action,
          sample: values.sample!,
          ...(event
            ? {
                eventKey: values.eventKey,
                objectRef: values.objectRef,
                observedAt: new Date(values.observedAt!).toISOString(),
              }
            : {}),
        },
        {
          onSuccess: (result) => {
            // WorkspaceHost retains inactive routes. Unmount the portalled
            // dialog in its owner before switching to the execution tab.
            flushSync(dismiss ?? close);
            void navigate(runs + "/" + result.id);
          },
        },
      );
  });
  return (
    <EditorDialog
      open={active}
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
      title={label("do." + action, { name: post.name })}
      description={label("help." + action)}
    >
      {saved && <p role="status">{label("saved")}</p>}
      <form className="grid min-w-0 gap-3" onSubmit={submit}>
        {!change && (
          <SamplePicker
            source={post.source}
            value={sample}
            change={(value) => form.setValue("sample", value)}
          />
        )}
        {event && (
          <>
            <FormField
              label={label("eventKey")}
              error={form.formState.errors.eventKey?.message}
            >
              <Input {...form.register("eventKey")} maxLength={120} />
            </FormField>
            <FormField
              label={label("objectRef")}
              error={form.formState.errors.objectRef?.message}
            >
              <Input {...form.register("objectRef")} maxLength={120} />
            </FormField>
            <FormField
              label={label("observedAt")}
              error={form.formState.errors.observedAt?.message}
            >
              <Input type="datetime-local" {...form.register("observedAt")} />
            </FormField>
          </>
        )}
        {(start.error || update.error) && (
          <ErrorBanner error={start.error || update.error} />
        )}
        <div className="flex flex-wrap justify-end gap-1.5">
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            <X />
            {label("cancel")}
          </Button>
          <Button
            type="submit"
            disabled={!allowed || busy || (!change && !sample)}
          >
            {action === "pause" ? <Pause /> : <Play />}
            {label("actions." + action)}
          </Button>
        </div>
      </form>
    </EditorDialog>
  );
}
