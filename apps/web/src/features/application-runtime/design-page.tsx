import { useWorkspaceActive } from "./workspace";
import { PageHeading } from "@/components/shared/page-heading";
import { useState } from "react";
import { useParams, useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Blocks, GitMerge, History, RefreshCw, Rocket } from "lucide-react";
import { runtimeRead } from "@/lib/capabilities";
import {
  runtimeDefinitionListSchema,
  runtimeDefinitionViewSchema,
} from "@/api/generated/runtime";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs";
import { TaskPanel } from "./task-panel";
import { DesignVersion } from "./design-version";
import { DesignHistory } from "./design-history";
import { DesignBaseline } from "./design-baseline";
import { DesignContracts } from "./design-contracts";
import { DesignRequest } from "./design-request";
import { DesignOverview } from "./design-overview";

const tabs = ["candidate", "history", "baseline", "contracts"] as const;
type DesignTab = (typeof tabs)[number];

export function ApplicationDesignPage() {
  const { t, i18n } = useTranslation("runtime");
  const session = useSession();
  const { applicationId = "new" } = useParams();
  const [params, setParams] = useSearchParams();
  const isNew = applicationId === "new";
  const identity = JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
  ]);
  // Creating without proposal authority still requires a reviewer who can
  // read the unpublished candidate. Each flow checks the remaining grants.
  const active = useWorkspaceActive();
  const canPropose = session.permissions.includes(
    "application.runtime.definition.propose",
  );
  const canDesign =
    canPropose ||
    (session.permissions.includes("application.runtime.definition.create") &&
      session.permissions.includes("application.runtime.definition.publish"));
  const canGenerate =
    canPropose &&
    session.permissions.includes("assistant:use") &&
    session.permissions.includes("orchestration.workflow.run");
  const list = useQuery({
    queryKey: ["runtime-design-list", identity],
    queryFn: async ({ signal }) =>
      runtimeDefinitionListSchema.parse(
        await runtimeRead("application.runtime.definition.list", {}, signal),
      ),
    enabled: active && canDesign,
    retry: false,
  });
  const current = useQuery({
    queryKey: ["runtime-design-version", identity, applicationId],
    queryFn: async ({ signal }) =>
      runtimeDefinitionViewSchema.parse(
        await runtimeRead(
          "application.runtime.definition.get",
          { applicationId },
          signal,
        ),
      ),
    enabled: active && canDesign && !isNew,
    retry: false,
  });
  const parent = current.isSuccess ? current.data : undefined;
  const [legacyRun, setLegacyRun] = useState<number>();
  const selectedRun = params.get("designRun");
  const controlledRun =
    selectedRun &&
    /^[1-9][0-9]*$/.test(selectedRun) &&
    Number.isSafeInteger(Number(selectedRun))
      ? Number(selectedRun)
      : undefined;
  const runId = controlledRun ?? legacyRun;
  const entry = list.data?.items.find(
    (item) => item.applicationId === applicationId,
  );
  const label = entry
    ? (i18n.language.startsWith("zh") ? entry.labelZhCN : entry.labelEn) ||
      t(entry.labelKey)
    : t("design.heading");
  const title = isNew ? t("design.new") : label;
  const parents = [{ label: t("applications"), to: "/applications" }];
  const requestedTab = params.get("tab");
  const tab: DesignTab = (tabs as readonly string[]).includes(
    requestedTab ?? "",
  )
    ? (requestedTab as DesignTab)
    : "candidate";
  const updateTab = (value: string) => {
    if (!(tabs as readonly string[]).includes(value)) return;
    const next = new URLSearchParams(params);
    if (value === "candidate") next.delete("tab");
    else next.set("tab", value);
    setParams(next, { replace: true });
  };
  const heading = <PageHeading title={t("design.heading")} parents={parents} />;
  if (!canDesign) {
    return (
      <>
        {heading}
        <p role="status">{t("design.forbidden")}</p>
      </>
    );
  }
  if (list.isPending) {
    return (
      <>
        {heading}
        <Loading />
      </>
    );
  }
  if (list.isError) {
    return (
      <>
        {heading}
        <ErrorBanner error={list.error} />
      </>
    );
  }
  if (!isNew && !entry) {
    return (
      <>
        {heading}
        <p role="status">{t("design.unavailable")}</p>
      </>
    );
  }
  return (
    <>
      <PageHeading title={title} parents={parents}>
        {!isNew && (
          <Button
            type="button"
            variant="outline"
            disabled={current.isFetching}
            onClick={() => {
              void list.refetch();
              void current.refetch();
            }}
          >
            <RefreshCw
              size={14}
              className={current.isFetching ? "animate-spin" : undefined}
            />
            {t("design.refresh")}
          </Button>
        )}
      </PageHeading>
      <div className="design-layout">
        <div className="design-main">
          <Card render={<section />} variant="flush">
            <header className="panel-heading">
              <div>
                <h2>{t("design.workspace")}</h2>
                <p>{t("design.workspaceHint")}</p>
              </div>
              <span className="design-kicker">{title}</span>
            </header>
            <DesignRequest
              applicationId={isNew ? "new" : applicationId}
              canGenerate={canGenerate}
              key={identity + applicationId}
              parent={parent}
              refresh={() => {
                void list.refetch();
                if (!isNew) void current.refetch();
              }}
              onStarted={(id, controlled) => {
                const next = new URLSearchParams(params);
                if (controlled) next.set("designRun", String(id));
                else next.delete("designRun");
                setLegacyRun(controlled ? undefined : id);
                setParams(next, { replace: true });
              }}
            />
          </Card>
          {runId && (
            <TaskPanel
              key={identity + runId}
              runId={runId}
              controlled={!!controlledRun}
            />
          )}
          {!isNew &&
            (current.isPending ? (
              <Loading />
            ) : current.isError ? (
              <ErrorBanner error={current.error} />
            ) : (
              parent && (
                <Card
                  render={<section />}
                  variant="flush"
                  className="design-tabs"
                >
                  <Tabs
                    value={tab}
                    onValueChange={(value) => updateTab(String(value))}
                  >
                    <TabsList>
                      <TabsTrigger value="candidate">
                        <Rocket size={13} />
                        {t("design.tabs.candidate")}
                      </TabsTrigger>
                      <TabsTrigger value="history">
                        <History size={13} />
                        {t("design.tabs.history")}
                      </TabsTrigger>
                      <TabsTrigger value="baseline">
                        <GitMerge size={13} />
                        {t("design.tabs.baseline")}
                      </TabsTrigger>
                      <TabsTrigger value="contracts">
                        <Blocks size={13} />
                        {t("design.tabs.contracts")}
                      </TabsTrigger>
                    </TabsList>
                    <TabsContent value="candidate">
                      {tab === "candidate" && (
                        <DesignVersion
                          key={identity + applicationId}
                          applicationId={applicationId}
                          identity={identity}
                        />
                      )}
                    </TabsContent>
                    <TabsContent value="history">
                      {tab === "history" && (
                        <DesignHistory current={parent} identity={identity} />
                      )}
                    </TabsContent>
                    <TabsContent value="baseline">
                      {tab === "baseline" && (
                        <DesignBaseline
                          applicationId={applicationId}
                          identity={identity}
                          revision={parent.revision}
                        />
                      )}
                    </TabsContent>
                    <TabsContent value="contracts">
                      {tab === "contracts" && (
                        <DesignContracts identity={identity} />
                      )}
                    </TabsContent>
                  </Tabs>
                </Card>
              )
            ))}
        </div>
        {!isNew && parent && (
          <DesignOverview
            applicationId={applicationId}
            identity={identity}
            label={label}
            view={parent}
          />
        )}
      </div>
    </>
  );
}
