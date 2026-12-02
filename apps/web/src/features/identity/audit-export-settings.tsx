import {
  capabilityApprovals,
  capabilityDecide,
} from "@/api/generated/baseline";
import { ApiError } from "@/api/client/request";
import { usePermission } from "./auth";
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Check, RefreshCw, ShieldCheck, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import {
  configureAuditExport,
  readAuditExportPolicy,
} from "@/lib/capabilities";
import { SecurityConfirm } from "./security-confirm";
import {
  DataTable,
  EditorDialog,
  ErrorBanner,
  Loading,
  RowActions,
  ShortDate,
  type AdminColumn,
} from "./shared";

export function AuditExportSettings({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const policy = useQuery({
    queryKey,
    queryFn: ({ signal }) => readAuditExportPolicy(signal),
    retry: false,
  });
  if (policy.isPending) return <Loading />;
  if (policy.error)
    return (
      <ErrorBanner error={policy.error} onRetry={() => void policy.refetch()} />
    );
  const required = policy.data.data.required;
  return (
    <Card
      render={<section />}
      variant="flush"
      className="flex flex-col items-start gap-3 p-4"
    >
      <h2 className="text-base font-semibold">
        {t("admin:auditApproval.settings")}
      </h2>
      <p className="text-muted-foreground">
        {t(
          required
            ? "admin:auditApproval.required"
            : "admin:auditApproval.optional",
        )}
      </p>
      <Button
        type="button"
        variant="outline"
        onClick={() => {
          setReason("");
          setOpen(true);
        }}
      >
        <ShieldCheck />
        {t(
          required
            ? "admin:auditApproval.turnOff"
            : "admin:auditApproval.turnOn",
        )}
      </Button>
      {open && (
        <SecurityConfirm
          title={t("admin:auditApproval.settings")}
          description={t("admin:auditApproval.settingsHelp")}
          showFactor
          onClose={() => setOpen(false)}
          onConfirm={async (password, key, signal, factor) => {
            await configureAuditExport(
              {
                required: !required,
                password,
                factor: factor || undefined,
                reason,
              },
              key,
              signal,
            );
            if (!signal.aborted) await policy.refetch();
          }}
        >
          <label className="form-field">
            <span>{t("admin:platform.reason")}</span>
            <Input
              required
              minLength={5}
              maxLength={500}
              value={reason}
              onChange={(event) => setReason(event.target.value)}
            />
          </label>
        </SecurityConfirm>
      )}
    </Card>
  );
}

export function AuditExportReviewQueue({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const permitted = usePermission("capability:approve");
  const [selected, setSelected] = useState<{ id: number; approve: boolean }>();
  const [error, setError] = useState<unknown>();
  const queue = useQuery({
    queryKey: [...queryKey, "audit-export-review"],
    enabled: permitted,
    retry: false,
    queryFn: async ({ signal }) => {
      const response = await capabilityApprovals({ signal });
      if (response.status !== 200)
        throw new ApiError("forbidden", response.status);
      return response.data
        .filter(
          (item) =>
            item.capability === "identity.audit.requestExport" && !item.mine,
        )
        .map(({ id, expiresAt, arguments: input }) => {
          const args = input as
            { reason?: string; filter?: Record<string, unknown> } | undefined;
          return { id, expiresAt, reason: args?.reason, filter: args?.filter };
        });
    },
  });
  const decision = useMutation({
    retry: false,
    mutationFn: async ({ id, approve }: { id: number; approve: boolean }) => {
      const response = await capabilityDecide(id, { approve });
      if (response.status !== 200)
        throw new ApiError("forbidden", response.status);
      if (approve && response.data.status !== "succeeded")
        throw new ApiError(response.data.errorCode || "internal", 400);
    },
    onSuccess: async () => {
      setSelected(undefined);
      await queue.refetch();
    },
    onError: (cause) => setError(cause),
  });
  if (!permitted) return null;
  if (queue.isPending) return <Loading />;
  if (queue.error)
    return (
      <ErrorBanner error={queue.error} onRetry={() => void queue.refetch()} />
    );
  type ExportReview = NonNullable<typeof queue.data>[number];
  const columns: AdminColumn<ExportReview>[] = [
    {
      id: "reason",
      header: t("admin:platform.reason"),
      cell: (row) => (
        <span className="block min-w-32 max-w-80 whitespace-normal wrap-anywhere">
          {row.reason}
        </span>
      ),
    },
    {
      id: "filter",
      header: t("admin:actions.filter"),
      cell: (row) =>
        row.filter ? (
          <pre className="max-h-40 min-w-40 max-w-80 overflow-auto whitespace-pre-wrap text-xs">
            {JSON.stringify(row.filter, null, 2)}
          </pre>
        ) : null,
    },
    {
      id: "expires",
      header: t("admin:security.expires"),
      cell: (row) => <ShortDate value={row.expiresAt} />,
    },
    {
      id: "actions",
      className: "actions-column",
      header: t("admin:fields.actions"),
      cell: (row) => (
        <RowActions
          actions={[
            {
              label: t("admin:auditApproval.approve"),
              icon: <Check />,
              onClick: () => {
                setError(undefined);
                setSelected({ id: row.id, approve: true });
              },
            },
            {
              label: t("admin:auditApproval.reject"),
              icon: <X />,
              danger: true,
              onClick: () => {
                setError(undefined);
                setSelected({ id: row.id, approve: false });
              },
            },
          ]}
        />
      ),
    },
  ];
  return (
    <section
      className="flex min-w-0 flex-col gap-4"
      aria-label={t("admin:auditApproval.review")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {t("admin:auditApproval.review")}
        </h2>
        <Button
          type="button"
          variant="outline"
          disabled={queue.isFetching}
          onClick={() => void queue.refetch()}
        >
          <RefreshCw />
          {t("admin:actions.refresh")}
        </Button>
      </div>
      <DataTable
        framed
        serverPage
        rows={queue.data}
        columns={columns}
        emptyMessage={t("admin:auditApproval.noRequests")}
      />
      {selected && (
        <EditorDialog
          open
          onOpenChange={(open) => {
            if (!open && !decision.isPending) setSelected(undefined);
          }}
          title={t(
            selected.approve
              ? "admin:auditApproval.approve"
              : "admin:auditApproval.reject",
          )}
          description={t("admin:auditApproval.decideHelp")}
        >
          {!!error && <ErrorBanner error={error} />}
          <div className="form-actions">
            <Button
              type="button"
              variant="outline"
              disabled={decision.isPending}
              onClick={() => setSelected(undefined)}
            >
              <X />
              {t("admin:actions.cancel")}
            </Button>
            <Button
              type="button"
              disabled={decision.isPending}
              onClick={() => decision.mutate(selected)}
            >
              <Check />
              {t("admin:security.confirm")}
            </Button>
          </div>
        </EditorDialog>
      )}
    </section>
  );
}
