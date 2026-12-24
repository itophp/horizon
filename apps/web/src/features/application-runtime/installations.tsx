import { PageHeading } from "@/components/shared/page-heading";
import { Link, useNavigate } from "react-router";
import { PenLine, Plus, Settings2 } from "lucide-react";
import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { ApiError } from "@/api/client/request";
import { runtimeRead, runtimeExecute } from "@/lib/capabilities";
import {
  runtimeInstallationCatalogSchema,
  runtimeCompatibilityReportSchema,
  type RuntimeCandidate,
  type RuntimeApplicationState,
  type RuntimeInstallation,
} from "@/api/generated/runtime";
import { useSession } from "@/features/identity/auth";
import {
  DataTable,
  RowActions,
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

type CandidateGroup = {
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
  const client = useQueryClient();
  const navigate = useNavigate();
  // Permission points are capabilities: each lifecycle command is granted on
  // its own, so a row offers exactly the commands the account holds.
  const granted = (capability: string) =>
    session.permissions.includes(capability);
  const installationCommand = (action: string) =>
    granted(`application.runtime.installation.${action}`);
  const applicationCommand = (action: string) =>
    granted(`application.runtime.application.${action}`);
  const canDesign = granted("application.runtime.definition.propose");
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
  const [choice, setChoice] = useState<{
    pluginId: string;
    version?: string;
    installation?: RuntimeInstallation;
    action: string;
    affected: string;
    applicationId?: string;
  }>();
  const [error, setError] = useState<unknown>();
  const [pending, setPending] = useState(false);
  const [issues, setIssues] = useState<string[]>();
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
      header: t("version"),
      cell: (row) =>
        row.installation?.status === "uninstalled"
          ? "—"
          : (row.installation?.version ?? "—"),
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
      cell: ({ latest, installation, state, candidates }) => {
        if (latest?.base) return t("platformManaged");
        if (!latest)
          return t(
            state?.tenantCreated ? "tenantManaged" : "versionUnavailable",
          );
        if (!installation || installation.status === "uninstalled")
          return t("installationStates.uninstalled");
        if (
          !candidates.some(
            (candidate) => candidate.version === installation.version,
          )
        )
          return t("versionUnavailable");
        const upgrade =
          compareVersions(latest.version, installation.version) > 0
            ? t("upgradeAvailable")
            : t("manualUpgrade");
        return installationCommand("uninstall")
          ? t("canUninstall", { upgrade })
          : upgrade;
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
      cell: (row) => {
        const { pluginId, candidates, installation } = row;
        const { latest } = row;
        if (latest?.base || (!latest && !row.state?.tenantCreated)) return null;
        const installed = installation && installation.status !== "uninstalled";
        const currentAvailable = candidates.some(
          (candidate) => candidate.version === installation?.version,
        );
        const command = (
          action: string,
          version?: string,
          applicationId?: string,
        ) => {
          const name = t(
            `installationActions.${action.replace("application.", "")}`,
          );
          return {
            label: applicationId ? `${row.label}: ${name}` : name,
            danger: action === "uninstall",
            icon: <Settings2 size={14} />,
            onClick: () => {
              setChoice({
                affected: rows
                  .filter(
                    (other) =>
                      other.pluginId === pluginId &&
                      (!applicationId || applicationId === other.applicationId),
                  )
                  .map((other) => other.label)
                  .join(" · "),
                pluginId,
                installation,
                action,
                version,
                applicationId,
              });
              setError(undefined);
              setIssues(undefined);
            },
          };
        };
        type RowCommand = ReturnType<typeof command>;
        // A command is offered only together with the grant it submits.
        const whenGranted = (
          allowed: boolean,
          item: RowCommand,
        ): RowCommand[] => (allowed ? [item] : []);
        const actions: RowCommand[] = !latest
          ? []
          : installed
            ? [
                ...whenGranted(
                  installationCommand("check"),
                  command("check", latest.version),
                ),
                ...whenGranted(
                  compareVersions(latest.version, installation.version) > 0 &&
                    installationCommand("upgrade"),
                  command("upgrade", latest.version),
                ),
                ...whenGranted(
                  installationCommand("rollback") &&
                    candidates.some(
                      (candidate) =>
                        candidate.version === installation.previousVersion,
                    ),
                  command("rollback", installation.previousVersion),
                ),
              ]
            : whenGranted(
                installationCommand("install"),
                command("install", latest.version),
              );
        const designLink = canDesign && (
          <Link
            className="design-row-link"
            to={`/applications/design/${encodeURIComponent(row.applicationId)}`}
          >
            <PenLine size={13} />
            {t("design.action")}
          </Link>
        );
        if (installed && currentAvailable) {
          const enabled = installation.status === "enabled";
          actions.unshift(
            ...whenGranted(
              installationCommand(enabled ? "disable" : "enable"),
              command(enabled ? "disable" : "enable"),
            ),
            ...whenGranted(
              installationCommand("uninstall"),
              command("uninstall"),
            ),
          );
        }
        if (installed && (currentAvailable || !latest)) {
          const app = row.state;
          if (app) {
            const action = app.enabled
              ? "application.disable"
              : "application.enable";
            actions.push(
              ...whenGranted(
                applicationCommand(app.enabled ? "disable" : "enable"),
                command(action, undefined, app.applicationId),
              ),
            );
          }
        }
        return designLink || actions.length ? (
          <div className="design-row-actions">
            {designLink}
            {actions.length > 0 && <RowActions actions={actions} />}
          </div>
        ) : null;
      },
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
      <EditorDialog
        open={!!choice}
        onOpenChange={(open) => {
          if (!open && !pending) setChoice(undefined);
        }}
        title={
          choice
            ? t(
                `installationActions.${choice.action.replace("application.", "")}`,
              )
            : t("applications")
        }
        description={t("installationHint")}
      >
        {choice && (
          <>
            <p>{choice.affected}</p>
            {choice.version && (
              <p>
                {t("installationTargetVersion", { version: choice.version })}
              </p>
            )}
            {error !== undefined && <ErrorBanner error={error} />}
            {issues && (
              <ul>
                {issues.map((issue) => (
                  <li key={issue}>{t(`compatibilityIssues.${issue}`)}</li>
                ))}
              </ul>
            )}
            <Button
              type="button"
              disabled={pending}
              onClick={async () => {
                setPending(true);
                setError(undefined);
                try {
                  const input = {
                    pluginId: choice.pluginId,
                    ...(choice.applicationId
                      ? { applicationId: choice.applicationId }
                      : {}),
                    ...(choice.version ? { version: choice.version } : {}),
                    ...(choice.installation && choice.action !== "check"
                      ? { revision: choice.installation.revision }
                      : {}),
                  };
                  if (choice.action === "check") {
                    const report = runtimeCompatibilityReportSchema.parse(
                      await runtimeRead(
                        "application.runtime.installation.check",
                        input,
                      ),
                    );
                    setIssues(
                      report.issues.length ? report.issues : ["compatible"],
                    );
                  } else {
                    const result = await runtimeExecute(
                      choice.applicationId
                        ? `application.runtime.${choice.action}`
                        : `application.runtime.installation.${choice.action}`,
                      "1.0.0",
                      input,
                      crypto.randomUUID(),
                      crypto.randomUUID(),
                    );
                    if (result.status !== "succeeded")
                      throw ApiError.fromResult(result);
                    await client.invalidateQueries({
                      predicate: (query) =>
                        typeof query.queryKey[0] === "string" &&
                        query.queryKey[0].startsWith("runtime"),
                    });
                    setChoice(undefined);
                  }
                } catch (error) {
                  setError(error);
                } finally {
                  setPending(false);
                }
              }}
            >
              {t("confirm")}
            </Button>
          </>
        )}
      </EditorDialog>
    </>
  );
}
