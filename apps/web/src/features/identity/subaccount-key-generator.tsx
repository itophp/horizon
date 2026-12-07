import { useEffect, useRef, useState } from "react";
import { Download, KeyRound } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { downloadContent } from "@/features/governance/shared";

function pem(label: "PUBLIC KEY" | "PRIVATE KEY", bytes: ArrayBuffer) {
  const encoded = btoa(
    Array.from(new Uint8Array(bytes), (byte) => String.fromCharCode(byte)).join(
      "",
    ),
  );
  const lines = encoded.match(/.{1,64}/g) ?? [];
  return [
    `-----BEGIN ${label}-----`,
    ...lines,
    `-----END ${label}-----`,
    "",
  ].join("\n");
}

export function SubaccountKeyGenerator({
  publicKey,
  onGenerated,
  disabled,
}: {
  publicKey: string;
  onGenerated: (publicKey: string) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  const lifetime = useRef<AbortController | null>(null);
  const tempKey = useRef<CryptoKey | null>(null);
  const [generatedPublicKey, setGeneratedPublicKey] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<"generate" | "download">();

  useEffect(() => {
    const operation = new AbortController();
    lifetime.current = operation;
    return () => {
      operation.abort();
      tempKey.current = null;
    };
  }, []);

  const hasMatchingPrivateKey =
    generatedPublicKey !== undefined && generatedPublicKey === publicKey;

  async function perform(action: "generate" | "download") {
    const signal = lifetime.current?.signal;
    if (!signal || signal.aborted || busy || disabled) return;
    setBusy(true);
    setError(undefined);
    try {
      if (action === "generate") {
        const pair = await crypto.subtle.generateKey("Ed25519", true, [
          "sign",
          "verify",
        ]);
        const publicPem = pem(
          "PUBLIC KEY",
          await crypto.subtle.exportKey("spki", pair.publicKey),
        );
        if (signal.aborted) return;
        tempKey.current = pair.privateKey;
        setGeneratedPublicKey(publicPem);
        onGenerated(publicPem);
      } else if (hasMatchingPrivateKey && tempKey.current) {
        const bytes = await crypto.subtle.exportKey("pkcs8", tempKey.current);
        if (!signal.aborted) {
          downloadContent(
            "iam-subaccount-private.pem",
            pem("PRIVATE KEY", bytes),
            "text/plain;charset=utf-8",
          );
        }
      }
    } catch {
      if (!signal.aborted) setError(action);
    } finally {
      if (!signal.aborted) setBusy(false);
    }
  }

  return (
    <div className="grid min-w-0 gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={disabled || busy}
          onClick={() => void perform("generate")}
        >
          <KeyRound /> {t("admin:subaccounts.generateKeyPair")}
        </Button>
        {hasMatchingPrivateKey && (
          <Button
            type="button"
            variant="outline"
            disabled={disabled || busy}
            onClick={() => void perform("download")}
          >
            <Download /> {t("admin:subaccounts.downloadPrivateKey")}
          </Button>
        )}
      </div>
      {hasMatchingPrivateKey && (
        <p className="text-sm text-muted-foreground" role="status">
          {t("admin:subaccounts.generatedKeyHelp")}
        </p>
      )}
      {error && (
        <p className="text-sm text-destructive" role="alert">
          {t(
            error === "generate"
              ? "admin:subaccounts.generateKeyError"
              : "admin:subaccounts.downloadKeyError",
          )}
        </p>
      )}
    </div>
  );
}
