import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Check } from "lucide-react";
import { z } from "zod";
import { capabilityDecide } from "@/api/generated/baseline";
import type { CapabilityApproval } from "@/api/generated/models";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { capabilityLabel } from "@/lib/capability";
import { useRecordApprovalResult } from "./approval-results";
import { browserControl } from "./secure-approval";
import { useAiKey } from "./shared";

const credential = z.object({
  secret: z.string().min(1).optional(),
  proof: z.string().min(1).optional(),
  code: z.string().min(1).optional(),
  uri: z.string().startsWith("otpauth://").optional(),
  recoveryCodes: z.array(z.string()).optional(),
});

function Credential({ value }: { value: unknown }) {
  const { t } = useTranslation(["ai", "admin"]);
  const parsed = credential.safeParse(value);
  const { secret, proof, code, uri, recoveryCodes } = parsed.data ?? {};
  const [image, setImage] = useState<string>();
  useEffect(() => {
    if (!uri) return;
    let active = true;
    void import("qrcode")
      .then(({ toString }) => toString(uri, { type: "svg", margin: 4 }))
      .then((svg) => {
        if (active) setImage("data:image/svg+xml," + encodeURIComponent(svg));
      })
      .catch(() => {
        if (active) setImage("");
      });
    return () => {
      active = false;
    };
  }, [uri]);
  if (!secret && !proof && !code && !recoveryCodes?.length && !uri)
    return <p role="alert">{t("ai:approval.deliveryMissing")}</p>;
  return (
    <>
      {uri && (
        <>
          <p>{t("admin:security.enrollmentHelp")}</p>
          {image ? (
            <img
              className="size-56 max-w-full justify-self-center"
              src={image}
              alt={t("admin:security.enrollmentQrCode")}
            />
          ) : (
            image === "" && <p role="alert">{t("ai:approval.qrFailed")}</p>
          )}
        </>
      )}
      {[
        [t("ai:approval.secret"), secret],
        [t("ai:approval.proof"), proof],
        [t("admin:security.memberships.code"), code],
      ].map(
        ([label, text]) =>
          text && (
            <label key={label} className="grid gap-1">
              {label}
              <Input
                autoComplete="off"
                readOnly
                spellCheck={false}
                value={text}
                onFocus={(event) => event.target.select()}
              />
            </label>
          ),
      )}
      {!!recoveryCodes?.length && (
        <>
          <p>{t("admin:security.recoveryOnce")}</p>
          <ul className="grid gap-2 sm:grid-cols-2">
            {recoveryCodes.map((code) => (
              <li key={code}>
                <code className="break-all select-all">{code}</code>
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

// This is intentionally not a Query mutation. Neither the protected submission
// nor the one-time response belongs in the mutation cache or chat transcript.
export function useApprovalDecision() {
  const record = useRecordApprovalResult();
  const scope = JSON.stringify(useAiKey());
  const generation = useRef(0);
  const { t, i18n } = useTranslation("ai");
  const [receipt, setReceipt] = useState<{
    scope: string;
    action: string;
    content: ReactNode;
  }>();
  useEffect(() => {
    const clear = () => {
      generation.current++;
      setReceipt(undefined);
    };
    window.addEventListener("pagehide", clear);
    window.addEventListener("baseline:unauthenticated", clear);
    window.addEventListener("baseline:webmcp-revoke", clear);
    return () => {
      clear();
      window.removeEventListener("pagehide", clear);
      window.removeEventListener("baseline:unauthenticated", clear);
      window.removeEventListener("baseline:webmcp-revoke", clear);
    };
  }, [scope]);

  async function decideApproval(
    approval: CapabilityApproval,
    approve: boolean,
    note: string,
    input?: Record<string, string>,
  ) {
    const version = generation.current;
    const control = browserControl(approval);
    const prepared = approve && control ? await control.prepare() : undefined;
    if (version !== generation.current) return false;
    const receive = approval.secureFields?.includes("$receive");
    // An explicit empty submission distinguishes private collection from a
    // generic approval when the action needs no password or other input.
    const secureInput =
      control && prepared
        ? { ...input, [control.field]: prepared.value }
        : (input ?? (approve && receive ? {} : undefined));
    const response = await capabilityDecide(approval.id, {
      approve,
      note,
      ...(secureInput && { secureInput }),
    });
    if (version !== generation.current) return false;
    if (response.status !== 200)
      throw new ApiError("unavailable", response.status);
    const result = response.data;
    if (receive || prepared) {
      // Disabling MFA returns an empty recovery-code list by contract.
      if (
        approve &&
        result.status === "succeeded" &&
        !result.replayed &&
        approval.capability !== "identity.mfa.disable"
      ) {
        setReceipt({
          scope,
          action: approval.capability,
          content: prepared ? (
            prepared.render(result.data)
          ) : (
            <Credential value={result.data} />
          ),
        });
      }
      await record(approval, { ...result, data: undefined });
    } else {
      await record(approval, result);
    }
    return version === generation.current;
  }

  const delivery = receipt?.scope === scope && (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open) setReceipt(undefined);
      }}
      title={t("approval.deliveryTitle", {
        action: capabilityLabel(i18n, receipt.action),
      })}
      description={t("approval.deliveryHint")}
    >
      {receipt.content}
      <Button type="button" onClick={() => setReceipt(undefined)}>
        <Check aria-hidden />
        {t("approval.dismissDelivery")}
      </Button>
    </EditorDialog>
  );
  return { decideApproval, delivery };
}
