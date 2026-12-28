import { FieldError } from "@/components/ui/field";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { FormChoiceSelect } from "@/components/shared/form-choice-select";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm, useFieldArray, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import {
  filesList,
  settingsWorkspace,
  settingsDraft,
  settingsPreferences,
  settingsExport,
} from "@/lib/capabilities";
import type { ConfigEntry } from "@/api/generated/models";
import type { ConfigTarget, ConfigDefinition, ChangeEntry } from "@/api/types";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { firstFormError } from "@/lib/error-text";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  ChangeHistory,
  NoAccess,
  useGovKey,
  useGovTask,
  downloadContent,
} from "./shared";
import { useConfiguration } from "./runtime";

const personalDefinitions: ConfigDefinition[] = [
  ...[
    ["display.language", "enum", ["en", "zh-CN"]],
    ["display.theme", "enum", ["dark", "light"]],
    ["display.timezone", "string", []],
    ["display.dateStyle", "enum", ["short", "medium", "long"]],
    ["display.hour24", "boolean", []],
    ["display.grouping", "boolean", []],
    ["display.pageSize", "integer", []],
    ["notifications.inApp", "boolean", []],
    ["notifications.email", "boolean", []],
  ].map(([key, kind, choices]) => ({
    key: String(key),
    kind: String(kind),
    group: String(key).split(".")[0],
    choices: choices as string[],
    defaultValue: "",
    scopes: ["account"],
    secret: false,
    sensitive: false,
  })),
];
export function SettingsConfigPanel({
  applicationId,
  personal = false,
  readOnly = false,
}: {
  applicationId?: string;
  personal?: boolean;
  readOnly?: boolean;
}) {
  const { t } = useTranslation("governance");
  const session = useSession();
  const runtime = useConfiguration();
  // Each control is gated by the capability it invokes, as the Runtime
  // settings page declares them.
  const canSettings = session.permissions.includes("settings.workspace.read");
  const target = { kind: "workspace" as const, id: 0 };
  const task = useGovTask();
  const query = useQuery({
    queryKey: useGovKey(
      "settings",
      target.kind,
      target.id,
      applicationId ?? "",
    ),
    queryFn: () =>
      settingsWorkspace({
        ...(applicationId && { applicationId }),
        targetKind: target.kind,
        targetId: target.id,
      }),
    enabled: !personal && canSettings,
    retry: false,
  });
  if (!personal && !canSettings) return <NoAccess />;
  const data = query.data?.status === 200 ? query.data.data : undefined;
  return (
    <>
      {!personal && (
        <div className="gov-toolbar">
          <span className="muted-text">
            {data && t("revision", { version: data.revision })}
          </span>
          {!readOnly &&
            !applicationId &&
            session.permissions.includes("settings.export.read") && (
              <Button
                variant="outline"
                disabled={task.isPending}
                onClick={() =>
                  task.mutate(async () => {
                    const response = await settingsExport({
                      targetKind: target.kind,
                      targetId: target.id,
                    });
                    if (response.status === 200)
                      downloadContent(
                        "settings.json",
                        JSON.stringify(response.data, null, 2),
                        "application/json",
                      );
                  })
                }
              >
                {t("export")}
              </Button>
            )}
        </div>
      )}
      {task.error && <ErrorBanner error={task.error} />}{" "}
      {personal ? (
        <SettingsForm
          key={runtime.entries.length ? "ready" : "loading"}
          definitions={personalDefinitions}
          entries={runtime.entries}
          target={{ kind: "account", id: session.account.id }}
          revision={0}
          readOnly={readOnly}
          personal
        />
      ) : query.isPending ? (
        <Loading />
      ) : query.error ? (
        <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        data && (
          <>
            <SettingsForm
              key={`${target.kind}:${target.id}:${data.revision}`}
              applicationId={applicationId}
              definitions={data.definitions}
              entries={data.entries}
              target={target}
              revision={data.revision}
              readOnly={readOnly}
            />
            <ChangeHistory
              applicationId={applicationId}
              drafts={data.drafts}
              history={data.history}
              domain="settings"
              revision={data.revision}
              readOnly={readOnly}
            />
          </>
        )
      )}
    </>
  );
}
const schema = z.object({
  fields: z.array(
    z.object({
      key: z.string(),
      value: z.string(),
      operation: z.enum(["set", "reset", "clear"]),
    }),
  ),
  reason: z.string(),
});
function SettingsForm({
  applicationId,
  definitions,
  entries,
  target,
  revision,
  personal = false,
  readOnly = false,
}: {
  definitions: ConfigDefinition[];
  entries: ConfigEntry[];
  target: ConfigTarget;
  revision: number;
  applicationId?: string;
  personal?: boolean;
  readOnly?: boolean;
}) {
  const { t, i18n } = useTranslation("governance");
  const session = useSession();
  const task = useGovTask();
  const [group, setGroup] = useState(definitions[0]?.group ?? "display");
  const [notice, setNotice] = useState(false);
  const writable =
    !readOnly &&
    (personal || session.permissions.includes("settings.draft.create"));
  const form = useForm({
    resolver: zodResolver(schema, {
      error:
        i18n.resolvedLanguage === "zh-CN"
          ? z.locales.zhCN().localeError
          : z.locales.en().localeError,
    }),
    defaultValues: {
      reason: "",
      fields: definitions.map((d) => {
        const entry = entries.find((e) => e.key === d.key);
        return {
          key: d.key,
          value: d.secret ? "" : (entry?.value ?? d.defaultValue),
          operation: entry?.overridden ? ("set" as const) : ("reset" as const),
        };
      }),
    },
  });
  const logos = useQuery({
    queryKey: useGovKey("files"),
    queryFn: () => filesList(),
    enabled:
      !personal &&
      definitions.some((d) => d.key === "branding.logo") &&
      session.permissions.includes("file.list.read"),
    retry: false,
  });
  const fields = useFieldArray({ control: form.control, name: "fields" });
  const watchedFields = useWatch({ control: form.control, name: "fields" });
  const groups = [...new Set(definitions.map((d) => d.group))];
  return (
    <form
      className="gov-settings"
      onSubmit={form.handleSubmit((values) => {
        if (!writable) return;
        if (!personal && values.reason.trim().length < 5) {
          form.setError("reason", { message: t("reasonHint") });
          return;
        }
        const changes: ChangeEntry[] = [];
        for (const field of values.fields) {
          const original = entries.find((e) => e.key === field.key);
          const definition = definitions.find((d) => d.key === field.key);
          if (!definition) continue;
          if (field.operation === "reset") {
            if (original?.overridden)
              changes.push({ key: field.key, operation: "reset", value: "" });
          } else if (field.operation === "clear") {
            changes.push({ key: field.key, operation: "clear", value: "" });
          } else if (
            (!definition.secret || field.value !== "") &&
            (field.value !== original?.value || !original?.overridden)
          ) {
            try {
              JSON.parse(field.value);
            } catch {
              form.setError("root", {
                message: t("admin:errors.issue.format", {
                  field: definition.key,
                  constraint: "JSON",
                }),
              });
              return;
            }
            changes.push({
              key: field.key,
              operation: "set",
              value: field.value,
            });
          }
        }
        if (changes.length === 0) {
          form.setError("root", { message: t("noChanges") });
          return;
        }
        task.mutate(async () => {
          if (personal) await settingsPreferences({ changes });
          else
            await settingsDraft({
              ...(applicationId && { applicationId }),
              target,
              baseRevision: revision,
              reason: values.reason,
              changes,
            });
          setNotice(true);
          form.clearErrors();
        });
      })}
    >
      <Tabs value={group} onValueChange={setGroup}>
        <TabsList className="gov-tabs" variant="line">
          {groups.map((name) => (
            <TabsTrigger key={name} value={name}>
              {t(`groups.${name}`)}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={group}>
          <Card
            render={<section />}
            variant="flush"
            className="entity-card gov-fields"
          >
            <header className="gov-card-heading">
              <h2>{t(`groups.${group}`)}</h2>
              {!applicationId && <p>{t("clearHint")}</p>}
            </header>
            {fields.fields.map((field, index) => {
              const d = definitions[index];
              const entry = entries.find((e) => e.key === d.key);
              const current = watchedFields[index];
              const source = t("source", {
                source: t(entry?.overridden ? "local" : "default"),
              });
              const label = t(`labels.${d.key.replaceAll(".", "_")}`, {
                defaultValue: d.key,
              });
              let parsed: unknown;
              try {
                parsed = JSON.parse(current.value);
              } catch {
                parsed = current.value;
              }
              return (
                <div
                  className="gov-setting-row"
                  hidden={d.group !== group}
                  key={field.id}
                >
                  <div>
                    <label htmlFor={`setting-${index}`}>{label}</label>

                    <small>
                      {d.secret
                        ? entry?.configured
                          ? t("configured")
                          : t("secretHint")
                        : t("effective") +
                          ": " +
                          (entry?.value ?? d.defaultValue)}
                    </small>
                    {applicationId && entry && (
                      <small>
                        {d.kind === "integer" &&
                        d.min !== undefined &&
                        d.max !== undefined
                          ? t("integerRange", {
                              source,
                              min: d.min,
                              max: d.max,
                            })
                          : source}
                      </small>
                    )}
                  </div>
                  <div className="gov-setting-controls">
                    <FormChoiceSelect
                      aria-label={`${label} · ${t("operation")}`}
                      disabled={!writable}
                      control={form.control}
                      name={`fields.${index}.operation`}
                      options={[
                        {
                          value: "reset",
                          label: t(
                            personal ? "useSystemDefault" : "resetDefault",
                          ),
                        },
                        { value: "set", label: t("set") },
                        ...(["string", "secret"].includes(d.kind)
                          ? [{ value: "clear", label: t("clear") }]
                          : []),
                      ]}
                    />
                    {d.key === "branding.logo" ? (
                      <div>
                        <ChoiceSelect
                          id={`setting-${index}`}
                          value={String(parsed)}
                          disabled={
                            !writable ||
                            current.operation !== "set" ||
                            !session.permissions.includes("file.list.read")
                          }
                          onChange={(value) =>
                            form.setValue(`fields.${index}.value`, value)
                          }
                          options={[
                            { value: "0", label: t("noLogo") },
                            ...(logos.data?.status === 200
                              ? logos.data.data
                                  .filter((file) => file.purpose === "logo")
                                  .map((file) => ({
                                    value: String(file.id),
                                    label: file.name,
                                  }))
                              : []),
                          ]}
                        />
                        <small>{t("logoHint")}</small>
                      </div>
                    ) : d.kind === "boolean" ? (
                      <ChoiceSelect
                        id={`setting-${index}`}
                        disabled={!writable || current.operation !== "set"}
                        value={current.value}
                        onChange={(nextValue) =>
                          form.setValue(`fields.${index}.value`, nextValue)
                        }
                        options={[
                          { value: "true", label: t("on") },
                          { value: "false", label: t("off") },
                        ]}
                      />
                    ) : d.kind === "enum" ? (
                      <ChoiceSelect
                        id={`setting-${index}`}
                        value={typeof parsed === "string" ? parsed : ""}
                        disabled={!writable || current.operation !== "set"}
                        onChange={(nextValue) =>
                          form.setValue(
                            `fields.${index}.value`,
                            JSON.stringify(nextValue),
                          )
                        }
                        options={d.choices.map((choice) => ({
                          value: String(choice),
                          label: t(`choices.${choice}`, {
                            defaultValue: choice,
                          }),
                        }))}
                      />
                    ) : d.kind === "string" || d.kind === "secret" ? (
                      <Input
                        id={`setting-${index}`}
                        type={d.secret ? "password" : "text"}
                        autoComplete={d.secret ? "new-password" : undefined}
                        disabled={!writable || current.operation !== "set"}
                        value={typeof parsed === "string" ? parsed : ""}
                        onChange={(e) =>
                          form.setValue(
                            `fields.${index}.value`,
                            JSON.stringify(e.target.value),
                          )
                        }
                      />
                    ) : (
                      <Input
                        id={`setting-${index}`}
                        disabled={!writable || current.operation !== "set"}
                        type={d.kind === "integer" ? "number" : "text"}
                        min={d.kind === "integer" ? d.min : undefined}
                        max={d.kind === "integer" ? d.max : undefined}
                        {...form.register(`fields.${index}.value`)}
                      />
                    )}
                  </div>
                </div>
              );
            })}
          </Card>
        </TabsContent>
      </Tabs>
      {writable && (
        <div className="gov-save">
          <label>
            {!personal && (
              <>
                <span>{t("reason")}</span>
                <Input
                  placeholder={t("reasonHint")}
                  {...form.register("reason")}
                />
              </>
            )}
          </label>
          <Button type="submit" disabled={task.isPending}>
            {task.isPending ? t("busy") : t(personal ? "save" : "draft")}
          </Button>
        </div>
      )}
      {Object.values(form.formState.errors).length > 0 && (
        <FieldError className="field-error">
          {firstFormError(form.formState.errors)}
        </FieldError>
      )}
      {task.error && <ErrorBanner error={task.error} />}{" "}
      {notice && <p role="status">{t("saved")}</p>}
    </form>
  );
}
