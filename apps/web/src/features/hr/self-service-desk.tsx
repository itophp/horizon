import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  Check,
  CheckCircle2,
  FolderOpen,
  RefreshCw,
  XCircle,
} from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { EntityAvatar } from "@/components/shared/controls";
import { Loading } from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";
import { serviceDesk, type ServiceRequest } from "./self-service-contract";
import { RequestDetails } from "./self-service-details";
import { ReviewEditor, type Decision } from "./self-service-forms";

function Review({
  item,
  runtime,
}: {
  item: ServiceRequest;
  runtime: RuntimeProps;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [draft, setDraft] = useState<{
    decision: Decision;
    original: ServiceRequest;
  }>();
  const [saved, setSaved] = useState(false);
  const canDecide = api.can("decide", "hr.service.decide");
  const canForward =
    item.kind !== "departure" ||
    api.permissions.includes("hr.lifecycle.request");
  const pending = item.status === "pending";
  function open(decision: Decision) {
    api.clear();
    setSaved(false);
    setDraft({ decision, original: item });
  }
  return (
    <Card className="grid min-w-0 gap-4 p-4 sm:p-5">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <EntityAvatar name={item.name} seed={item.name.codePointAt(0)} />
          <div className="grid min-w-0 gap-1 wrap-anywhere">
            <h2 className="font-semibold">
              {[item.name, t("selfService.kind." + item.kind)].join(" · ")}
            </h2>
            <p className="text-sm text-muted-foreground">
              {[item.employeeNo, item.department, item.job]
                .filter(Boolean)
                .join(" · ")}
            </p>
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {api.can("staff", "hr.employee.get") && (
            <Button
              type="button"
              variant="outline"
              onClick={() => api.emit("staff", { id: item.employeeId })}
            >
              <FolderOpen />
              {t("roster.review")}
            </Button>
          )}
          {api.can("reload", "hr.service.get") && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              aria-label={t("refresh")}
              disabled={!!api.busy || runtime.dataRefreshing}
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
        <p role="status" className="flex items-center gap-2 text-sm">
          <Check size={16} />
          {t("selfService.decided")}
        </p>
      )}
      <RequestDetails item={item} />
      {item.status === "forwarded" &&
        item.changeStatus === "draft" &&
        !item.changeStale && <Alert>{t("selfService.forwarded")}</Alert>}
      {pending && canDecide && (
        <div className="flex flex-wrap justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={!!api.busy}
            onClick={() => open("reject")}
          >
            <XCircle />
            {t("selfService.decision.reject")}
          </Button>
          {canForward && (
            <Button
              type="button"
              disabled={!!api.busy || item.stale}
              onClick={() => open("approve")}
            >
              <CheckCircle2 />
              {t("selfService.decision." + item.kind)}
            </Button>
          )}
        </div>
      )}
      {draft && canDecide && (draft.decision === "reject" || canForward) && (
        <ReviewEditor
          api={api}
          original={draft.original}
          decision={draft.decision}
          stale={
            !pending ||
            item.revision !== draft.original.revision ||
            (!!item.stale && draft.decision === "approve")
          }
          close={() => setDraft(undefined)}
          saved={() => {
            setDraft(undefined);
            setSaved(true);
          }}
        />
      )}
    </Card>
  );
}

export function ServiceDesk(props: RuntimeProps) {
  const scope = useScopeKey();
  const { t } = useTranslation("hr");
  if (!props.data) return <Loading />;
  const result = serviceDesk.safeParse(props.data);
  if (!result.success || result.data.items.length !== 1)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const item = result.data.items[0];
  return <Review key={scope + item.id} item={item} runtime={props} />;
}
