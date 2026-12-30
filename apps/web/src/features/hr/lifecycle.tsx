import { useState } from "react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import {
  ArrowRightLeft,
  BadgeCheck,
  CalendarClock,
  Check,
  ClipboardList,
  FilePenLine,
  FilePlus2,
  FolderOpen,
  LogOut,
  RefreshCw,
} from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Loading } from "@/features/identity/shared";
import { useHR, useScopeKey, type RuntimeProps } from "./runtime";
import {
  type Decision,
  type Employee,
  employee,
  kinds,
} from "./lifecycle-contract";
import { RequestEditor } from "./lifecycle-request";
import { CompletionEditor } from "./lifecycle-completion";
import { DecisionEditor } from "./lifecycle-decision";
import { ChangeDetails } from "./lifecycle-change";
import { ProbationNotes } from "./probation-review";

export function EmployeeLifecycle(props: RuntimeProps) {
  const scope = useScopeKey();
  const { t } = useTranslation("hr");
  if (!props.data) return <Loading />;
  const parsed = employee.safeParse(props.data);
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return (
    <PersonnelActions
      key={JSON.stringify([scope, parsed.data.id, parsed.data.focusedChangeId])}
      record={parsed.data}
      runtime={props}
    />
  );
}

type StaffAction = Decision | { event: "complete" };

