import { useId, type FormEvent } from "react";
import { KeyRound, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { CapabilityApproval } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export type DecideApproval = (
  approve: boolean,
  note: string,
  secureInput?: Record<string, string>,
) => Promise<void>;

export function SecureApprovalForm({
  approval,
  busy,
  onDecide,
}: {
  approval: CapabilityApproval;
  busy: boolean;
  onDecide: DecideApproval;
}) {
  const { t } = useTranslation("ai");
  const id = useId();
  const fields = approval.secureFields ?? [];
  const mailbox = approval.capability === "mail.mailbox.onboard";

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const values = Object.fromEntries(
      fields.map((field) => [field, String(data.get(field) ?? "")]),
    );
    form.reset();
    void onDecide(true, "", values);
  }

  return (
    <form className="grid gap-3" onSubmit={submit}>
      <p id={`${id}-hint`} className="text-sm text-muted-foreground">
        {t(mailbox ? "approval.mailboxSecureHint" : "approval.secureHint")}
      </p>
      {fields.map((field, index) => (
        <div className="grid gap-2" key={field}>
          <Label htmlFor={`${id}-${index}`}>
            {mailbox && field === "password"
              ? t("approval.mailboxCode")
              : t("approval.secureField", { field })}
          </Label>
          <Input
            id={`${id}-${index}`}
            name={field}
            type="password"
            autoComplete="off"
            aria-describedby={`${id}-hint`}
            maxLength={4096}
            disabled={busy}
            required
          />
        </div>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy}>
          <KeyRound aria-hidden="true" />
          {t(mailbox ? "approval.connectMailbox" : "approval.submitSecure")}
        </Button>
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
      </div>
    </form>
  );
}
