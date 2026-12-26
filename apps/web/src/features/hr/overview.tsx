import { useTranslation } from "react-i18next";
import { AlertTriangle, ChevronRight } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { EntityAvatar } from "@/components/shared/controls";
import { ShortDate } from "@/features/identity/shared";
import type { Dossier } from "./contract";
export function Checks({ record }: { record: Dossier }) {
  const { t } = useTranslation("hr");
  const conditions = record.issues.filter(
    (i) => i.code === "missing" && i.field !== "contacts",
  );
  const optional = record.issues.filter((i) => !conditions.includes(i));
  function label(key: string) {
    const k = key.split("[")[0];
    if (record.registration.materials.includes(k) && k !== "education")
      return t("materials." + k);
    if (record.registration.groups.some((g) => g.key === k))
      return t("groups." + k);
    return t("fields." + k);
  }
  return (
    <div className="grid gap-2 text-sm">
      {record.duplicate && (
        <Alert>
          <AlertTriangle />
          {t("duplicate")}
        </Alert>
      )}
      {conditions.length > 0 && (
        <div role="status" className="flex flex-wrap items-center gap-2">
          <span className="font-medium">{t("requiredFields")}</span>
          {conditions.map(({ field }) => (
            <Badge variant="secondary" key={field}>
              {label(field)}
            </Badge>
          ))}
        </div>
      )}
      {optional.length > 0 && (
        <Collapsible className="text-muted-foreground">
          <CollapsibleTrigger className="group inline-flex items-center gap-1 text-start hover:underline">
            <ChevronRight size={14} className="group-aria-expanded:rotate-90" />
            {t("optional", { count: optional.length })}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <ul className="mt-2 grid list-inside list-disc gap-1">
              {optional.map(({ field, code }, i) => (
                <li key={i}>
                  {t("checks." + code, {
                    field:
                      code === "material"
                        ? t("materials." + field)
                        : label(field),
                  })}
                </li>
              ))}
            </ul>
          </CollapsibleContent>
        </Collapsible>
      )}
    </div>
  );
}
export function Timeline({ record }: { record: Dossier }) {
  const { t } = useTranslation("hr");
  return (
    <ol className="grid gap-4">
      {record.history
        .slice()
        .reverse()
        .map((event) => (
          <li
            key={event.revision}
            className="grid gap-1 border-s-2 ps-4 text-sm"
          >
            <strong>{t("timeline." + event.event.slice(3))}</strong>
            <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
              {event.actorName && (
                <>
                  <EntityAvatar
                    size="sm"
                    name={event.actorName}
                    seed={event.actorName.codePointAt(0)}
                  />
                  {event.actorName}
                </>
              )}
              <ShortDate value={event.at} />
            </div>
            {event.arrivalDate && <p>{event.arrivalDate}</p>}
            {event.actualDate && <p>{event.actualDate}</p>}
            {event.reason && (
              <p className="whitespace-pre-wrap wrap-anywhere">
                {event.reason}
              </p>
            )}
            {event.state && <p>{t("provision." + event.state)}</p>}
            {event.issue && <p>{t("issue." + event.issue)}</p>}
            {event.previousApproval?.values && (
              <Collapsible>
                <CollapsibleTrigger className="group inline-flex items-center gap-1 text-start hover:underline">
                  <ChevronRight
                    size={14}
                    className="group-aria-expanded:rotate-90"
                  />
                  {t("previous")}
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <p>{event.previousApproval.externalNo}</p>
                  <dl className="grid gap-2 pt-2 sm:grid-cols-2">
                    {Object.entries(event.previousApproval.values)
                      .filter(([key]) => key !== "caseNo")
                      .map(([key, v]) => (
                        <div key={key}>
                          <dt className="text-muted-foreground">
                            {t("snapshot." + key)}
                          </dt>
                          <dd className="wrap-anywhere">{v}</dd>
                        </div>
                      ))}
                  </dl>
                </CollapsibleContent>
              </Collapsible>
            )}
          </li>
        ))}
    </ol>
  );
}
