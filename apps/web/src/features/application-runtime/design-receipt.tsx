import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, RefreshCw } from "lucide-react";
import { DesignImpact } from "./design-impact";
import { ApiError } from "@/api/client/request";
import {
  runtimeDefinitionReceiptSchema,
  runtimeDefinitionViewSchema,
  type RuntimeDefinitionReceipt,
} from "@/api/generated/runtime";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { runtimeRead } from "@/lib/capabilities";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { DesignPreview } from "./design-preview";
import { DesignValidation } from "./design-validation";
import { useWorkspaceActive } from "./workspace";

function running(status: string) {
  return status === "running" || status === "awaiting_approval";
}

export function DesignReceipt({ runId }: { runId: number }) {
  const session = useSession();
  const identity = JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
  ]);
  const { t } = useTranslation("runtime");
  const client = useQueryClient();
  const active = useWorkspaceActive();
  const query = useQuery({
    queryKey: ["runtime-design-receipt", identity, runId],
    enabled: active,
    retry: false,
    queryFn: async ({ signal }) => {
      const result = runtimeDefinitionReceiptSchema.parse(
        await runtimeRead(
          "application.runtime.definition.receipt",
          { runId },
          signal,
        ),
      );
      if (result.runId !== runId) throw new ApiError("conflict", 409);
      return result;
    },
    refetchInterval: ({ state }) =>
      active &&
      state.status === "success" &&
      state.data &&
      running(state.data.status)
        ? 2500
        : false,
  });
  const data = query.isSuccess ? query.data : undefined;
  async function refresh() {
    const result = await query.refetch();
    if (result.isSuccess && data?.version) {
      // The same candidate can now have different role grants or a new
      // published baseline, even if its own immutable digest is unchanged.
      await client.invalidateQueries({
        queryKey: ["runtime-design-impact", identity, runId],
      });
    }
  }
  useEffect(() => {
    if (!data || running(data.status)) return;
    for (const key of [
      "runtime-design-list",
      "runtime-design-version",
      "runtime-design-history",
    ]) {
      void client.invalidateQueries({ queryKey: [key, identity] });
    }
  }, [client, data, identity]);
  return (
    <Card
      render={<section />}
      variant="flush"
      className="design-task"
      aria-label={t("design.receipt.title", { id: runId })}
    >
      <header className="panel-heading">
        <div>
          <h2>{t("design.receipt.title", { id: runId })}</h2>
          {data && (
            <p>
              {t("design.receipt.workflow", {
                status: t(`taskStates.${data.status}`),
              })}
            </p>
          )}
        </div>
        <Button
          type="button"
          variant="outline"
          disabled={query.isFetching}
          onClick={() => void refresh()}
        >
          <RefreshCw size={14} />
          {t("design.receipt.refresh")}
        </Button>
      </header>
      <div className="design-task-body" aria-live="polite">
        {query.isError ? (
          <ErrorBanner error={query.error} />
        ) : !data ? (
          <Loading />
        ) : !data.version ? (
          <p role="status">
            {t(`design.diagnostics.${data.diagnostic}`, {
              defaultValue: t("design.diagnostics.unconfirmed"),
            })}
          </p>
        ) : (
          <ReceiptReview key={data.digest} receipt={data} identity={identity} />
        )}
      </div>
    </Card>
  );
}

function ReceiptReview({
  receipt,
  identity,
}: {
  receipt: RuntimeDefinitionReceipt;
  identity: string;
}) {
  const { applicationId, version, revision, digest, publishedVersion } =
    receipt;
  const { t } = useTranslation("runtime");
  const [preview, setPreview] = useState(false);
  const [review, setReview] = useState(false);
  const snapshot = useQuery({
    queryKey: [
      "runtime-design-receipt-preview",
      identity,
      applicationId,
      version,
      digest,
    ],
    enabled: preview,
    retry: false,
    queryFn: async ({ signal }) => {
      const view = runtimeDefinitionViewSchema.parse(
        await runtimeRead(
          "application.runtime.definition.preview",
          { applicationId, version },
          signal,
        ),
      );
      if (
        !view.readOnly ||
        view.version !== version ||
        view.digest !== digest ||
        view.application.id !== applicationId
      )
        throw new ApiError("conflict", 409);
      return view;
    },
  });
  const current = receipt.isCurrentProposal;
  return (
    <>
      <div className="design-receipt-meta">
        <strong>
          {t("design.receipt.candidate", { applicationId, version })}
        </strong>
        <span>
          {t("design.controlled.parent", {
            version: receipt.parentVersion,
            revision,
          })}
        </span>
        <span>
          {t("design.published", {
            version: publishedVersion || t("design.notPublished"),
          })}
        </span>
        <span>
          {receipt.enabled
            ? t("design.stateEnabled")
            : t("design.stateDisabled")}
        </span>
        <code>{digest}</code>
      </div>
      <p role="status">
        {current
          ? t("design.receipt.current")
          : publishedVersion === version
            ? t("design.receipt.live")
            : t("design.receipt.stale")}
      </p>
      <strong>
        {receipt.validation === "passed"
          ? t("design.receipt.passed")
          : receipt.validation === "failed"
            ? t("design.receipt.failed")
            : t("design.receipt.unverified")}
      </strong>
      {receipt.diagnostic === "context_changed" && (
        <p>{t("design.receipt.contextChanged")}</p>
      )}
      <div className="design-actions">
        <Button
          type="button"
          variant="outline"
          onClick={() => setPreview(true)}
        >
          <Eye size={14} />
          {t("design.receipt.exact")}
        </Button>
        <Button type="button" variant="outline" onClick={() => setReview(true)}>
          {t("design.receipt.revalidate")}
        </Button>
        {current && (
          <Link
            className="underline"
            to={`/applications/design/${encodeURIComponent(applicationId)}?designRun=${receipt.runId}`}
          >
            {t("design.receipt.open")}
          </Link>
        )}
      </div>
      {review && (
        <section>
          <h3>{t("design.receipt.now")}</h3>
          <DesignValidation
            applicationId={applicationId}
            version={version}
            revision={revision}
            identity={identity}
          />
        </section>
      )}
      <DesignImpact receipt={receipt} identity={identity} />
      <small>{t("design.receipt.unchecked")}</small>
      <EditorDialog
        open={preview}
        onOpenChange={setPreview}
        title={t("design.receipt.exact")}
        description={t("design.previewHint")}
        wide
      >
        {preview &&
          (snapshot.isError ? (
            <ErrorBanner error={snapshot.error} />
          ) : snapshot.data ? (
            <DesignPreview current={snapshot.data} />
          ) : (
            <Loading />
          ))}
      </EditorDialog>
    </>
  );
}
