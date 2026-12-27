import { useTranslation } from "react-i18next";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { ApiError } from "@/api/client/request";
import {
  runtimeDefinitionDiffSchema,
  type RuntimeDefinitionReceipt,
  type RuntimeDefinitionImpact,
} from "@/api/generated/runtime";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner } from "@/components/shared/feedback";
import { runtimeRead } from "@/lib/capabilities";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
function Impacts({
  title,
  items,
}: {
  title: string;
  items: RuntimeDefinitionImpact[];
}) {
  const { t } = useTranslation("runtime");
  return (
    <Collapsible className="design-impact">
      <CollapsibleTrigger>
        {t("design.receipt.count", { title, count: items.length })}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul>
          {items.map((item) => (
            <li key={item.section + "/" + item.id}>
              {t("design.impact", {
                section: t(`design.sections.${item.section}`),
                id: item.id,
                change: t(`design.changes.${item.change}`),
              })}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  );
}

const roleList = z.object({
  items: z.array(
    z.object({
      name: z.string(),
      status: z.string(),
      grants: z.array(
        z.object({
          permission: z.string(),
          effect: z.string(),
          scope: z.string(),
        }),
      ),
    }),
  ),
});

export function DesignImpact({
  receipt,
  identity,
}: {
  receipt: RuntimeDefinitionReceipt;
  identity: string;
}) {
  const { applicationId, version, publishedVersion } = receipt;
  const { t } = useTranslation("runtime");
  const { permissions } = useSession();
  const canSeeRoles = permissions.includes("identity.roles.read");
  const roles = useQuery({
    queryKey: ["runtime-design-impact", identity, receipt.runId, "roles"],
    enabled: canSeeRoles && receipt.bindings.length > 0,
    retry: false,
    queryFn: async ({ signal }) =>
      roleList.parse(await runtimeRead("identity.roles.read", {}, signal)),
  });
  const canCompare =
    !!publishedVersion &&
    permissions.includes("application.runtime.definition.diff");
  const published = useQuery({
    queryKey: [
      "runtime-design-impact",
      identity,
      receipt.runId,
      "diff",
      applicationId,
      version,
      publishedVersion,
    ],
    enabled: canCompare,
    retry: false,
    queryFn: async ({ signal }) => {
      const diff = runtimeDefinitionDiffSchema.parse(
        await runtimeRead(
          "application.runtime.definition.diff",
          { applicationId, version },
          signal,
        ),
      );
      if (
        diff.baseVersion !== publishedVersion ||
        diff.candidateVersion !== version
      )
        throw new ApiError("conflict", 409);
      return diff.changes;
    },
  });
  return (
    <>
      {receipt.changes.length > 0 && (
        <Impacts
          title={t("design.receipt.increment")}
          items={receipt.changes}
        />
      )}
      {!publishedVersion && (
        <Impacts title={t("design.receipt.full")} items={receipt.additions} />
      )}
      {canCompare && published.isSuccess && (
        <Impacts title={t("design.diff")} items={published.data} />
      )}
      {canCompare && published.isError && (
        <ErrorBanner error={published.error} />
      )}
      {receipt.bindings.length > 0 && (
        <>
          <h3>{t("design.receipt.bindings")}</h3>
          <ul className="design-bindings">
            {receipt.bindings.map((binding) => {
              const matching =
                canSeeRoles &&
                roles.isSuccess &&
                roles.data.items.filter(
                  (role) =>
                    role.status === "active" &&
                    role.grants.some(
                      (grant) =>
                        grant.permission === binding.permission &&
                        grant.effect === "allow",
                    ),
                );
              return (
                <li key={binding.ref}>
                  <code className="me-2">{binding.ref}</code>
                  {binding.readOnly
                    ? t("design.receipt.read")
                    : t("design.receipt.manual")}
                  {!binding.available && (
                    <strong>{t("design.receipt.unavailable")}</strong>
                  )}
                  {matching && (
                    <p>
                      {t("design.receipt.roles", {
                        roles:
                          matching.map((role) => role.name).join(", ") ||
                          t("design.receipt.none"),
                      })}
                    </p>
                  )}
                </li>
              );
            })}
          </ul>
          {canSeeRoles && roles.isError && <ErrorBanner error={roles.error} />}
          <small>
            {canSeeRoles
              ? t("design.receipt.roleScope")
              : t("design.receipt.noRoles")}
          </small>
        </>
      )}
    </>
  );
}
