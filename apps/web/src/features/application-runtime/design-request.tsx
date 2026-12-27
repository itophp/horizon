import { useWorkspaceDraft } from "./workspace";
import { ApiError } from "@/api/client/request";
import { FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { useSession } from "@/features/identity/auth";
import type { RuntimeDefinitionView } from "@/api/generated/runtime";
import { Textarea } from "@/components/ui/textarea";
import { useRef, useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import { Sparkles } from "lucide-react";
import { runtimeExecute } from "@/lib/capabilities";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";

const schema = z.object({
  slug: z.string(),
  request: z.string().min(1, "required").max(4000, "maxLength"),
});

export function DesignRequest({
  applicationId,
  canGenerate,
  parent,
  refresh,
  onStarted,
}: {
  applicationId: string;
  canGenerate: boolean;
  parent?: RuntimeDefinitionView;
  refresh: () => void;
  onStarted: (runId: number, controlled: boolean) => void;
}) {
  const { t } = useTranslation("runtime");
  const [error, setError] = useState<unknown>();
  const { permissions } = useSession();
  const creating = applicationId === "new";
  const [controlled, setControlled] = useState(false);
  const [base, setBase] =
    useState<Pick<RuntimeDefinitionView, "version" | "revision">>();
  const stale =
    !creating &&
    !!base &&
    (parent?.revision !== base.revision || parent?.version !== base.version);
  const required = [
    "assistant:use",
    "orchestration.workflow.run",
    ...[
      "compile",
      "receipt",
      "contracts",
      "get",
      "list",
      "preview",
      "validate",
      ...(creating ? ["create"] : ["inspect", "propose"]),
      ...(!creating && parent?.publishedVersion ? ["diff"] : []),
    ].map((op) => "application.runtime.definition." + op),
  ];
  const missing = required.filter((name) => !permissions.includes(name));
  if (
    ![
      "application.runtime.definition.propose",
      "application.runtime.definition.publish",
    ].some((code) => permissions.includes(code))
  ) {
    missing.push(t("design.controlled.reviewGrant"));
  }
  const allowed = controlled
    ? !missing.length && (creating || (!!base && !stale))
    : canGenerate;
  const submission = useRef<
    { fingerprint: string; key: string; trace: string } | undefined
  >(undefined);
  const form = useForm({
    resolver: zodResolver(schema),
    defaultValues: { request: "", slug: "" },
  });
  useWorkspaceDraft(form.formState.isDirty || form.formState.isSubmitting);
  const slug = useWatch({ control: form.control, name: "slug" });
  return (
    <form
      className="admin-form design-request-form"
      onSubmit={(event) =>
        void form.handleSubmit(async (values) => {
          if (!allowed) return;
          setError(undefined);
          if (
            controlled &&
            creating &&
            !/^[a-z][a-z0-9-]{0,49}$/.test(values.slug)
          ) {
            form.setError("slug", { message: "slug" }, { shouldFocus: true });
            return;
          }
          const action = controlled
            ? creating
              ? {
                  flow: "application-runtime-creator",
                  version: "1.0.0",
                  input: { slug: values.slug, request: values.request },
                }
              : {
                  flow: "application-runtime-designer",
                  version: "1.2.0",
                  input: {
                    applicationId,
                    baseVersion: base?.version,
                    revision: base?.revision,
                    request: values.request,
                  },
                }
            : {
                flow: "application-runtime-designer",
                version: "1.1.0",
                input: { applicationId, request: values.request },
              };
          const fingerprint = JSON.stringify(action);
          if (submission.current?.fingerprint !== fingerprint) {
            submission.current = {
              fingerprint,
              key: crypto.randomUUID(),
              trace: crypto.randomUUID(),
            };
          }
          try {
            const result = await runtimeExecute(
              "orchestration.workflow.run",
              "1.0.0",
              action,
              submission.current.key,
              submission.current.trace,
            );
            if (result.status !== "succeeded")
              throw ApiError.fromResult(result);
            const accepted = z
              .object({ runId: z.number().int().positive() })
              .safeParse(result.data);
            if (!accepted.success)
              throw new ApiError("invalid", 502, {
                reason: "type",
                field: "result.runId",
                constraint: "positive integer",
              });
            submission.current = undefined;
            onStarted(accepted.data.runId, controlled);
          } catch (error) {
            if (
              error instanceof ApiError &&
              (error.code === "conflict" || error.code === "context_changed")
            )
              refresh();
            setError(error);
          }
        })(event)
      }
    >
      <label>
        {t("design.controlled.mode")}
        <ChoiceSelect
          aria-label={t("design.controlled.mode")}
          value={controlled ? "controlled" : "legacy"}
          disabled={form.formState.isSubmitting}
          onChange={(next) => {
            setControlled(next === "controlled");
            setBase(
              parent && { version: parent.version, revision: parent.revision },
            );
            form.clearErrors("slug");
            setError(undefined);
          }}
          options={[
            { value: "legacy", label: t("design.controlled.legacy") },
            {
              value: "controlled",
              label: creating
                ? t("design.controlled.create")
                : t("design.controlled.modify"),
            },
          ]}
        />
      </label>
      {controlled && (
        <>
          <p className="design-tab-hint">{t("design.controlled.scope")}</p>
          {missing.length > 0 && (
            <div role="status" className="design-grants">
              <strong>{t("design.controlled.missing")}</strong>
              <ul>
                {missing.map((code) => (
                  <li key={code}>
                    <code>{code}</code>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {creating ? (
            <label>
              {t("design.controlled.slug")}
              <Input
                {...form.register("slug")}
                autoComplete="off"
                maxLength={50}
                disabled={form.formState.isSubmitting}
                aria-invalid={!!form.formState.errors.slug}
              />
              <small>{t("design.controlled.route", { slug })}</small>
              {form.formState.errors.slug && (
                <FieldError>{t("design.controlled.slugError")}</FieldError>
              )}
            </label>
          ) : (
            <div className="design-actions">
              {parent && base && (
                <span>{t("design.controlled.parent", base)}</span>
              )}
              {parent && stale && (
                <span role="alert">{t("design.controlled.staleBase")}</span>
              )}
              {parent && (stale || !base) && (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() =>
                    setBase({
                      version: parent.version,
                      revision: parent.revision,
                    })
                  }
                >
                  {t("design.controlled.useBase", {
                    version: parent.version,
                    revision: parent.revision,
                  })}
                </Button>
              )}
            </div>
          )}
        </>
      )}
      <label>
        {t("design.request")}
        <Textarea
          className="editor-textarea"
          rows={6}
          placeholder={t("design.requestHint")}
          aria-invalid={!!form.formState.errors.request}
          disabled={!allowed || form.formState.isSubmitting}
          {...form.register("request")}
        />
      </label>
      {form.formState.errors.request && (
        <FieldError>
          {t(`admin:errors.issue.${form.formState.errors.request.message}`, {
            field: t("design.request"),
            constraint: "4000",
          })}
        </FieldError>
      )}
      {error !== undefined && <ErrorBanner error={error} />}
      <div className="design-request-actions">
        <Button
          type="submit"
          disabled={!allowed || form.formState.isSubmitting}
        >
          <Sparkles size={14} />
          {t("design.generate")}
        </Button>
        <small>
          {controlled
            ? t("design.controlled.hint")
            : canGenerate
              ? t("design.generateHint")
              : t("design.forbidden")}
        </small>
      </div>
    </form>
  );
}
