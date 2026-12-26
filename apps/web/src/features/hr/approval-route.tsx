import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { ChevronRight, ExternalLink } from "lucide-react";
import { EntityAvatar } from "@/components/shared/controls";
import type { Dossier } from "./contract";
import type { Actions } from "./runtime";

export function Route({ record, api }: { record: Dossier; api: Actions }) {
  const { t } = useTranslation("hr");
  const approval = record.approval;
  if (!approval.nodes?.length) return null;
  return (
    <section className="grid gap-3">
      <h3 className="font-medium">{t("route")}</h3>
      <ol className="flex flex-wrap gap-3">
        {approval.nodes.map((node, i) => (
          <li key={i} className="flex items-center gap-3">
            {i > 0 && (
              <ChevronRight
                size={16}
                aria-hidden
                className="text-muted-foreground"
              />
            )}
            {node.names.map((person, index) => (
              <div key={index} className="flex items-center gap-2">
                <EntityAvatar
                  size="sm"
                  name={person}
                  seed={person.codePointAt(0)}
                />
                <div>
                  <p className="text-xs text-muted-foreground">{node.name}</p>
                  <p className="text-sm font-medium">
                    {person || t("unknownPerson")}
                  </p>
                </div>
              </div>
            ))}
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {approval.externalNo && (
          <span>{t("approvalNo", { number: approval.externalNo })}</span>
        )}
        {approval.businessStatus && (
          <span>{t("approval:business." + approval.businessStatus)}</span>
        )}
        {approval.syncStatus && (
          <span className="text-muted-foreground">
            {t("approval:sync." + approval.syncStatus)}
          </span>
        )}
        {approval.reason && (
          <span role="status">{t("approval:reason." + approval.reason)}</span>
        )}
      </div>
      {approval.instanceId &&
        approval.applicantId === api.accountId &&
        api.permissions.includes("approval.instance.get") && (
          <Link
            className="flex items-center gap-1 text-sm text-primary underline-offset-4 hover:underline"
            to={
              "/approval/instances/" + encodeURIComponent(approval.instanceId)
            }
          >
            <ExternalLink size={15} />
            {t("openApproval")}
          </Link>
        )}
      {approval.values && (
        <dl className="grid gap-x-5 gap-y-2 rounded-lg bg-muted/50 p-3 text-sm sm:grid-cols-2 xl:grid-cols-3">
          {Object.entries(approval.values)
            .filter(([key]) => key !== "caseNo")
            .map(([key, value]) => (
              <div key={key}>
                <dt className="text-xs text-muted-foreground">
                  {t("snapshot." + key)}
                </dt>
                <dd className="mt-1 whitespace-pre-wrap wrap-anywhere">
                  {value}
                </dd>
              </div>
            ))}
        </dl>
      )}
    </section>
  );
}
