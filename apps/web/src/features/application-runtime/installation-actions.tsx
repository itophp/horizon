import { useState, type ComponentProps } from "react";
import { Link } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Check, PenLine, Pin, RefreshCw, Settings2 } from "lucide-react";
import { ApiError } from "@/api/client/request";
import {
  runtimeCompatibilityReportSchema,
  type RuntimeInstallation,
} from "@/api/generated/runtime";
import { runtimeRead, runtimeExecute } from "@/lib/capabilities";
import { Button } from "@/components/ui/button";
import {
  EditorDialog,
  ErrorBanner,
  RowActions,
} from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import type { CandidateGroup } from "./installations";

const lifecycle = {
  check: "application.runtime.installation.check",
  setVersionPolicy: "application.runtime.installation.setVersionPolicy",
  install: "application.runtime.installation.install",
  upgrade: "application.runtime.installation.upgrade",
  rollback: "application.runtime.installation.rollback",
  enable: "application.runtime.installation.enable",
  disable: "application.runtime.installation.disable",
  uninstall: "application.runtime.installation.uninstall",
  "application.enable": "application.runtime.application.enable",
  "application.disable": "application.runtime.application.disable",
} as const;

export type InstallationChoice = {
  pluginId: string;
  version?: string;
  versionPolicy?: "latest" | "fixed";
  installation?: RuntimeInstallation;
  action: keyof typeof lifecycle;
  affected: string;
  applicationId?: string;
};

export function InstallationActions({
  row,
  rows,
  onChoose,
}: {
  row: CandidateGroup;
  rows: CandidateGroup[];
  onChoose: (choice: InstallationChoice) => void;
}) {
  const { t } = useTranslation("runtime");
  const { permissions } = useSession();
  const { latest, pluginId, installation, state, currentAvailable } = row;
  if (latest?.base || (!latest && !state?.tenantCreated)) return null;
  const actions: ComponentProps<typeof RowActions>["actions"] = [];
  function offer(
    action: keyof typeof lifecycle,
    target: Pick<
      InstallationChoice,
      "version" | "versionPolicy" | "applicationId"
    > = {},
  ) {
    const { applicationId, versionPolicy } = target;
    if (!permissions.includes(lifecycle[action])) return;
    const name = t(
      `installationActions.${versionPolicy ?? action.replace("application.", "")}`,
    );
    const Icon =
      versionPolicy === "latest"
        ? RefreshCw
        : versionPolicy === "fixed"
          ? Pin
          : Settings2;
    actions.push({
      label: applicationId ? `${row.label}: ${name}` : name,
      danger: action === "uninstall",
      icon: <Icon size={14} />,
      onClick: () =>
        onChoose({
          action,
          pluginId,
          installation,
          ...target,
          affected: rows
            .filter(
              (other) =>
                other.pluginId === pluginId &&
                (!applicationId || applicationId === other.applicationId),
            )
            .map((other) => other.label)
            .join(" · "),
        }),
    });
  }
  if (installation && installation.status !== "uninstalled") {
    if (currentAvailable) {
      offer(installation.status === "enabled" ? "disable" : "enable");
      offer("uninstall");
    }
    if (latest) {
      if (installation.versionPolicy === "latest")
        offer("setVersionPolicy", {
          versionPolicy: "fixed",
          version: installation.version,
        });
      else if (permissions.includes("application.runtime.installation.upgrade"))
        offer("setVersionPolicy", {
          versionPolicy: "latest",
          version: latest.version,
        });
      offer("check", { version: latest.version });
      if (row.upgradeAvailable) offer("upgrade", { version: latest.version });
      if (
        row.candidates.some((c) => c.version === installation.previousVersion)
      )
        offer("rollback", { version: installation.previousVersion });
    }
    if (state && (currentAvailable || !latest))
      offer(state.enabled ? "application.disable" : "application.enable", {
        applicationId: state.applicationId,
      });
  } else if (latest) offer("install", { version: latest.version });
  const canDesign = permissions.includes(
    "application.runtime.definition.propose",
  );
  if (!canDesign && actions.length === 0) return null;
  return (
    <div className="design-row-actions">
      {canDesign && (
        <Link
          className="design-row-link"
          to={`/applications/design/${encodeURIComponent(row.applicationId)}`}
        >
          <PenLine size={13} />
          {t("design.action")}
        </Link>
      )}
      <RowActions actions={actions} />
    </div>
  );
}

export function InstallationDialog({
  choice,
  onClose,
}: {
  choice: InstallationChoice;
  onClose: () => void;
}) {
  const { t } = useTranslation("runtime");
  const client = useQueryClient();
  const [error, setError] = useState<unknown>();
  const [pending, setPending] = useState(false);
  const [issues, setIssues] = useState<string[]>();
  const [idempotencyKey] = useState(() => crypto.randomUUID());
  const { action, versionPolicy, installation } = choice;
  const description = versionPolicy
    ? t(`versionPolicy.${versionPolicy}Hint`)
    : action === "rollback" && installation?.versionPolicy === "latest"
      ? t("versionPolicy.rollbackHint")
      : t("installationHint");
  async function confirm() {
    setPending(true);
    setError(undefined);
    try {
      const input = {
        pluginId: choice.pluginId,
        ...(choice.applicationId
          ? { applicationId: choice.applicationId }
          : {}),
        ...(versionPolicy
          ? { versionPolicy }
          : choice.version
            ? { version: choice.version }
            : {}),
        ...(installation && action !== "check"
          ? { revision: installation.revision }
          : {}),
      };
      if (action === "check") {
        const report = runtimeCompatibilityReportSchema.parse(
          await runtimeRead(lifecycle.check, input),
        );
        setIssues(report.issues.length ? report.issues : ["compatible"]);
        return;
      }
      const result = await runtimeExecute(
        lifecycle[action],
        "1.0.0",
        input,
        idempotencyKey,
        crypto.randomUUID(),
      );
      if (result.status !== "succeeded") throw ApiError.fromResult(result);
      await client.invalidateQueries({
        predicate: (query) =>
          typeof query.queryKey[0] === "string" &&
          query.queryKey[0].startsWith("runtime"),
      });
      onClose();
    } catch (error) {
      setError(error);
    } finally {
      setPending(false);
    }
  }
  return (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open && !pending) onClose();
      }}
      title={t(
        `installationActions.${versionPolicy ?? action.replace("application.", "")}`,
      )}
      description={description}
    >
      <p>{choice.affected}</p>
      {choice.version && (
        <p>{t("installationTargetVersion", { version: choice.version })}</p>
      )}
      {error !== undefined && <ErrorBanner error={error} />}
      {issues && (
        <ul>
          {issues.map((issue) => (
            <li key={issue}>{t(`compatibilityIssues.${issue}`)}</li>
          ))}
        </ul>
      )}
      <Button type="button" disabled={pending} onClick={confirm}>
        <Check size={14} />
        {t("confirm")}
      </Button>
    </EditorDialog>
  );
}
