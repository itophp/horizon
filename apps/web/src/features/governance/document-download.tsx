import { useWorkspaceDraft } from "@/features/application-runtime/workspace";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useParams } from "react-router";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import { PageHeading } from "@/components/shared/page-heading";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import {
  documentArtifactId,
  downloadDocumentArtifact,
} from "./document-artifact";

type DownloadState =
  | { status: "pending" }
  | { status: "started"; filename: string }
  | { status: "failed"; error: unknown };

function DocumentDownload({ id }: { id: number }) {
  const { t } = useTranslation("governance");
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<DownloadState>({ status: "pending" });
  useWorkspaceDraft(state.status === "pending");

  function retry() {
    setState({ status: "pending" });
    setAttempt((value) => value + 1);
  }

  useEffect(() => {
    const controller = new AbortController();
    void downloadDocumentArtifact(id, controller.signal)
      .then((filename) => {
        if (filename) setState({ status: "started", filename });
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) setState({ status: "failed", error });
      });
    return () => controller.abort();
  }, [id, attempt]);

  return (
    <>
      <PageHeading
        title={state.status === "started" ? state.filename : t("download")}
      >
        {state.status === "started" && (
          <Button onClick={retry}>{t("download")}</Button>
        )}
      </PageHeading>
      {state.status === "pending" && <Loading />}
      {state.status === "failed" && (
        <ErrorBanner error={state.error} onRetry={retry} />
      )}
    </>
  );
}

export function DocumentDownloadPage() {
  const { id } = useParams();
  const fileId = documentArtifactId(id);
  return fileId !== undefined ? (
    <DocumentDownload key={fileId} id={fileId} />
  ) : (
    <ErrorBanner error={new ApiError("not_found", 404)} />
  );
}
