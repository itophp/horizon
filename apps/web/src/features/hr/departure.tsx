import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ClipboardCheck, LogOut, SearchCheck, UserMinus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { ShortDate } from "@/features/identity/shared";
import type { Change, Employee } from "./lifecycle-contract";
import type { Actions } from "./runtime";
import {
  DepartureAction,
  type DepartureMode,
  canRemove,
} from "./departure-action";
import { SettlementDialog } from "./departure-settlement";

type Mode = "settlement" | DepartureMode;

export function Departure({
  change,
  record,
  api,
}: {
  change: Change;
  record: Employee;
  api: Actions;
}) {
  const { t } = useTranslation("hr");
  const [editing, setEditing] = useState<{ mode: Mode; original: Change }>();
  const { wecom, settlementStage, status } = change;
  const applied = status === "applied";
  const stale = !applied && change.stale;
  const due = change.effectiveDate <= record.today;
  const busy = !!api.busy;
  const unsettled = settlementStage !== "approved";
  const canGet =
    !!settlementStage && api.can("settlementGet", "hr.settlement.get");
  const canApply = !applied && api.can("apply", "hr.lifecycle.apply");
  const canReconcile =
    applied &&
    !!wecom &&
    ["pending", "failed", "unknown", "sending"].includes(wecom.state) &&
    api.can("departureReconcile", "hr.departure.reconcile");
  const mayRemove = canRemove(api, change);
  function open(mode: Mode) {
    api.clear();
    setEditing({ mode, original: change });
  }
  function close() {
    setEditing(undefined);
    api.clear();
  }
  const original = editing?.original;
  const outdated =
    !!stale ||
    original?.revision !== change.revision ||
    original.status !== change.status ||
    original.settlementStage !== settlementStage ||
    original.wecom?.target !== wecom?.target ||
    original.wecom?.state !== wecom?.state;
  return (
    <div className="grid min-w-0 gap-3">
      {settlementStage && (
        <section className="flex flex-wrap items-center gap-2">
          <h3 className="font-medium">{t("departure.settlement")}</h3>
          <Badge variant="secondary">
            {t("departure.settlementStages." + settlementStage)}
          </Badge>
          {canGet && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy || !!stale}
              onClick={() => open("settlement")}
            >
              <ClipboardCheck />
              {t("departure.open")}
            </Button>
          )}
        </section>
      )}
      {!applied && unsettled && !stale && (
        <p className="text-sm text-muted-foreground">{t("departure.gate")}</p>
      )}
      {wecom && (
        <section className="grid gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-medium">{t("departure.wecomState")}</h3>
            <Badge
              variant={
                wecom.state === "failed" || wecom.state === "unknown"
                  ? "destructive"
                  : "outline"
              }
            >
              {t("departure.wecomStates." + wecom.state)}
            </Badge>
            {wecom.at && <ShortDate value={wecom.at} />}
          </div>
          {wecom.member && (
            <p className="text-sm wrap-anywhere">
              {t("departure.target", {
                member: wecom.member,
                company: wecom.company,
              })}
            </p>
          )}
          {!!wecom.issue && (
            <Alert>
              {t("departure.issues." + wecom.issue)}
              {!!wecom.code && t("departure.code", { code: wecom.code })}
            </Alert>
          )}
        </section>
      )}
      <div className="flex flex-wrap gap-2 empty:hidden">
        {canApply && (
          <Button
            type="button"
            disabled={busy || !due || !!stale || unsettled}
            onClick={() => open("apply")}
          >
            <LogOut />
            {t("departure.confirm")}
          </Button>
        )}
        {applied && mayRemove && (
          <Button
            type="button"
            variant="destructive"
            disabled={busy}
            onClick={() => open("departureRemove")}
          >
            <UserMinus />
            {t("departure.remove")}
          </Button>
        )}
        {canReconcile && (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => open("departureReconcile")}
          >
            <SearchCheck />
            {t("departure.reconcile")}
          </Button>
        )}
      </div>
      {editing &&
        (editing.mode === "settlement" ? (
          canGet && (
            <SettlementDialog
              api={api}
              change={editing.original}
              record={record}
              close={close}
              stale={outdated}
            />
          )
        ) : (
          <DepartureAction
            mode={editing.mode}
            api={api}
            change={editing.original}
            record={record}
            close={close}
            stale={
              outdated ||
              (editing.mode === "apply"
                ? !canApply || !due || unsettled
                : editing.mode === "departureRemove"
                  ? !mayRemove
                  : !canReconcile)
            }
          />
        ))}
    </div>
  );
}
