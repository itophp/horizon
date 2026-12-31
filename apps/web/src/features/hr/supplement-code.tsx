import { useState } from "react";
import { useTranslation } from "react-i18next";
import { LoaderCircle, QrCode } from "lucide-react";
import { z } from "zod";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { EditorDialog, ErrorBanner } from "@/features/identity/shared";
import { ack, type Dossier } from "./contract";
import type { Actions } from "./runtime";

const receipt = ack.extend({ supplementExpiresAt: z.string().min(1) });
export type SupplementCode = { image: string; expires: string; id: string };

export function newToken() {
  return Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
}

async function supplementImage(token: string) {
  // Render locally before committing. A failed QR import must not create a case.
  const { toString } = await import("qrcode");
  const url = new URL("/onboarding/supplement", window.location.origin);
  url.hash = token;
  const svg = await toString(url.href, { type: "svg", margin: 4 });
  return "data:image/svg+xml," + encodeURIComponent(svg);
}

export async function prepareSupplement() {
  const value = newToken();
  const image = await supplementImage(value);
  return {
    value,
    render(data: unknown) {
      const { id, supplementExpiresAt: expires } = receipt.parse(data);
      return <CodeImage code={{ id, expires, image }} />;
    },
  };
}

export async function issueCode(
  api: Actions,
  event: "create" | "issueSupplement",
  input: Record<string, unknown>,
  token: string,
  signal: AbortSignal,
): Promise<SupplementCode> {
  const image = await supplementImage(token);
  const result = await api.request(
    event,
    { ...input, supplementToken: token },
    receipt,
    signal,
    true,
  );
  return {
    id: result.id,
    expires: result.supplementExpiresAt,
    image,
  };
}

export function CodeImage({ code }: { code: SupplementCode }) {
  const { t, i18n } = useTranslation("hr");
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(
    window.location.hostname,
  );
  return (
    <div className="grid justify-items-center gap-3 text-sm">
      <img
        className="size-56 max-w-full"
        src={code.image}
        alt={t("supplement.title")}
      />
      <p>
        {t("supplement.expires", {
          time: new Date(code.expires).toLocaleString(i18n.resolvedLanguage),
        })}
      </p>
      {local && <Alert>{t("supplement.local")}</Alert>}
    </div>
  );
}

export function ReissueCode({
  api,
  record,
  disabled,
}: {
  api: Actions;
  record: Dossier;
  disabled: boolean;
}) {
  const { t } = useTranslation("hr");
  const [token, setToken] = useState("");
  const [code, setCode] = useState<SupplementCode>();
  function close() {
    if (api.busy) return;
    setToken("");
    api.clear();
    if (code) {
      setCode(undefined);
      void api.emit("reload");
    }
  }
  function replace() {
    void api.run("issueSupplement", async (signal) => {
      setCode(
        await issueCode(
          api,
          "issueSupplement",
          { id: record.id, revision: record.revision },
          token,
          signal,
        ),
      );
    });
  }
  return (
    <>
      <Button
        type="button"
        variant="outline"
        disabled={disabled}
        onClick={() => {
          api.clear();
          setToken(newToken());
        }}
      >
        <QrCode />
        {t("supplement.reissue")}
      </Button>
      <EditorDialog
        open={!!token}
        title={t("supplement.title")}
        description={t(code ? "supplement.instructions" : "supplement.replace")}
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        {code ? (
          <CodeImage code={code} />
        ) : (
          !!api.error && <ErrorBanner error={api.error} />
        )}
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={!!api.busy}
            onClick={close}
          >
            {t(code ? "done" : "back")}
          </Button>
          {!code && (
            <Button type="button" disabled={disabled} onClick={replace}>
              {api.busy ? (
                <LoaderCircle className="animate-spin" />
              ) : (
                <QrCode />
              )}
              {t("supplement.reissue")}
            </Button>
          )}
        </div>
      </EditorDialog>
    </>
  );
}
