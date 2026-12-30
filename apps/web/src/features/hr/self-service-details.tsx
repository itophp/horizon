import { Download } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { EntityAvatar } from "@/components/shared/controls";
import { downloadContent } from "@/features/governance/shared";
import { ShortDate } from "@/features/identity/shared";
import {
  profileFields,
  type Profile,
  type ServiceRequest,
} from "./self-service-contract";

export function ProfileDetails({
  data,
  comparison,
}: {
  data: Profile;
  comparison?: boolean;
}) {
  const { t } = useTranslation("hr");
  return (
    <dl
      className={`grid min-w-0 content-start gap-4 text-sm ${comparison ? "" : "sm:grid-cols-2 lg:grid-cols-3"}`}
    >
      {profileFields.map((field) => (
        <div key={field} className="grid min-w-0 gap-1">
          <dt className="text-xs text-muted-foreground">
            {t("fields." + field)}
          </dt>
          <dd className="wrap-anywhere">{data[field] || t("emptyField")}</dd>
        </div>
      ))}
      <div
        className={`col-span-full grid min-w-0 gap-2 ${comparison ? "" : "sm:grid-cols-2 lg:grid-cols-3"}`}
      >
        <dt className="col-span-full text-xs text-muted-foreground">
          {t("groups.contacts")}
        </dt>
        {!data.contacts.length && <dd>{t("emptyField")}</dd>}
        {data.contacts.map(({ name, relation, phone, priority }, index) => (
          <dd className="flex min-w-0 gap-2 wrap-anywhere" key={index}>
            {name && (
              <EntityAvatar name={name} seed={name.codePointAt(0)} size="sm" />
            )}
            <div className="grid min-w-0 gap-1">
              <p className="font-medium">
                {[name, relation].filter(Boolean).join(" · ") ||
                  t("unknownPerson")}
              </p>
              <p>{phone || t("emptyField")}</p>
              {priority && (
                <p className="text-xs text-muted-foreground">
                  {t("selfService.priority", { value: priority })}
                </p>
              )}
            </div>
          </dd>
        ))}
      </div>
    </dl>
  );
}

export function RequestStatus({ item }: { item: ServiceRequest }) {
  const { t } = useTranslation("hr");
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Badge variant={item.status === "rejected" ? "outline" : "secondary"}>
        {t("selfService.status." + item.status)}
      </Badge>
      {item.changeStale ? (
        <Badge variant="destructive">{t("selfService.invalidDeparture")}</Badge>
      ) : (
        item.kind === "departure" &&
        item.status === "forwarded" &&
        item.changeStatus && (
          <Badge variant="outline">
            {t("roster.steps." + item.changeStatus)}
          </Badge>
        )
      )}
    </div>
  );
}

export function RequestDetails({
  item,
  canDownload = false,
}: {
  item: ServiceRequest;
  canDownload?: boolean;
}) {
  const { t } = useTranslation("hr");
  const departure = item.kind === "departure";
  return (
    <div className="grid min-w-0 gap-4 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        <RequestStatus item={item} />
        <span className="text-muted-foreground">
          {t("selfService.createdAt")} <ShortDate value={item.createdAt} />
        </span>
        {item.reviewedAt && (
          <span className="text-muted-foreground">
            {t("selfService.reviewedAt")} <ShortDate value={item.reviewedAt} />
          </span>
        )}
      </div>
      {item.stale && item.status === "pending" && (
        <Alert variant="destructive">{t("selfService.stale")}</Alert>
      )}
      {item.changeStale && (
        <Alert variant="destructive">{t("selfService.changeStale")}</Alert>
      )}
      {item.kind === "profile" && (
        <div className="grid min-w-0 gap-4 sm:grid-cols-2">
          {(["before", "profile"] as const).map(
            (key) =>
              item[key] && (
                <section
                  key={key}
                  className="grid min-w-0 content-start gap-3 rounded-lg border p-4"
                >
                  <h3 className="font-medium">{t("selfService." + key)}</h3>
                  <ProfileDetails data={item[key]} comparison />
                </section>
              ),
          )}
        </div>
      )}
      {departure && item.lastWorkingDay && (
        <p>
          {t("departure.lastWorkingDay")}{" "}
          <time dateTime={item.lastWorkingDay}>{item.lastWorkingDay}</time>
        </p>
      )}
      {departure && item.effectiveDate && (
        <p>
          {t("selfService.proposedDate")}{" "}
          <time dateTime={item.effectiveDate}>{item.effectiveDate}</time>
        </p>
      )}
      {item.reason && (
        <div className="grid gap-1">
          <h3 className="font-medium">
            {t(departure ? "fields.leavingReason" : "selfService.purpose")}
          </h3>
          <p className="whitespace-pre-wrap wrap-anywhere">{item.reason}</p>
        </div>
      )}
      {item.note && (
        <div className="grid gap-1">
          <h3 className="font-medium">{t("selfService.reply")}</h3>
          <p className="whitespace-pre-wrap wrap-anywhere">{item.note}</p>
        </div>
      )}
      {item.kind === "certificate" &&
        item.status === "approved" &&
        item.certificate && (
          <section className="grid min-w-0 gap-3 rounded-lg border p-4">
            <h3 className="font-medium">{t("selfService.certificate")}</h3>
            <p className="whitespace-pre-wrap wrap-anywhere">
              {item.certificate}
            </p>
            {canDownload && (
              <Button
                type="button"
                variant="outline"
                className="justify-self-start"
                onClick={() =>
                  downloadContent(
                    t("selfService.fileName") + ".txt",
                    "\ufeff" + item.certificate,
                    "text/plain;charset=utf-8",
                  )
                }
              >
                <Download />
                {t("selfService.download")}
              </Button>
            )}
          </section>
        )}
    </div>
  );
}
