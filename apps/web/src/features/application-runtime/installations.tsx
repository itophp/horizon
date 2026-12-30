import { MenuActivated } from "@/features/identity/menu-activation";
import { PageHeading } from "@/components/shared/page-heading";
import { useNavigate } from "react-router";
import { Plus, Settings2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  InstallationActions,
  InstallationDialog,
  type InstallationChoice,
} from "./installation-actions";
import { runtimeRead } from "@/lib/capabilities";
import {
  runtimeInstallationCatalogSchema,
  type RuntimeCandidate,
  type RuntimeApplicationState,
  type RuntimeInstallation,
} from "@/api/generated/runtime";
import { useSession } from "@/features/identity/auth";
import {
  DataTable,
  EditorDialog,
  ErrorBanner,
  EmptyState,
  Loading,
  type AdminColumn,
} from "@/features/identity/shared";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { SettingsConfigPanel } from "@/features/governance/settings";
import "./runtime.css";

export type CandidateGroup = {
  currentAvailable: boolean;
  upgradeAvailable: boolean;
  id: number;
  pluginId: string;
  applicationId: string;
  state?: RuntimeApplicationState;
  label: string;
  latest?: RuntimeCandidate;
  candidates: RuntimeCandidate[];
  installation?: RuntimeInstallation;
};

function compareVersions(left: string, right: string) {
  const a = left.split(".").map(Number);
  const b = right.split(".").map(Number);
  for (let i = 0; i < Math.max(a.length, b.length); i += 1) {
    const difference = (a[i] ?? 0) - (b[i] ?? 0);
    if (difference !== 0) return difference;
  }
  return 0;
}

function latestCandidate(candidates: RuntimeCandidate[]) {
  return candidates.reduce((best, candidate) =>
    compareVersions(candidate.version, best.version) > 0 ? candidate : best,
  );
}