function PersonnelActions({
  record,
  runtime,
}: {
  record: Employee;
  runtime: RuntimeProps;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [search, setSearch] = useSearchParams();
  const [editing, setEditing] = useState<{
    decision: StaffAction;
    original: Employee;
  }>();
  const [saved, setSaved] = useState(false);
  const canComplete =
    !record.actualDate &&
    !record.onboardingId &&
    record.provision === "complete" &&
    api.can("complete", "hr.employee.complete") &&
    api.permissions.includes("hr.employee.import") &&
    api.permissions.includes("hr.employee.get") &&
    ((!!record.assignment.departmentId && !!record.assignment.supervisorId) ||
      api.can("options", "hr.directory.options"));
  const canPlan = api.can("plan", "hr.probation.plan");
  const canRequest =
    api.can("request", "hr.lifecycle.request") && record.status !== "departed";
  const canTemplate =
    api.can("template", "hr.lifecycle.template") &&
    api.can("options", "hr.directory.options") &&
    api.permissions.includes("approval.template.create");
  const { changes, status, probation } = record;
  const focused = !!record.focusedChangeId;
  const tab =
    !focused && search.get("section") === "probation" ? "probation" : "changes";
  function choose(value: string) {
    setSearch(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.set("section", value);
        return next;
      },
      { replace: true },
    );
  }
  function open(decision: StaffAction) {
    api.clear();
    setSaved(false);
    setEditing({ decision, original: record });
  }
  function close() {
    api.clear();
    setEditing(undefined);
  }
  function done() {
    if (editing?.decision.event === "request") choose("changes");
    if (editing?.decision.event === "plan") choose("probation");
    close();
    setSaved(true);
  }
  const snapshot =
    editing && "change" in editing.decision
      ? editing.decision.change
      : undefined;
  const current = changes.find((item) => item.id === snapshot?.id);
  const stale = snapshot
    ? snapshot.revision !== current?.revision ||
      snapshot.status !== current.status ||
      snapshot.stale !== current.stale
    : editing?.original.revision !== record.revision;
  return (
    <Card className="grid min-w-0 gap-4 p-4 sm:p-5">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-3">
        <h2 className="font-semibold">
          {t(focused ? "roster.departure" : "lifecycle.heading")}
        </h2>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {!focused && canComplete && (
            <Button type="button" onClick={() => open({ event: "complete" })}>
              <FilePenLine />
              {t("staff.complete")}
            </Button>
          )}
          {!focused && status === "active" && canPlan && (
            <>
              <Button
                type="button"
                onClick={() => open({ event: "plan", status: "probation" })}
              >
                <CalendarClock />
                {t("lifecycle.action.plan")}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => open({ event: "plan", status: "regular" })}
              >
                <BadgeCheck />
                {t("lifecycle.action.waive")}
              </Button>
            </>
          )}
          {!focused && canRequest && (
            <>
              {status === "probation" && (
                <Button
                  type="button"
                  onClick={() =>
                    open({ event: "request", kind: "regularization" })
                  }
                >
                  <BadgeCheck />
                  {t("lifecycle.start.regularization")}
                </Button>
              )}
              <Button
                type="button"
                variant="outline"
                onClick={() => open({ event: "request", kind: "transfer" })}
              >
                <ArrowRightLeft />
                {t("lifecycle.start.transfer")}
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => open({ event: "request", kind: "departure" })}
              >
                <LogOut />
                {t("lifecycle.start.departure")}
              </Button>
            </>
          )}
          {record.onboardingId && api.can("dossier", "hr.onboarding.get") && (
            <Button
              type="button"
              variant="outline"
              onClick={() => api.emit("dossier", { id: record.onboardingId })}
            >
              <FolderOpen />
              {t("lifecycle.dossier")}
            </Button>
          )}
          {!focused && canTemplate && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={<Button type="button" variant="outline" />}
              >
                <FilePlus2 />
                {t("template")}
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {kinds.map((kind) => (
                  <DropdownMenuItem
                    key={kind}
                    onClick={() => open({ event: "template", kind })}
                  >
                    <FilePlus2 />
                    {t("lifecycle.templateKind", {
                      kind: t("roster.kinds." + kind),
                    })}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          )}
          {api.can("reload", "hr.employee.get") && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              disabled={!!api.busy || runtime.dataRefreshing}
              aria-label={t("refresh")}
              onClick={() => api.emit("reload")}
            >
              <RefreshCw
                className={runtime.dataRefreshing ? "animate-spin" : ""}
              />
            </Button>
          )}
        </div>
      </div>
      {saved && (
        <p className="flex items-center gap-2 text-sm" role="status">
          <Check size={16} />
          {t("lifecycle.saved")}
        </p>
      )}
      {focused && (
        <p className="text-sm">
          {t("departure.person", {
            name: record.name,
            employeeNo: record.employeeNo,
            department: record.department,
          })}
        </p>
      )}
      <Tabs
        value={tab}
        onValueChange={(value) => choose(String(value))}
        className="min-w-0 gap-4"
      >
        {!focused && (
          <div className="overflow-x-auto">
            <TabsList aria-label={t("lifecycle.heading")} variant="line">
              <TabsTrigger value="changes">
                <ClipboardList />
                {t("lifecycle.cases")}
              </TabsTrigger>
              <TabsTrigger value="probation">
                <CalendarClock />
                {t("lifecycle.probation")}
              </TabsTrigger>
            </TabsList>
          </div>
        )}
        <TabsContent value="changes" className="min-w-0">
          {!changes.length && (
            <p className="text-muted-foreground">{t("lifecycle.noChanges")}</p>
          )}
          <div className="divide-y">
            {changes.map((change) => (
              <ChangeDetails
                key={change.id}
                focused={focused}
                readOnly={runtime.readOnly}
                record={record}
                change={change}
                api={api}
                open={open}
              />
            ))}
          </div>
        </TabsContent>
        <TabsContent value="probation" className="grid min-w-0 gap-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p>
              {record.probationDue
                ? t("lifecycle.dueDate", { date: record.probationDue })
                : t("lifecycle.noPlan")}
            </p>
            {canPlan && status === "probation" && (
              <Button
                type="button"
                variant="outline"
                onClick={() => open({ event: "plan", status: "probation" })}
              >
                <CalendarClock />
                {t("lifecycle.action.plan")}
              </Button>
            )}
          </div>
          <ProbationNotes data={probation} />
        </TabsContent>
      </Tabs>
      {editing &&
        (editing.decision.event === "complete" ? (
          <CompletionEditor
            api={api}
            record={editing.original}
            close={close}
            saved={done}
            stale={stale}
          />
        ) : editing.decision.event === "request" ? (
          <RequestEditor
            api={api}
            kind={editing.decision.kind}
            record={editing.original}
            close={close}
            saved={done}
            stale={stale}
          />
        ) : (
          <DecisionEditor
            api={api}
            decision={editing.decision}
            record={editing.original}
            close={close}
            saved={done}
            stale={stale}
          />
        ))}
    </Card>
  );
}
