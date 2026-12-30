import { useId, type FormEvent } from "react";
import { KeyRound, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { CapabilityApproval } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { frontendExtensions } from "@/app/plugins/builtins";
import { FederationProviders } from "@/features/identity/federation-providers";

export type DecideApproval = (
  approve: boolean,
  note: string,
  secureInput?: Record<string, string>,
) => Promise<void>;

export function browserControl(approval: CapabilityApproval) {
  const control = frontendExtensions.secureControls.get(
    approval.capability + "@" + approval.version,
  );
  return control && approval.secureFields?.includes(control.field)
    ? control
    : undefined;
}

const mailboxCredentials = new Set([
  "mail.mailbox.onboard",
  "mail.mailbox.credential.replace",
  "mail.shared.onboard",
  "mail.shared.credential.replace",
  "notification.mailbox.onboard",
  "notification.mailbox.credential.replace",
]);

export function SecureApprovalForm({
  approval,
  busy,
  onDecide,
}: {
  approval: CapabilityApproval;
  busy: boolean;
  onDecide: DecideApproval;
}) {
  const { t } = useTranslation(["ai", "admin"]);
  const id = useId();
  const spec = approval.secureFields ?? [];
  const control = browserControl(approval);
  const receive = spec.includes("$receive") || Boolean(control);
  const external =
    spec.includes("proof") &&
    approval.capability === "identity.externalIdentity.link";
  const secondFactor = spec.includes("?code") && spec.includes("?recoveryCode");
  // Contact verification also accepts these alternatives but needs neither
  // when MFA is disabled. Its server verifies the current enrollment.
  const requireFactor =
    secondFactor &&
    [
      "identity.mfa.renewRecoveryCodes",
      "identity.mfa.disable",
      "identity.mfa.replace",
    ].includes(approval.capability);
  const fields = spec
    .filter(
      (key) =>
        key !== "$receive" &&
        key !== control?.field &&
        !(secondFactor && key === "?recoveryCode"),
    )
    .map((key) => ({
      name: key.replace(/^\?/, ""),
      optional: key.startsWith("?") && !(requireFactor && key === "?code"),
    }));
  const mailbox = approval.capability === "mail.mailbox.onboard";

  function label(field: string) {
    switch (field) {
      case "password":
        return mailboxCredentials.has(approval.capability)
          ? t("approval.mailboxCode")
          : t("admin:login.password");
      case "initialPassword":
        return t("admin:accounts.newPassword");
      case "secondaryPassword":
        return t("admin:loginAssociation.secondaryPassword");
      case "secondaryFactor":
        return t("admin:loginAssociation.secondaryFactor");
      case "code":
        return secondFactor
          ? t("admin:login.secondFactorCode")
          : t("approval.verificationCode");
      case "factor":
        return t("admin:login.secondFactorCode");
      case "secret":
        return t("approval.secret");
      default:
        return t("approval.secureField", { field });
    }
  }

  const reject = (
    <Button
      type="button"
      variant="outline"
      disabled={busy}
      onClick={(event) => {
        event.currentTarget.form?.reset();
        void onDecide(false, "");
      }}
    >
      <X aria-hidden="true" />
      {t("approval.reject")}
    </Button>
  );

  if (external)
    return (
      <div className="grid gap-3">
        <p>{t("admin:security.externalHelp")}</p>
        <FederationProviders
          purpose="link"
          approvalId={approval.id}
          disabled={busy}
        />
        {reject}
      </div>
    );
  if (fields.some(({ name }) => name === "proof")) {
    return (
      <div className="grid gap-3">
        <p role="alert">{t("approval.verificationUnavailable")}</p>
        {reject}
      </div>
    );
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const values: Record<string, string> = {};
    for (const { name, optional } of fields) {
      const value = String(data.get(name) ?? "");
      if (optional && !value) continue;
      const key =
        secondFactor && name === "code" && value.length === 32
          ? "recoveryCode"
          : name;
      values[key] = value;
    }
    form.reset();
    void onDecide(true, "", Object.keys(values).length ? values : undefined);
  }

  return (
    <form className="grid gap-3" onSubmit={submit}>
      <p id={`${id}-hint`} className="text-sm text-muted-foreground">
        {t(
          receive
            ? "approval.receiveHint"
            : mailboxCredentials.has(approval.capability)
              ? "approval.mailboxSecureHint"
              : "approval.secureHint",
        )}
      </p>
      {fields.map(({ name: field, optional }, index) => (
        <div className="grid gap-2" key={field}>
          <Label htmlFor={`${id}-${index}`}>
            {optional
              ? t("approval.optionalField", { field: label(field) })
              : label(field)}
          </Label>
          <Input
            id={`${id}-${index}`}
            name={field}
            type="password"
            autoComplete="off"
            aria-describedby={`${id}-hint`}
            maxLength={4096}
            pattern={
              secondFactor && field === "code"
                ? "[0-9]{6}|[0-9a-f]{32}"
                : undefined
            }
            title={
              secondFactor && field === "code"
                ? t("admin:login.secondFactorInvalid")
                : undefined
            }
            disabled={busy}
            required={!optional}
          />
        </div>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy}>
          <KeyRound aria-hidden="true" />
          {t(
            receive
              ? "approval.receive"
              : mailbox
                ? "approval.connectMailbox"
                : "approval.submitSecure",
          )}
        </Button>
        {reject}
      </div>
    </form>
  );
}
