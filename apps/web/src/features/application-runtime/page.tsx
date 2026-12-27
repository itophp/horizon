import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { useSession } from "@/features/identity/auth";
import { runtimeApplication } from "@/lib/capabilities";
import { pollingInterval, readQueryData } from "@/lib/query-state";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { ApiError } from "@/api/client/request";
import {
  validateDefinition,
  LocalBoundary,
  Diagnostic,
} from "./definition-validation";
import { ApplicationMessages } from "./application-messages";
import { useVerifiedRuntimeTarget } from "./catalog";
import { ProtocolPage } from "./protocol";
import { runtimeIdentity } from "./protocol/runtime-invalidation";
import type { RuntimePageHeading } from "./protocol/runtime-context";
import { useWorkspaceActive } from "./workspace";
import "./runtime.css";

export function ApplicationPage({
  applicationId,
  pageId,
  heading,
}: {
  applicationId: string;
  pageId: string;
  heading?: RuntimePageHeading;
}) {
  const session = useSession();
  const { i18n } = useTranslation();
  const authority = runtimeIdentity(session);
  const identity = authority + ":" + i18n.language;
  return (
    <LocalBoundary key={JSON.stringify([authority, applicationId, pageId])}>
      <ApplicationLoader
        applicationId={applicationId}
        pageId={pageId}
        identity={identity}
        heading={heading}
      />
    </LocalBoundary>
  );
}

function ApplicationLoader({
  applicationId,
  pageId,
  identity,
  heading,
}: {
  applicationId: string;
  pageId: string;
  identity: string;
  heading?: RuntimePageHeading;
}) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: ["runtime-definition", identity, applicationId],
    enabled: useWorkspaceActive(),
    queryFn: ({ client, queryKey, signal }) =>
      readQueryData(client, queryKey, signal, async () =>
        validateDefinition(await runtimeApplication(applicationId, signal)),
      ),
    retry: false,
    placeholderData: (previous) => previous,
    staleTime: 15_000,
    refetchOnWindowFocus: "always",
    refetchInterval: ({ state }) => pollingInterval(state.error, 60_000),
  });
  const verified = useVerifiedRuntimeTarget(identity, query);
  if (query.isPending) return <Loading />;
  const retry = () => void query.refetch({ cancelRefetch: false });
  if (query.data && verified)
    return (
      <DefinitionView
        application={query.data}
        pageId={pageId}
        error={query.error}
        onRetry={retry}
        heading={heading}
      />
    );
  if (query.isError && !(query.error instanceof ApiError))
    return (
      <>
        <Diagnostic error={query.error} />
        <Button variant="ghost" onClick={retry}>
          {t("admin:feedback.retry")}
        </Button>
      </>
    );
  if (query.isError) return <ErrorBanner error={query.error} onRetry={retry} />;
  return <Loading />;
}

function DefinitionView({
  application,
  pageId,
  error,
  onRetry,
  heading,
}: {
  application: import("@/api/generated/runtime").RuntimeApplicationV2;
  pageId: string;
  error: Error | null;
  onRetry: () => void;
  heading?: RuntimePageHeading;
}) {
  const { t } = useTranslation("runtime");
  const protocol = application.protocol;
  const protocolPage = protocol?.pages.find((page) => page.id === pageId);
  if (!protocol || !protocolPage)
    return <Alert variant="destructive">{t("denied")}</Alert>;
  return (
    <ApplicationMessages application={application}>
      {error && (
        <>
          <ErrorBanner error={error} onRetry={onRetry} />
          <p className="muted-text">{t("definitionExpired")}</p>
        </>
      )}
      <ProtocolPage
        application={protocol}
        page={protocolPage}
        readOnly={!!error}
        heading={heading}
        invocation={{
          applicationId: application.id,
          applicationVersion: application.applicationVersion,
          catalogRevision: application.catalogRevision,
          definitionDigest: application.definitionDigest,
          installationRevision: application.installationRevision ?? 1,
          metadataVersion: application.metadataVersion,
          pageId: protocolPage.id,
        }}
      />
    </ApplicationMessages>
  );
}
