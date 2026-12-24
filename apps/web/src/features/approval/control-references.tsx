import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner } from "@/features/identity/shared";
import {
  DirectoryReference,
  useReferences,
} from "@/features/application-runtime/protocol/directory-reference";
import {
  approvalDepartmentOptions,
  approvalRelatedRequests,
  identityAccountOptions,
} from "@/lib/capabilities";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Button } from "@/components/ui/button";
import type { Field } from "./design";

export type ControlProps = {
  field: Field;
  value: unknown;
  update?: (value: unknown) => void;
};

export function Contacts({ field, value, update }: ControlProps) {
  const { t } = useTranslation("approval");
  const session = useSession();
  const source =
    field.type === "member"
      ? {
          permission: "identity.account.options",
          source: "accounts",
          load: identityAccountOptions,
        }
      : {
          permission: "identity.departments.read",
          source: "departments",
          load: approvalDepartmentOptions,
        };
  const ids: number[] = Array.isArray(value) ? value : [];
  const can = session.permissions.includes(source.permission);
  return (
    <div className="space-y-2">
      {ids.map((id) => (
        <div key={id} className="flex items-center gap-2">
          <ContactLabel id={id} source={source} enabled={can} />
          {update && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => update(ids.filter((v) => v !== id))}
            >
              {t("remove")}
            </Button>
          )}
        </div>
      ))}
      {update && (field.multiple || !ids.length) && (
        <DirectoryReference
          source={source}
          disabled={false}
          label={field.label}
          id={0}
          onChange={(id) => {
            if (id && !ids.includes(id)) update([...ids, id]);
          }}
        />
      )}
    </div>
  );
}
function ContactLabel({
  id,
  source,
  enabled,
}: {
  id: number;
  source: Parameters<typeof useReferences>[0];
  enabled: boolean;
}) {
  const { t } = useTranslation("approval");
  const query = useReferences(source, { search: "", ids: [id] }, enabled);
  if (!enabled) return <span>{t("forbidden")}</span>;
  if (query.error) return <ErrorBanner error={query.error} />;
  const item = query.data?.data.items[0];
  return (
    <span>
      {query.isPending
        ? t("searching")
        : item
          ? [item.label, item.code].join(" · ")
          : t("unavailableValue")}
    </span>
  );
}

export function Related({ value, update }: ControlProps) {
  const session = useSession();
  const { t } = useTranslation("approval");
  const enabled = session.permissions.includes("approval.instance.list");
  const query = useQuery({
    queryKey: [
      "approval.instance.list",
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
    ],
    enabled,
    queryFn: ({ signal }) => approvalRelatedRequests(signal),
    retry: false,
  });
  if (!enabled) return <p>{t("forbidden")}</p>;
  if (query.error) return <ErrorBanner error={query.error} />;
  if (query.isPending) return <p>{t("searching")}</p>;
  const ids: string[] = Array.isArray(value) ? value : [];
  const items = query.data.data.items.filter(
    (row) => row.externalNo && row.submissionStatus === "accepted",
  );
  const visible = update
    ? items
    : items.filter((row) => ids.includes(row.instanceId));
  return (
    <div className="max-h-52 space-y-2 overflow-y-auto">
      {!visible.length && <p>{t("empty")}</p>}
      {visible.map((row) => (
        <Label key={row.instanceId}>
          {update && (
            <Checkbox
              checked={ids.includes(row.instanceId)}
              onCheckedChange={(v) =>
                update(
                  v
                    ? [...ids, row.instanceId]
                    : ids.filter((id) => id !== row.instanceId),
                )
              }
            />
          )}
          {t("control.relatedLabel", {
            title: row.title,
            number: row.externalNo,
          })}
        </Label>
      ))}
      {ids
        .filter((id) => !items.some((r) => r.instanceId === id))
        .map((id) => (
          <p key={id}>
            {t("unavailableValue")}{" "}
            {update && (
              <Button
                type="button"
                variant="outline"
                onClick={() => update(ids.filter((x) => x !== id))}
              >
                {t("remove")}
              </Button>
            )}
          </p>
        ))}
    </div>
  );
}
