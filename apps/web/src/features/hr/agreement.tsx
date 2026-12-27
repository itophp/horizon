import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { FilePlus2, FileSignature, RefreshCw } from "lucide-react";
import { z } from "zod";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { useHR, useScopeKey, type RuntimeProps } from "./runtime";
import {
  agreementEmployee,
  personalVersions,
  versions,
  type AgreementDecision,
  type AgreementEmployee,
} from "./agreement-model";
import { AgreementEditor } from "./agreement-editor";
import { AgreementActions, VersionSummary } from "./agreement-version";

const self = z.object({ linked: z.boolean() });

export function MyAgreements(props: RuntimeProps) {
  const scope = useScopeKey();
  if (
    props.readOnly ||
    !props.events?.includes("mine") ||
    !self.safeParse(props.data).data?.linked
  )
    return null;
  return <AgreementSection key={scope} runtime={props} scope={scope} />;
}

export function EmployeeAgreements(props: RuntimeProps) {
  const scope = useScopeKey();
  const employee = agreementEmployee.safeParse(props.data).data;
  if (props.readOnly || !employee || !props.events?.includes("get"))
    return null;
  return (
    <AgreementSection
      key={scope + employee.id}
      runtime={props}
      scope={scope}
      employee={employee}
    />
  );
}

function AgreementSection({
  runtime,
  scope,
  employee,
}: {
  runtime: RuntimeProps;
  scope: string;
  employee?: AgreementEmployee;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [message, notify] = useState("");
  const [draft, setDraft] = useState<{
    decision: AgreementDecision;
    original: AgreementEmployee;
  }>();
  const permitted = !employee || api.can("get", "hr.agreement.get");
  const query = useQuery<
    z.output<typeof versions> | z.output<typeof personalVersions>
  >({
    queryKey: [
      "hr.agreement",
      scope,
      employee?.id ?? "mine",
      employee?.revision,
    ],
    enabled: permitted,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: ({ signal }) =>
      employee
        ? api.request("get", { id: employee.id }, versions, signal)
        : api.request("mine", {}, personalVersions, signal),
  });
  if (!permitted) return null;
  const { data } = query;
  const departed = employee?.status === "departed";
  const disabled = !!api.busy || query.isFetching;
  const changes = data?.items ?? [];
  const byID = new Map(changes.map((row) => [row.id, row]));
  function edit(decision?: AgreementDecision) {
    api.clear();
    notify("");
    setDraft(
      decision && employee ? { decision, original: employee } : undefined,
    );
  }
  function reload() {
    api.clear();
    void query.refetch();
  }
  const original =
    draft && "row" in draft.decision ? draft.decision.row : undefined;
  const current = original && byID.get(original.id);
  const stale =
    draft?.original.revision !== employee?.revision ||
    (!!original &&
      (!current ||
        !("revision" in current) ||
        current.revision !== original.revision ||
        current.status !== original.status));
  return (
    <Card className="grid min-w-0 gap-4 p-5 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="font-semibold">
          {t(employee ? "agreement.heading" : "agreement.mine")}
        </h3>
        <div className="flex flex-wrap items-center gap-2">
          {employee &&
            !departed &&
            api.can("request", "hr.agreement.request") && (
              <Button
                type="button"
                disabled={disabled}
                onClick={() => edit({ event: "request", kind: "sign" })}
              >
                <FileSignature />
                {t("agreement.kinds.sign")}
              </Button>
            )}
          {employee &&
            api.can("template", "hr.agreement.template") &&
            api.can("options", "hr.directory.options") &&
            api.permissions.includes("approval.template.create") && (
              <Button
                type="button"
                variant="outline"
                disabled={disabled}
                onClick={() => edit({ event: "template" })}
              >
                <FilePlus2 />
                {t("agreement.permissions.template")}
              </Button>
            )}
          <Button
            type="button"
            variant="ghost"
            size="icon"
            disabled={disabled}
            aria-label={t("agreement.refresh")}
            onClick={reload}
          >
            <RefreshCw className={query.isFetching ? "animate-spin" : ""} />
          </Button>
        </div>
      </div>
      {message && <p role="status">{t(message)}</p>}
      {query.isPending && <Loading />}
      {query.error && <ErrorBanner error={query.error} />}
      {!!api.error && !draft && <ErrorBanner error={api.error} />}
      {data && !changes.length && (
        <p className="rounded-lg border border-dashed p-4 text-muted-foreground">
          {t("agreement.empty")}
        </p>
      )}
      {departed &&
        changes.some((row) => ["active", "upcoming"].includes(row.status)) && (
          <Alert>{t("agreement.departed")}</Alert>
        )}
      {data && (
        <div className="grid min-w-0 divide-y">
          {changes.map((row) => (
            <section
              key={row.id}
              className="grid min-w-0 gap-3 py-4 first:pt-0 last:pb-0"
            >
              <VersionSummary
                api={api}
                row={row}
                mine={!employee}
                previous={byID.get(row.previousId)?.agreementNo}
                canDownload={
                  employee
                    ? api.can("download", "hr.agreement.download")
                    : !!runtime.events?.includes("downloadMine")
                }
              />
              {employee && "revision" in row && (
                <AgreementActions
                  api={api}
                  row={row}
                  departed={departed}
                  today={data.today}
                  open={edit}
                  reload={reload}
                />
              )}
            </section>
          ))}
        </div>
      )}
      {draft && (
        <AgreementEditor
          employee={draft.original}
          decision={draft.decision}
          api={api}
          stale={stale}
          close={() => edit()}
          saved={(key) => {
            edit();
            notify(key);
            reload();
          }}
        />
      )}
    </Card>
  );
}
