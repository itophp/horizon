import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Check, Download, RefreshCw, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { IdentityAuditRequestExportInput } from "@/api/generated/capability-identity";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import {
  listAuditExportPermits,
  requestAuditExport,
  securityAuditExport,
} from "@/lib/capabilities";
import { downloadContent } from "@/features/governance/shared";
import {
  DataTable,
  EditorDialog,
  ErrorBanner,
  Loading,
  ShortDate,
  type AdminColumn,
} from "./shared";

export function AuditExportRequest({
  filter,
  onClose,
}: {
  filter: IdentityAuditRequestExportInput["filter"];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [reason, setReason] = useState("");
  const [submitted, setSubmitted] = useState(false);
  const request = useRef<AbortController | null>(null);
  const key = useRef(crypto.randomUUID());
  useEffect(() => {
    const controller = new AbortController();
    request.current = controller;
    return () => controller.abort();
  }, []);
  const mutation = useMutation({
    mutationFn: async () => {
      const signal = request.current?.signal;
      if (!signal || signal.aborted) return;
      await requestAuditExport(
        { filter, reason: reason.trim(), requestId: key.current },
        key.current,
        signal,
      );
      if (!signal.aborted) setSubmitted(true);
    },
    retry: false,
  });
  return (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) onClose();
      }}
      title={t("admin:auditApproval.request")}
      description={t(
        submitted
          ? "admin:auditApproval.submitted"
          : "admin:auditApproval.requestHelp",
      )}
    >
      {!submitted && (
        <form
          className="entity-form"
          onSubmit={(event) => {
            event.preventDefault();
            if (reason.trim().length >= 5) mutation.mutate();
          }}
        >
          {mutation.error && <ErrorBanner error={mutation.error} />}
          <label className="form-field">
            <span>{t("admin:platform.reason")}</span>
            <Textarea
              required
              minLength={5}
              maxLength={500}
              value={reason}
              onChange={(event) => setReason(event.target.value)}
            />
          </label>
          <div className="form-actions">
            <Button
              type="button"
              variant="outline"
              disabled={mutation.isPending}
              onClick={onClose}
            >
              <X />
              {t("admin:actions.cancel")}
            </Button>
            <Button type="submit" disabled={mutation.isPending}>
              <Check />
              {t("admin:security.confirm")}
            </Button>
          </div>
        </form>
      )}
    </EditorDialog>
  );
}

export function ApprovedAuditExports({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const request = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    request.current = controller;
    return () => controller.abort();
  }, []);
  const permits = useQuery({
    queryKey: [...queryKey, "approved-audit-exports"],
    queryFn: ({ signal }) => listAuditExportPermits(signal),
    retry: false,
  });
  const download = useMutation({
    mutationFn: async (requestId: string) => {
      const signal = request.current?.signal;
      if (!signal || signal.aborted) return;
      const page = await securityAuditExport({ requestId }, signal);
      if (signal.aborted) return;
      downloadContent(
        "security-audit.json",
        JSON.stringify(page.data, null, 2),
        "application/json",
      );
      await permits.refetch();
    },
    retry: false,
  });
  type Permit = NonNullable<typeof permits.data>["data"]["items"][number];
  const columns: AdminColumn<Permit>[] = [
    {
      id: "scope",
      header: t("admin:security.audit.scope"),
      cell: (permit) =>
        t(
          permit.workspace
            ? "admin:security.audit.workspace"
            : "admin:security.audit.own",
        ),
    },
    {
      id: "records",
      header: t("admin:permissions.actions.records"),
      cell: (permit) => t("admin:auditApproval.rows", { count: permit.limit }),
    },
    {
      id: "expires",
      header: t("admin:security.expires"),
      cell: (permit) => <ShortDate value={permit.expiresAt} />,
    },
    {
      id: "actions",
      className: "actions-column",
      header: t("admin:fields.actions"),
      cell: (permit) => (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={download.isPending}
          onClick={() => download.mutate(permit.id)}
        >
          <Download />
          {t("admin:security.audit.export")}
        </Button>
      ),
    },
  ];
  return (
    <section
      className="flex min-w-0 flex-col gap-4"
      aria-label={t("admin:auditApproval.ready")}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">
          {t("admin:auditApproval.ready")}
        </h2>
        <Button
          type="button"
          variant="outline"
          disabled={permits.isFetching}
          onClick={() => void permits.refetch()}
        >
          <RefreshCw />
          {t("admin:actions.refresh")}
        </Button>
      </div>
      {download.error && <ErrorBanner error={download.error} />}
      {permits.isPending ? (
        <Loading />
      ) : permits.error ? (
        <ErrorBanner
          error={permits.error}
          onRetry={() => void permits.refetch()}
        />
      ) : (
        <DataTable
          framed
          serverPage
          rows={permits.data.data.items}
          columns={columns}
          emptyMessage={t("admin:auditApproval.empty")}
        />
      )}
    </section>
  );
}
