import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Check, LogOut, ShieldMinus } from "lucide-react";
import type { AiTaskGetOutput } from "@/api/generated/capability-ai-config";
import { Button } from "@/components/ui/button";
import { ReviewDialog } from "@/features/identity/access-reviews";
import { RevokeDeviceDialog } from "@/features/identity/security-devices";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { identityReviewList, identitySessions } from "@/lib/capabilities";
import { formatMoment } from "@/lib/capability";
import { useAiKey } from "./shared";

type TargetProps = {
  item: AiTaskGetOutput["items"][number];
  onSaved: () => Promise<unknown>;
};

export function TaskTarget(props: TargetProps) {
  const { item } = props;
  if (!item.ref || !item.revision || !item.resourceRef || !item.canAct)
    return null;
  if (item.kind === "device_sign_out") return <DeviceTarget {...props} />;
  if (item.kind === "access_review") return <ReviewTarget {...props} />;
  return null;
}

function DeviceTarget({ item, onSaved }: TargetProps) {
  const { t, i18n } = useTranslation(["ai", "admin"]);
  const [open, setOpen] = useState(false);
  const sessions = useQuery({
    queryKey: useAiKey("handoff-target", item.ref!),
    queryFn: identitySessions,
    gcTime: 0,
    retry: false,
  });
  if (sessions.isPending) return <Loading />;
  if (sessions.error)
    return (
      <ErrorBanner
        error={sessions.error}
        onRetry={() => void sessions.refetch()}
      />
    );
  const device = sessions.data.data.items.find(
    (d) => d.id === item.resourceRef,
  );
  if (!device || device.current) return <p>{t("handoff.unavailable")}</p>;
  return (
    <div className="grid gap-2">
      <span className="font-medium break-words">{device.device}</span>
      <span className="text-sm text-muted-foreground">
        {t("handoff.lastSeen", {
          time: formatMoment(i18n.language, device.lastSeenAt),
        })}
      </span>
      <Button
        type="button"
        variant="outline"
        className="justify-self-start"
        onClick={() => setOpen(true)}
      >
        <LogOut aria-hidden />
        {t("admin:security.revokeDevice")}
      </Button>
      {open && (
        <RevokeDeviceDialog
          selected={device}
          handoff={{ handoffRef: item.ref!, handoffRevision: item.revision! }}
          onClose={() => setOpen(false)}
          onSaved={onSaved}
        />
      )}
    </div>
  );
}

function ReviewTarget({ item, onSaved }: TargetProps) {
  const { t } = useTranslation(["ai", "admin"]);
  const id = Number(item.resourceRef);
  const [decision, setDecision] = useState<"retain" | "revoke">();
  const review = useQuery({
    queryKey: useAiKey("handoff-target", item.ref!),
    queryFn: ({ signal }) =>
      identityReviewList(
        { status: "pending", ...(id > 1 ? { after: id - 1 } : {}) },
        signal,
      ),
    gcTime: 0,
    retry: false,
  });
  if (review.isPending) return <Loading />;
  if (review.error)
    return (
      <ErrorBanner error={review.error} onRetry={() => void review.refetch()} />
    );
  const row = review.data.data.items.find((r) => r.id === id);
  if (!row) return <p>{t("handoff.unavailable")}</p>;
  return (
    <div className="grid gap-2">
      <p className="font-medium">
        {row.principalName || row.username || t("admin:review.unavailableName")}
      </p>
      <p>
        {row.kind === "membership"
          ? t("admin:review.membership")
          : row.roleName || t("admin:review.role")}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          onClick={() => setDecision("retain")}
        >
          <Check aria-hidden />
          {t("admin:review.retain")}
        </Button>
        <Button
          type="button"
          variant="outline"
          onClick={() => setDecision("revoke")}
        >
          <ShieldMinus aria-hidden />
          {t("admin:review.revoke")}
        </Button>
      </div>
      {decision && (
        <ReviewDialog
          operation={{ kind: "decision", row, decision }}
          handoff={{ handoffRef: item.ref!, handoffRevision: item.revision! }}
          onClose={() => setDecision(undefined)}
          onSaved={() => {
            setDecision(undefined);
            void onSaved();
          }}
        />
      )}
    </div>
  );
}
