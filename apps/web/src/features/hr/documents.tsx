import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  Download,
  FileCheck2,
  FileX2,
  Paperclip,
  ScanText,
  Upload,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { downloadContent } from "@/features/governance/shared";
import {
  ack,
  type Dossier,
  type DocumentRef,
  type Profile,
  original,
} from "./contract";
import type { Actions } from "./runtime";
import { ResumeReview } from "./resume";

export function read(file: File) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1]);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}
export function Documents({
  api,
  record,
  profile,
  update,
  dirty,
  editable,
}: {
  api: Actions;
  record: Dossier;
  profile: Profile;
  update: (p: Profile) => void;
  dirty: boolean;
  editable: boolean;
}) {
  const { t } = useTranslation("hr");
  const [category, setCategory] = useState("resume");
  const [selected, setSelected] = useState<DocumentRef>();
  const picker = useRef<HTMLInputElement>(null);
  const key = { id: record.id, revision: record.revision };
  const locked = dirty || !!api.busy;
  const canUpload =
    record.stage !== "cancelled" && api.can("upload", "hr.document.upload");
  const canVerify =
    record.stage !== "cancelled" && api.can("inspect", "hr.document.verify");
  const canExtract =
    api.ai &&
    editable &&
    ["draft", "preview"].includes(record.stage) &&
    api.can("prepare", "hr.resume.prepare") &&
    api.can("extract", "hr.resume.extract");
  function upload(file: File) {
    void api.run("upload", async (signal) => {
      const content = await read(file);
      await api.request(
        "upload",
        { ...key, category, name: file.name, content },
        ack,
        signal,
        true,
      );
      await api.emit("reload");
    });
  }
  function inspect(fileId: number, verification: string) {
    void api.run("inspect", async (signal) => {
      await api.request(
        "inspect",
        { ...key, fileId, verification },
        ack,
        signal,
        true,
      );
      await api.emit("reload");
    });
  }
  function download(fileId: number) {
    void api.run("download", async (signal) => {
      const result = await api.request(
        "download",
        { id: key.id, fileId },
        original,
        signal,
      );
      downloadContent(
        result.name,
        Uint8Array.from(atob(result.content), (c) => c.charCodeAt(0)),
        result.mime,
      );
    });
  }
  return (
    <section className="grid min-w-0 gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="font-medium">{t("documents")}</h3>
        {canUpload && (
          <div className="flex flex-wrap items-center gap-2">
            <NativeSelect
              aria-label={t("category")}
              disabled={locked}
              value={category}
              onChange={(e) => setCategory(e.target.value)}
            >
              {record.registration.materials.map((k) => (
                <NativeSelectOption key={k} value={k}>
                  {t("materials." + k)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <input
              className="hidden"
              aria-label={t("selectFile")}
              type="file"
              ref={picker}
              disabled={locked}
              onChange={(e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (file) upload(file);
              }}
            />
            <Button
              type="button"
              disabled={locked}
              onClick={() => picker.current?.click()}
            >
              <Upload />
              {t("upload")}
            </Button>
          </div>
        )}
      </div>
      <p className="text-sm text-muted-foreground">
        {t(dirty ? "saveFirst" : "fileHelp")}
      </p>
      {record.documents.length === 0 && (
        <div className="grid justify-items-center gap-2 rounded-lg border border-dashed px-4 py-8 text-sm text-muted-foreground">
          <Paperclip />
          {t("noFiles")}
        </div>
      )}
      <ul className="grid divide-y">
        {record.documents.map((doc) => (
          <li
            key={doc.id}
            className="flex min-w-0 flex-wrap items-center justify-between gap-3 py-3"
          >
            <div className="grid min-w-0 gap-1.5">
              <span className="wrap-anywhere text-sm font-medium">
                {doc.name}
              </span>
              <span className="flex items-center gap-2 text-xs text-muted-foreground">
                {t("materials." + doc.category)}
                <Badge variant="secondary">
                  {t("entity:hr_document.states." + doc.verification)}
                </Badge>
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {doc.category === "resume" && canExtract && (
                <Button
                  type="button"
                  size="sm"
                  disabled={locked}
                  onClick={() => {
                    api.clear();
                    setSelected(doc);
                  }}
                >
                  <ScanText />
                  {t("extract")}
                </Button>
              )}
              {api.can("download", "hr.document.download") && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!!api.busy}
                  onClick={() => download(doc.id)}
                >
                  <Download />
                  {t("download")}
                </Button>
              )}
              {canVerify && doc.verification !== "verified" && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={locked}
                  onClick={() => inspect(doc.id, "verified")}
                >
                  <FileCheck2 />
                  {t("markVerified")}
                </Button>
              )}
              {canVerify && doc.verification !== "replace" && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={locked}
                  onClick={() => inspect(doc.id, "replace")}
                >
                  <FileX2 />
                  {t("requestReplacement")}
                </Button>
              )}
            </div>
          </li>
        ))}
      </ul>
      {selected && (
        <ResumeReview
          api={api}
          record={record}
          profile={profile}
          source={selected}
          update={update}
          close={() => {
            api.clear();
            setSelected(undefined);
          }}
        />
      )}
    </section>
  );
}
