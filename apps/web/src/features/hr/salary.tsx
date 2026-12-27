import { useState } from "react";
import { Check, ClipboardCheck, Plus, Undo2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Comparison, Decision, type SalaryDecision } from "./salary-decision";
import { Loading, ShortDate } from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";
import {
  profile,
  type Profile,
  type Check as SalaryTask,
} from "./salary-contract";
import { SalaryForm } from "./salary-forms";

export function SalaryEditor(runtime: RuntimeProps) {
  const { t } = useTranslation("hr");
  const scope = useScopeKey();
  if (!runtime.data) return <Loading />;
  const parsed = profile.safeParse(runtime.data);
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return (
    <SalaryDesk
      key={scope + parsed.data.id}
      runtime={runtime}
      person={parsed.data}
    />
  );
}

type Session = { mode: "request"; task?: SalaryTask } | SalaryDecision;

function SalaryDesk({
  runtime,
  person,
}: {
  runtime: RuntimeProps;
  person: Profile;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [session, setSession] = useState<Session>();
  const current = person.history.find(
    (row) => row.stage === "pending" || row.stage === "approved",
  );
  const edit =
    api.can("context", "hr.salary.context") &&
    api.can("request", "hr.salary.request");
  function close() {
    api.clear();
    setSession(undefined);
  }
  return (
    <div className="grid min-w-0 gap-4">
      <Card className="gap-3 p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <h2 className="font-medium">{t("salary.checks")}</h2>
          {edit &&
            !current &&
            person.history.some((row) => row.stage === "effective") && (
              <Button
                type="button"
                onClick={() => setSession({ mode: "request" })}
              >
                <Plus />
                {t("salary.manual")}
              </Button>
            )}
        </div>
        {!person.tasks.length && (
          <p className="text-sm text-muted-foreground">{t("salary.done")}</p>
        )}
        {person.tasks.map((task) => (
          <div
            className="flex flex-wrap items-center justify-between gap-3 border-t pt-3 text-sm"
            key={task.source}
          >
            <span>
              {t("salary.sources." + task.kind)}
              {t("salary.separator")}
              <ShortDate value={task.day} />
            </span>
            {current?.source === task.source ? (
              <Badge variant="secondary">
                {t("salary.stages." + current.stage)}
              </Badge>
            ) : (
              edit &&
              !current && (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => setSession({ mode: "request", task })}
                >
                  <ClipboardCheck />
                  {t("salary.check")}
                </Button>
              )
            )}
          </div>
        ))}
      </Card>
      <Card className="gap-3 p-4">
        <h2 className="font-medium">{t("salary.history")}</h2>
        {!person.history.length && (
          <p className="text-sm text-muted-foreground">{t("salary.empty")}</p>
        )}
        {person.history.map((row) => {
          const review = api.can("decide", "hr.salary.review") && !row.own;
          return (
            <article
              key={row.id}
              className="grid min-w-0 gap-3 border-t pt-4 text-sm"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="font-medium">
                  <ShortDate value={row.day} />
                  {t("salary.separator")}
                  {t("salary.kinds." + row.kind)}
                </h3>
                <Badge
                  variant={
                    row.stage === "rejected" ? "destructive" : "secondary"
                  }
                >
                  {t("salary.stages." + row.stage)}
                </Badge>
              </div>
              <Comparison person={person} row={row} />
              <dl className="flex flex-wrap gap-x-5 gap-y-1 text-muted-foreground">
                {(["author", "reviewer", "operator"] as const).map(
                  (k) =>
                    row[k] && (
                      <div key={k} className="flex gap-2">
                        <dt>{t("payplan." + k)}</dt>
                        <dd>{row[k]}</dd>
                      </div>
                    ),
                )}
              </dl>
              {row.priorReview && (
                <p className="text-muted-foreground">
                  {t("salary.approve")}
                  {t("salary.separator")}
                  {row.priorReview.name}
                  {t("salary.separator")}
                  <ShortDate value={row.priorReview.at} />
                  {row.priorReview.note && (
                    <span className="ms-2">{row.priorReview.note}</span>
                  )}
                </p>
              )}
              {row.note && (
                <p className="break-words">
                  {t("payplan.note")}
                  {t("salary.separator")}
                  {row.note}
                </p>
              )}
              {row.stage === "pending" && row.own && (
                <p className="text-muted-foreground">{t("salary.readOnly")}</p>
              )}
              {row.stage === "approved" && row.day > person.today && (
                <p className="text-muted-foreground">{t("salary.waitDate")}</p>
              )}
              {current === row && (
                <div className="flex flex-wrap gap-2">
                  {review && row.stage === "pending" && (
                    <Button
                      type="button"
                      onClick={() =>
                        setSession({ mode: "approve", record: row })
                      }
                    >
                      <Check />
                      {t("salary.approve")}
                    </Button>
                  )}
                  {review && (
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() =>
                        setSession({ mode: "reject", record: row })
                      }
                    >
                      <Undo2 />
                      {t("salary.reject")}
                    </Button>
                  )}
                  {row.stage === "approved" &&
                    row.day <= person.today &&
                    api.can("apply", "hr.salary.apply") && (
                      <Button
                        type="button"
                        onClick={() =>
                          setSession({ mode: "apply", record: row })
                        }
                      >
                        <ClipboardCheck />
                        {t("salary.apply")}
                      </Button>
                    )}
                </div>
              )}
            </article>
          );
        })}
      </Card>
      {session?.mode === "request" && (
        <SalaryForm
          person={person}
          task={session.task}
          close={close}
          stale={!edit || !!current}
          api={api}
        />
      )}
      {session && session.mode !== "request" && (
        <Decision
          session={session}
          api={api}
          person={person}
          close={close}
          stale={
            current?.id !== session.record.id ||
            current.revision !== session.record.revision
          }
        />
      )}
    </div>
  );
}
