import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { PencilLine, Plus, Power } from "lucide-react";
import { z } from "zod";
import { FormField } from "@/components/shared/form-field";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import { type RuntimeProps, type Actions, useHR, useScopeKey } from "./runtime";

const monthData = z.object({
  month: z.string(),
  latestMonth: z.string().optional(),
});

export function WorkforceMonth({ data, readOnly }: RuntimeProps) {
  const { t } = useTranslation("hr");
  const [params, setParams] = useSearchParams();
  const result = monthData.safeParse(data);
  const latest = result.data?.latestMonth;
  const current = params.get("month") ?? result.data?.month ?? "";
  const [draft, setDraft] = useState<{ source: string; value: string }>();
  const value = draft?.source === current ? draft.value : current;
  return (
    <label className="flex items-center gap-2 text-sm font-medium">
      {t("catalog.month")}
      <Input
        type="month"
        className="w-auto"
        aria-label={t("catalog.month")}
        disabled={readOnly}
        value={value}
        max={latest}
        placeholder={t("catalog.monthFormat")}
        onBlur={() => setDraft(undefined)}
        onChange={(e) => {
          const value = e.currentTarget.value;
          if (e.currentTarget.validity.badInput) return;
          if (
            value &&
            (!/^(?!0000)\d{4}-(0[1-9]|1[0-2])$/.test(value) ||
              (latest && value > latest))
          ) {
            setDraft({ source: current, value });
            return;
          }
          setDraft(undefined);
          const next = new URLSearchParams(params);
          if (value) next.set("month", value);
          else next.delete("month");
          next.delete("page");
          setParams(next);
        }}
      />
      {draft?.source === current && (
        <span role="alert" className="text-sm text-destructive">
          {t(
            latest && draft.value > latest
              ? "catalog.futureMonth"
              : "catalog.monthFormat",
          )}
        </span>
      )}
    </label>
  );
}

const kind = z.enum(["job", "grade"]);
const item = ack.extend({
  kind,
  code: z.string(),
  name: z.string(),
  active: z.boolean(),
});
const source = z.union([item, z.object({ kind, items: z.array(item) })]);
type Source = z.infer<typeof source>;
const field = z.string().trim().min(1, "required").max(255);
const fields = z.object({ code: field, name: field });
type Draft = { event: "create" | "update" | "setActive"; snapshot: Source };

export function CatalogEditor(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const { t } = useTranslation("hr");
  if (!runtime.data) return <Loading />;
  const result = source.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const data = result.data;
  return (
    <CatalogActions
      key={identity + data.kind + ("id" in data ? data.id : "")}
      runtime={runtime}
      data={data}
    />
  );
}

function CatalogActions({
  runtime,
  data,
}: {
  runtime: RuntimeProps;
  data: Source;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [draft, setDraft] = useState<Draft>();
  function open(event: Draft["event"]) {
    api.clear();
    setDraft({ event, snapshot: data });
  }
  const allowed = (event: Draft["event"]) =>
    api.can(event, "hr." + data.kind + "." + event);
  return (
    <>
      {"items" in data ? (
        allowed("create") && (
          <Button type="button" onClick={() => open("create")}>
            <Plus />
            {t("catalog.create." + data.kind)}
          </Button>
        )
      ) : (
        <>
          {allowed("update") && (
            <Button type="button" onClick={() => open("update")}>
              <PencilLine />
              {t("catalog.update." + data.kind)}
            </Button>
          )}
          {allowed("setActive") && (
            <Button
              type="button"
              variant="outline"
              onClick={() => open("setActive")}
            >
              <Power />
              {t(data.active ? "catalog.disable" : "catalog.enable")}
            </Button>
          )}
        </>
      )}
      {draft && allowed(draft.event) ? (
        <EntryForm
          api={api}
          draft={draft}
          current={data}
          close={() => {
            api.clear();
            setDraft(undefined);
          }}
        />
      ) : api.error ? (
        <ErrorBanner error={api.error} />
      ) : null}
    </>
  );
}

function EntryForm({
  api,
  draft,
  current,
  close,
}: {
  api: Actions;
  draft: Draft;
  current: Source;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const { event, snapshot } = draft;
  const original = "id" in snapshot ? snapshot : undefined;
  const activation = event === "setActive" && original;
  const form = useForm({
    resolver: zodResolver(fields),
    defaultValues: { code: original?.code ?? "", name: original?.name ?? "" },
  });
  const send = (values: Record<string, unknown>) =>
    api.run(event, async (signal) => {
      const target = original
        ? { id: original.id, revision: original.revision }
        : {};
      await api.request(event, { ...target, ...values }, ack, signal, true);
      close();
      await api.emit("reload");
    });
  const title = activation
    ? t(activation.active ? "catalog.disable" : "catalog.enable")
    : t("catalog." + event + "." + snapshot.kind);
  return (
    <LifecycleDialog
      api={api}
      title={title}
      description={
        activation
          ? t(
              activation.active ? "catalog.disableHint" : "catalog.enableHint",
              { name: activation.name },
            )
          : t("catalog.hint")
      }
      action={activation ? title : t("catalog.submit")}
      dirty={form.formState.isDirty}
      stale={"revision" in current && current.revision !== original?.revision}
      danger={!!activation && activation.active}
      close={close}
      submit={
        activation
          ? (e) => {
              e.preventDefault();
              void send({ active: !activation.active });
            }
          : form.handleSubmit(send)
      }
    >
      {!activation &&
        (["code", "name"] as const).map((key) => (
          <FormField
            key={key}
            label={t("catalog." + key)}
            error={form.formState.errors[key]?.message}
          >
            <Input {...form.register(key)} maxLength={255} required />
          </FormField>
        ))}
    </LifecycleDialog>
  );
}
