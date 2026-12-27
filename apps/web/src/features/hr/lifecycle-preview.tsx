import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { ArrowRight, ExternalLink } from "lucide-react";
import { EntityAvatar } from "@/components/shared/controls";
import {
  assignmentFields,
  approvalFields,
  type Change,
} from "./lifecycle-contract";
import type { Actions } from "./runtime";

export function AssignmentDiff({ change }: { change: Change }) {
  const { t } = useTranslation("hr");
  const { before, after } = change;
  return (
    <dl className="grid gap-2 rounded-lg bg-muted/50 p-3">
      {(["department", "supervisor", ...assignmentFields] as const).map(
        (key) => {
          const id =
            key === "department"
              ? "departmentId"
              : key === "supervisor"
                ? "supervisorId"
                : key;
          const sameName = before[id] === after[id];
          if (sameName) {
            if (key !== "job" && key !== "grade") return null;
            const reference = key === "job" ? "jobId" : "gradeId";
            if (before[reference] === after[reference]) return null;
          }
          return (
            <div
              key={key}
              className="grid items-start gap-1 sm:grid-cols-[10rem_minmax(0,1fr)]"
            >
              <dt className="font-medium">
                {t("lifecycle.assignment." + key)}
              </dt>
              <dd className="grid min-w-0 grid-cols-[1fr_auto_1fr] items-center gap-2 wrap-anywhere">
                <span className="text-muted-foreground">
                  <span className="sr-only">{t("lifecycle.before")}</span>
                  {before[key] || t("emptyField")}
                </span>
                <ArrowRight aria-hidden size={16} />
                <span>
                  <span className="sr-only">{t("lifecycle.after")}</span>
                  {sameName
                    ? t("catalogPicker.sameName", { name: after[key] })
                    : after[key] || t("emptyField")}
                </span>
              </dd>
            </div>
          );
        },
      )}
    </dl>
  );
}

export function ApprovalPreview({
  approval,
  api,
}: {
  approval: Change["approval"];
  api: Actions;
}) {
  const { t } = useTranslation("hr");
  return (
    <div className="grid min-w-0 gap-3">
      <ol className="flex flex-wrap gap-4">
        {approval.nodes?.map((node) => (
          <li key={node.nodeId} className="grid gap-1">
            <p className="text-xs text-muted-foreground">
              {node.name || t("lifecycle.approver." + node.nodeId)}
            </p>
            {node.names.map((name, index) => (
              <div
                className="flex items-center gap-2 wrap-anywhere"
                key={index}
              >
                <EntityAvatar
                  size="sm"
                  name={name}
                  seed={name.codePointAt(0)}
                />
                {name || t("unknownPerson")}
              </div>
            ))}
          </li>
        ))}
      </ol>
      {approval.values && (
        <dl className="grid gap-3 rounded-lg border p-3 sm:grid-cols-2 lg:grid-cols-3">
          {approvalFields.map(
            (key) =>
              approval.values?.[key] && (
                <div key={key} className="grid min-w-0 content-start gap-1">
                  <dt className="text-xs text-muted-foreground">
                    {t("lifecycle.snapshot." + key)}
                  </dt>
                  <dd className="whitespace-pre-wrap wrap-anywhere">
                    {approval.values[key]}
                  </dd>
                </div>
              ),
          )}
        </dl>
      )}
      {approval.instanceId && (
        <div className="flex flex-wrap gap-3 text-muted-foreground">
          {approval.externalNo && (
            <span>{t("approvalNo", { number: approval.externalNo })}</span>
          )}
          {approval.businessStatus && (
            <span>{t("approval:business." + approval.businessStatus)}</span>
          )}
          {approval.syncStatus && (
            <span>{t("approval:sync." + approval.syncStatus)}</span>
          )}
          {approval.reason && (
            <span>{t("approval:reason." + approval.reason)}</span>
          )}
          {approval.applicantId === api.accountId && (
            <Link
              className="flex items-center gap-1 text-primary hover:underline"
              to={
                "/approval/instances/" + encodeURIComponent(approval.instanceId)
              }
            >
              <ExternalLink size={15} />
              {t("openApproval")}
            </Link>
          )}
        </div>
      )}
    </div>
  );
}
