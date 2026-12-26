import { Alert } from "@/components/ui/alert";
import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { useSession } from "@/features/identity/auth";
import { runtimeApplication } from "@/lib/capabilities";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { ApiError } from "@/api/client/request";
import {
  validateDefinition,
  LocalBoundary,
  Diagnostic,
} from "./definition-validation";
import { ApplicationMessages } from "./application-messages";
import { ProtocolPage } from "./protocol";
import type { RuntimePageHeading } from "./protocol/protocol-page";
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
  const authority = JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.identityBindingId,
    session.authorizationVersion,
    [...session.permissions].sort(),
  ]);
  const identity = authority + ":" + i18n.language;
  return (
    <LocalBoundary key={authority + applicationId + pageId}>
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
  const query = useQuery({
    queryKey: ["runtime-definition", identity, applicationId],
    enabled: useWorkspaceActive(),
    queryFn: async ({ signal }) =>
      validateDefinition(await runtimeApplication(applicationId, signal)),
    retry: false,
    placeholderData: (previous) => previous,
    refetchInterval: 15000,
  });
  if (query.isPending) return <Loading />;
  if (query.data)
    return (
      <DefinitionView
        application={query.data}
        pageId={pageId}
        readOnly={query.isError}
        heading={heading}
      />
    );
  if (query.isError && !(query.error instanceof ApiError))
    return <Diagnostic error={query.error} />;
  if (query.isError)
    return (
      <ErrorBanner
        error={query.error}
        onRetry={() => {
          void query.refetch();
        }}
      />
    );
  return <Loading />;
}

function DefinitionView({
  application,
  pageId,
  readOnly,
  heading,
}: {
  application: import("@/api/generated/runtime").RuntimeApplicationV2;
  pageId: string;
  readOnly: boolean;
  heading?: RuntimePageHeading;
}) {
  const { t } = useTranslation("runtime");
  const protocol = application.protocol;
  const protocolPage = protocol?.pages.find((page) => page.id === pageId);
  if (!protocol || !protocolPage)
    return <Alert variant="destructive">{t("denied")}</Alert>;
  return (
    <ApplicationMessages application={application}>
      {readOnly && (
        <Alert variant="destructive">{t("definitionExpired")}</Alert>
      )}
      <ProtocolPage
        application={protocol}
        page={protocolPage}
        readOnly={readOnly}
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
