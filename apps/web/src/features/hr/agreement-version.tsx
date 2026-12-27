import { useRef } from "react";
import { useTranslation } from "react-i18next";
import {
  CheckCircle2,
  Download,
  FilePenLine,
  FileSearch,
  FileX2,
  RefreshCcw,
  Send,
  Upload,
  XCircle,
} from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { downloadContent } from "@/features/governance/shared";
import { ShortDate } from "@/features/identity/shared";
import { ack, original } from "./contract";
import { versionOf } from "./lifecycle-contract";
import { ApprovalPreview } from "./lifecycle-preview";
import type { Agreement, AgreementDecision, Version } from "./agreement-model";
import type { Actions } from "./runtime";

export function VersionSummary({
  api,
  row,
  mine,
  canDownload,
  previous,
}: {
  api: Actions;
  row: Version;
  mine: boolean;
  canDownload: boolean;
  previous?: string;
}) {
  const { t } = useTranslation("hr");
  function download(fileId: number) {
    const event = mine ? "downloadMine" : "download";
    void api.run(event, async (signal) => {
      const result = await api.request(
        event,
        { id: row.id, fileId },
        original,
        signal,
      );
      downloadContent(
        result.name,
        Uint8Array.from(atob(result.content), (c) => c.charCodeAt(0)),
        result.mime,
      );
    });
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <h4 className="font-medium wrap-anywhere">{row.agreementNo}</h4>
        <Badge variant="secondary">{t("agreement.kinds." + row.kind)}</Badge>
        <Badge variant="outline">{t("agreement.states." + row.status)}</Badge>
      </div>
      {previous && (
        <p className="text-xs text-muted-foreground">
          {t("agreement.previous", { number: previous })}
        </p>
      )}
      <dl className="grid min-w-0 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {(
          [
            "category",
            "employer",
            "startDate",
            "endDate",
            "effectiveDate",
            "signedDate",
            "terminatedOn",
          ] as const
        ).map((key) => {
          const value = row[key];
          if (!value && key !== "endDate") return null;
          return (
            <div key={key} className="grid min-w-0 content-start gap-1">
              <dt className="text-xs text-muted-foreground">
                {t("agreement." + key)}
              </dt>
              <dd className="wrap-anywhere">
                {!value ? (
                  t("agreement.openEnded")
                ) : key === "category" || key === "employer" ? (
                  value
                ) : (
                  <ShortDate value={value} />
                )}
              </dd>
            </div>
          );
        })}
      </dl>
      {!!row.documents.length && (
        <ul className="grid gap-1">
          {row.documents.map((file) => (
            <li key={file.id} className="flex flex-wrap items-center gap-2">
              <span className="wrap-anywhere">{file.name}</span>
              {canDownload && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={!!api.busy}
                  onClick={() => download(file.id)}
                >
                  <Download />
                  {t("download")}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

export function AgreementActions({
  api,
  row,
  departed,
  today,
  open,
  reload,
}: {
  api: Actions;
  row: Agreement;
  departed: boolean;
  today: string;
  open: (decision: AgreementDecision) => void;
  reload: () => void;
}) {
  const { t } = useTranslation("hr");
  const picker = useRef<HTMLInputElement>(null);
  const can = (event: string) => api.can(event, "hr.agreement." + event);
  const { status, stale, approval } = row;
  const current = ["active", "upcoming", "expired"].includes(status);
  const editable = ["draft", "preview", "returned", "failed"].includes(status);
  const cancellable =
    editable || row.recoverable || (stale && status === "ready");
  function upload(file: File) {
    void api.run("upload", async (signal) => {
      const content = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result).split(",")[1]);
        reader.onerror = () => reject(reader.error);
        reader.readAsDataURL(file);
      });
      await api.request(
        "upload",
        { ...versionOf(row), name: file.name, content },
        ack,
        signal,
        true,
      );
      reload();
    });
  }
  const busy = !!api.busy;
  return (
    <>
      {row.note && (
        <p className="whitespace-pre-wrap wrap-anywhere">
          <span className="me-2 text-muted-foreground">
            {t("agreement.note")}
          </span>
          {row.note}
        </p>
      )}
      {approval.nodes?.length ? (
        <ApprovalPreview approval={approval} api={api} />
      ) : null}
      {stale && <Alert variant="destructive">{t("lifecycle.outdated")}</Alert>}
      {row.recoverable ? (
        <Alert>{t("agreement.recoverable")}</Alert>
      ) : (
        ["unknown", "unverified", "returned", "failed"].includes(status) && (
          <Alert>{t("lifecycle.advice." + status)}</Alert>
        )
      )}
      {status === "ready" && row.effectiveDate > today && (
        <Alert>{t("lifecycle.future", { date: row.effectiveDate })}</Alert>
      )}
      <div className="flex flex-wrap items-center gap-2 empty:hidden">
        {current && can("request") && (
          <>
            {!departed && (
              <>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => open({ event: "request", kind: "renew", row })}
                >
                  <RefreshCcw />
                  {t("agreement.kinds.renew")}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => open({ event: "request", kind: "amend", row })}
                >
                  <FilePenLine />
                  {t("agreement.kinds.amend")}
                </Button>
              </>
            )}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => open({ event: "request", kind: "terminate", row })}
            >
              <FileX2 />
              {t("agreement.kinds.terminate")}
            </Button>
          </>
        )}
        {editable &&
          can("preview") &&
          api.can("options", "hr.directory.options") && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy || stale}
              onClick={() => open({ event: "preview", row })}
            >
              <FileSearch />
              {t("preview")}
            </Button>
          )}
        {status === "preview" &&
          can("submit") &&
          approval.applicantId === api.accountId &&
          approval.previewId && (
            <Button
              type="button"
              size="sm"
              disabled={busy || stale}
              onClick={() => open({ event: "submit", row })}
            >
              <Send />
              {t("agreement.permissions.submit")}
            </Button>
          )}
        {status === "ready" && can("apply") && (
          <Button
            type="button"
            size="sm"
            disabled={busy || stale || row.effectiveDate > today}
            onClick={() => open({ event: "apply", row })}
          >
            <CheckCircle2 />
            {t("agreement.permissions.apply")}
          </Button>
        )}
        {status !== "cancelled" &&
          can("upload") &&
          api.permissions.includes("file.upload") && (
            <>
              <input
                hidden
                type="file"
                ref={picker}
                aria-label={t("agreement.permissions.upload")}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (file) upload(file);
                }}
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={() => picker.current?.click()}
              >
                <Upload />
                {t("agreement.permissions.upload")}
              </Button>
            </>
          )}
        {cancellable && can("cancel") && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => open({ event: "cancel", row })}
          >
            <XCircle />
            {t("agreement.permissions.cancel")}
          </Button>
        )}
      </div>
    </>
  );
}