export function InstallationsPage() {
  const { t, i18n } = useTranslation("runtime");
  const session = useSession();
  const navigate = useNavigate();
  // Permission points are capabilities: each lifecycle command is granted on
  // its own, so a row offers exactly the commands the account holds.
  const granted = (capability: string) =>
    session.permissions.includes(capability);
  const key = [
    "runtime-installations",
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
  ];
  const q = useQuery({
    queryKey: key,
    queryFn: async ({ signal }) =>
      runtimeInstallationCatalogSchema.parse(
        await runtimeRead("application.runtime.installation.list", {}, signal),
      ),
    enabled: granted("application.runtime.installation.list"),
    retry: false,
  });
  const [choice, setChoice] = useState<InstallationChoice>();
  const [editing, setEditing] = useState<string>();
  const isChinese = i18n.resolvedLanguage === "zh-CN";
  const rows = useMemo<CandidateGroup[]>(() => {
    if (!q.data) return [];
    const { candidates, applications, items } = q.data;
    const ids = new Map<string, string>();
    for (const candidate of candidates) {
      for (const id of candidate.applications) ids.set(id, candidate.pluginId);
    }
    for (const state of applications)
      ids.set(state.applicationId, state.pluginId);
    return Array.from(ids, ([applicationId, pluginId], id) => {
      const versions = candidates.filter(
        (c) =>
          c.pluginId === pluginId && c.applications.includes(applicationId),
      );
      const latest = versions.length ? latestCandidate(versions) : undefined;
      const state = applications.find((a) => a.applicationId === applicationId);
      const installation = items.find((item) => item.pluginId === pluginId);
      const current = versions.find((c) => c.version === installation?.version);
      const labelKey = (current ?? latest)?.labelKeys[applicationId];
      const label = labelKey
        ? t(labelKey)
        : isChinese
          ? state?.labelZhCN
          : state?.labelEn;
      return {
        id,
        pluginId,
        applicationId,
        latest,
        currentAvailable: !!current,
        upgradeAvailable:
          !!latest &&
          !!installation &&
          compareVersions(latest.version, installation.version) > 0,
        candidates: versions,
        state,
        installation,
        label: label || t("unavailableApplication"),
      };
    });
  }, [q.data, t, isChinese]);
  const canReadSettings = granted("settings.workspace.read");
  const selected = rows.find(
    (row) =>
      row.applicationId === editing &&
      row.state?.configurable &&
      canReadSettings,
  );
  type Row = (typeof rows)[number];
  const columns: AdminColumn<Row>[] = [
    {
      id: "application",
      header: t("application"),
      cell: (row) => row.label,
    },
    {
      id: "version",
      header: t("installedVersion"),
      cell: ({ installation }) => {
        if (!installation || installation.status === "uninstalled") return "—";
        return (
          <div className="grid gap-1">
            <span>{installation.version}</span>
            {installation.developmentDigest && (
              <span className="text-xs text-muted-foreground">
                {t("developmentVersion", {
                  digest: installation.developmentDigest.slice(0, 8),
                })}
              </span>
            )}
          </div>
        );
      },
    },
    {
      id: "deployedVersion",
      header: t("deployedVersion"),
      cell: ({ latest }) => latest?.version ?? "—",
    },
    {
      id: "status",
      header: t("status"),
      cell: (row) => {
        const status = row.installation?.status ?? "uninstalled";
        return t(
          "installationStates." +
            (status === "enabled" && row.state?.enabled === false
              ? "disabled"
              : status),
        );
      },
    },
    {
      id: "maintenance",
      header: t("maintenance"),
      cell: ({
        latest,
        installation,
        state,
        currentAvailable,
        upgradeAvailable,
      }) => {
        if (state?.tenantCreated) return t("tenantManaged");
        if (!installation || installation.status === "uninstalled")
          return t("installationStates.uninstalled");
        const policy = t(`versionPolicy.${installation.versionPolicy}`);
        const upgrade =
          !latest || !currentAvailable
            ? t("versionUnavailable")
            : upgradeAvailable
              ? t("upgradeAvailable")
              : t("manualUpgrade");
        return (
          <div className="grid gap-1">
            <span>
              {latest?.base
                ? t("platformManaged")
                : currentAvailable &&
                    granted("application.runtime.installation.uninstall")
                  ? t("canUninstall", { policy })
                  : policy}
            </span>
            {installation.autoUpgradeError ? (
              <span className="max-w-xs text-xs whitespace-normal text-destructive">
                {t("versionPolicy.blocked", {
                  reason: t(
                    `compatibilityIssues.${installation.autoUpgradeError}`,
                  ),
                })}
              </span>
            ) : !latest?.base ? (
              <span className="text-xs text-muted-foreground">{upgrade}</span>
            ) : null}
          </div>
        );
      },
    },
    {
      id: "configuration",
      header: t("configuration"),
      cell: (row) => {
        if (!row.state?.configurable) return t("noConfiguration");
        if (!canReadSettings) return t("configurationRestricted");
        return (
          <Button
            variant="outline"
            size="sm"
            onClick={() => setEditing(row.applicationId)}
          >
            <Settings2 size={14} />
            {t("configure")}
          </Button>
        );
      },
    },
    {
      id: "actions",
      header: t("actions"),
      cell: (row) => (
        <InstallationActions row={row} rows={rows} onChoose={setChoice} />
      ),
    },
  ];
  return (
    <>
      <PageHeading title={t("applications")} />
      {q.isPending ? (
        <Loading />
      ) : q.isError ? (
        <ErrorBanner error={q.error} />
      ) : (
        <div className="application-management">
          <MenuActivated />
          <Card render={<section />} variant="flush">
            <header className="panel-heading">
              <div>
                <h2>{t("installableApplications")}</h2>
                <p>{t("installableApplicationHint")}</p>
              </div>
              {granted("application.runtime.definition.create") && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => navigate("/applications/design/new")}
                >
                  <Plus size={14} />
                  {t("design.createApplication")}
                </Button>
              )}
            </header>
            {rows.length ? (
              <DataTable rows={rows} columns={columns} />
            ) : (
              <EmptyState />
            )}
          </Card>
        </div>
      )}
      {selected && (
        <EditorDialog
          wide
          open
          onOpenChange={(open) => {
            if (!open) setEditing(undefined);
          }}
          title={t("configurationTitle", { name: selected.label })}
          description={t("configurationHint")}
        >
          <SettingsConfigPanel
            key={JSON.stringify([
              ...key,
              selected.applicationId,
              selected.installation?.revision,
            ])}
            applicationId={selected.applicationId}
          />
        </EditorDialog>
      )}
      {choice && (
        <InstallationDialog
          choice={choice}
          onClose={() => setChoice(undefined)}
        />
      )}
    </>
  );
}
