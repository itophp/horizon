import { useState } from "react";
import { PencilLine, Plus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { z } from "zod";
import { EntityAvatar } from "@/components/shared/controls";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Loading } from "@/features/identity/shared";
import {
  ChoiceForm,
  DefaultForm,
  defaults,
  payDetail,
  type PayDetail,
  type Target,
} from "./paytype-forms";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";

const listing = z.object({ day: z.iso.date(), total: z.number() });

function AsOf({
  day,
  disabled,
  change,
}: {
  day: string;
  disabled?: boolean;
  change: (value: string) => void;
}) {
  const { t } = useTranslation("hr");
  return (
    <label className="flex items-center gap-2 text-sm font-medium">
      {t("paytype.asOf")}
      <Input
        type="date"
        className="w-auto"
        value={day}
        aria-label={t("paytype.asOf")}
        disabled={disabled}
        onChange={(e) => {
          const value = e.currentTarget.value;
          if (
            value &&
            e.currentTarget.validity.valid &&
            z.iso.date().safeParse(value).success
          )
            change(value);
        }}
      />
    </label>
  );
}

export function PayTypeActions(runtime: RuntimeProps) {
  const { t } = useTranslation("hr");
  const scope = useScopeKey();
  const [params, setParams] = useSearchParams();
  if (!runtime.data) return <Loading />;
  const people = listing.safeParse(runtime.data);
  if (people.success)
    return (
      <AsOf
        day={people.data.day}
        disabled={runtime.readOnly}
        change={(value) => {
          const next = new URLSearchParams(params);
          next.set("day", value);
          next.delete("page");
          setParams(next);
        }}
      />
    );
  const result = defaults.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return <DefaultActions key={scope} runtime={runtime} data={result.data} />;
}

type Defaults = z.infer<typeof defaults>;

function DefaultActions({
  runtime,
  data,
}: {
  runtime: RuntimeProps;
  data: Defaults;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const allowed =
    api.can("setDefault", "hr.payType.setDefault") &&
    api.directory("job").allowed;
  const [snapshot, setSnapshot] = useState<Defaults>();
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p className="min-w-0 flex-1 basis-80 text-sm text-muted-foreground">
        {t("paytype.defaultHelp")}
      </p>
      {allowed && (
        <Button disabled={!!api.busy} onClick={() => setSnapshot(data)}>
          <Plus aria-hidden />
          {t("paytype.setDefault")}
        </Button>
      )}
      {allowed && snapshot && (
        <DefaultForm
          api={api}
          snapshot={snapshot}
          data={data}
          close={() => {
            api.clear();
            setSnapshot(undefined);
          }}
        />
      )}
    </div>
  );
}

export function PayTypeEditor(runtime: RuntimeProps) {
  const { t } = useTranslation("hr");
  const scope = useScopeKey();
  if (!runtime.data) return <Loading />;
  const parsed = payDetail.safeParse(runtime.data);
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const { person } = parsed.data;
  return (
    <EmployeeBasis
      key={scope + person.id + person.day}
      runtime={runtime}
      data={parsed.data}
    />
  );
}

function EmployeeBasis({
  runtime,
  data,
}: {
  runtime: RuntimeProps;
  data: PayDetail;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const { person, moves } = data;
  const [target, setTarget] = useState<Target>();
  const canAssign = api.can("assign", "hr.payType.assign");
  const canDecide = api.can("decide", "hr.payType.decide");
  const pending = person.source === "decision";
  const value = (key: string) =>
    key ? t("paytype.types." + key) : t("paytype.missing");
  const fields = [
    [t("fields.job"), person.job],
    [t("paytype.postingDate"), person.postingDate],
    [
      t(pending ? "paytype.transferDefault" : "paytype.jobDefault"),
      value(person.jobDefault),
    ],
    [t("paytype.payType"), value(person.payType)],
    [t("paytype.source"), t("paytype.sources." + person.source)],
    [t("paytype.effectiveDate"), person.effectiveDate],
  ];
  return (
    <Card className="grid min-w-0 gap-4 p-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <EntityAvatar name={person.name} seed={person.name.codePointAt(0)} />
          <div className="grid gap-1 wrap-anywhere">
            <h2 className="font-semibold">{person.name}</h2>
            <p className="text-sm text-muted-foreground">
              {[person.employeeNo, person.department]
                .filter(Boolean)
                .join(" · ")}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <AsOf
            day={person.day}
            disabled={runtime.readOnly || !!api.busy}
            change={(day) => {
              void api.emit("date", { id: person.id, day });
            }}
          />
          {canAssign && (
            <Button disabled={!!api.busy} onClick={() => setTarget(person)}>
              <PencilLine aria-hidden />
              {t(pending ? "paytype.decide" : "paytype.assign")}
            </Button>
          )}
        </div>
      </div>
      <dl className="grid min-w-0 grid-cols-2 gap-4 text-sm sm:grid-cols-3 xl:grid-cols-6">
        {fields.map(([label, content]) => (
          <div key={label} className="grid min-w-0 gap-1">
            <dt className="text-xs font-medium text-muted-foreground">
              {label}
            </dt>
            <dd className="wrap-anywhere">{content}</dd>
          </div>
        ))}
      </dl>
      {person.payType === "pending" && (
        <Alert>
          {pending
            ? t("paytype.decisionHelp", {
                day: person.postingDate,
                previous: value(person.previousType),
              })
            : t("paytype.unknownHelp", { day: person.postingDate })}
        </Alert>
      )}
      {moves.map((m) => (
        <div
          key={m.changeId}
          className="flex flex-wrap items-center gap-3 border-t pt-4"
        >
          <div className="grid min-w-0 flex-1 basis-80 gap-1 text-sm wrap-anywhere">
            <h3 className="font-medium">
              {t("paytype.proposed", { job: m.job, day: m.effectiveDate })}
            </h3>
            <p className="text-muted-foreground">
              {t("paytype.compare", {
                from: value(m.previousType),
                to: value(m.jobDefault),
                choice: t("paytype.choices." + (m.choice || "none")),
              })}
            </p>
          </div>
          {canDecide && (
            <Button
              variant="outline"
              disabled={!!api.busy}
              onClick={() => setTarget(m)}
            >
              <PencilLine aria-hidden />
              {t("paytype.decide")}
            </Button>
          )}
        </div>
      ))}
      {target && ("changeId" in target ? canDecide : canAssign) && (
        <ChoiceForm
          api={api}
          target={target}
          data={data}
          close={() => {
            api.clear();
            setTarget(undefined);
          }}
        />
      )}
    </Card>
  );
}
