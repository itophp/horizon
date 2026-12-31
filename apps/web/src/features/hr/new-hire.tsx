import { useRef, useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useTranslation } from "react-i18next";
import {
  ArrowRight,
  Check,
  ChevronRight,
  FileUp,
  LoaderCircle,
  Sparkles,
  UserPlus,
} from "lucide-react";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Alert } from "@/components/ui/alert";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { EditorDialog, ErrorBanner, Loading } from "@/features/identity/shared";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import {
  ack,
  applySuggestions,
  dossier,
  formSchema,
  recognized,
  type Suggestion,
  type Profile,
} from "./contract";
import { read } from "./documents";
import { PageEvidence, ResumeError } from "./resume";
import { RegistrationGroup } from "./registration";
import { useHR, type RuntimeProps } from "./runtime";
import {
  CodeImage,
  newToken,
  issueCode,
  type SupplementCode,
} from "./supplement-code";

const registration = dossier.pick({ registration: true });
const sections = [
  { name: "basic", groups: ["personal", "identity"] },
  {
    name: "background",
    groups: ["education", "experience", "projects", "certificates"],
  },
  { name: "job", groups: ["appointment", "arrival"] },
  { name: "family", groups: ["family", "contacts"] },
];
type Resume = { name: string; content: string; items: Suggestion[] };

export function NewHire({
  runtime,
  close,
}: {
  runtime: RuntimeProps;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const fileInput = useRef<HTMLInputElement>(null);
  const [token] = useState(newToken);
  const [fileError, setFileError] = useState(false);
  const [resume, setResume] = useState<Resume>();
  const [code, setCode] = useState<SupplementCode>();
  // Published versions before 1.6 only bind the profile action.
  const legacy = !runtime.events?.includes("recognize") && !runtime.data;
  const [editing, setEditing] = useState(legacy);
  const [tab, setTab] = useState("basic");
  const form = useForm({
    resolver: zodResolver(formSchema),
    defaultValues: { profile: {} },
  });
  const profile = useWatch({ control: form.control, name: "profile" });
  const source = registration.safeParse(runtime.data);
  const busy = !!api.busy;
  const canRead =
    api.ai &&
    api.can("recognize", "hr.resume.recognize") &&
    api.permissions.includes("hr.document.upload") &&
    api.permissions.includes("file.upload");
  const departments = api.directory("departments");
  function dismiss() {
    if (busy && api.busy !== "recognize") return;
    close();
    if (code) void api.emit("reload");
  }
  function upload(file: File) {
    api.clear();
    setFileError(false);
    if (
      !/\.(pdf|docx)$/i.test(file.name) ||
      !file.size ||
      file.size > 2 * 1024 * 1024
    )
      return setFileError(true);
    void api.run("recognize", async (signal) => {
      const content = await read(file);
      const { contacts, items } = await api.request(
        "recognize",
        { name: file.name, content },
        recognized,
        signal,
      );
      const values = applySuggestions(contacts, items);
      delete values.departmentId;
      form.reset({ profile: values });
      setResume({ name: file.name, content, items });
      setEditing(true);
    });
  }
  function update(next: Profile) {
    form.setValue("profile", next, { shouldDirty: true });
  }
  const submit = form.handleSubmit(({ profile }) =>
    api.run("create", async (signal) => {
      if (legacy) {
        const result = await api.request(
          "create",
          { profile },
          ack,
          signal,
          true,
        );
        close();
        await api.emit("open", { id: result.id });
        return;
      }
      if (!profile.departmentId) return;
      const input = resume
        ? { profile, resume: { name: resume.name, content: resume.content } }
        : { profile };
      const result = await issueCode(api, "create", input, token, signal);
      setCode(result);
      setResume(undefined);
      form.reset();
    }),
  );
  const description = code
    ? "supplement.instructions"
    : legacy
      ? "intake.legacy"
      : editing
        ? "intake.formHelp"
        : "intake.newHelp";
  const groups = source.data?.registration.groups;
  return (
    <EditorDialog
      open
      wide={editing && !code}
      title={t(code ? "intake.created" : "new")}
      description={t(description)}
      onOpenChange={(open) => {
        if (!open) dismiss();
      }}
    >
      {code ? (
        <>
          <CodeImage code={code} />
          <div className="flex flex-wrap justify-end gap-2">
            <Button type="button" variant="outline" onClick={dismiss}>
              {t("done")}
            </Button>
            <Button
              type="button"
              onClick={() => {
                close();
                void api.emit("open", { id: code.id });
              }}
            >
              {t("intake.open")}
              <ArrowRight />
            </Button>
          </div>
        </>
      ) : !legacy && !groups ? (
        runtime.data ? (
          <Alert variant="destructive">{t("invalid")}</Alert>
        ) : (
          <Loading />
        )
      ) : !editing ? (
        <div className="grid gap-4">
          {canRead ? (
            <div className="grid justify-items-center gap-3 rounded-xl border border-dashed bg-muted/30 px-5 py-6 text-center">
              <input
                className="hidden"
                aria-label={t("intake.upload")}
                type="file"
                accept=".docx,.pdf"
                ref={fileInput}
                disabled={busy}
                onChange={(e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (file) upload(file);
                }}
              />
              <Button
                type="button"
                onClick={() => fileInput.current?.click()}
                disabled={busy}
              >
                {busy ? <LoaderCircle className="animate-spin" /> : <FileUp />}
                {t(busy ? "intake.reading" : "intake.upload")}
              </Button>
              <p className="text-sm text-muted-foreground">{t("ai.support")}</p>
              <p className="text-xs leading-relaxed text-muted-foreground">
                {t("intake.privacy")}
              </p>
            </div>
          ) : (
            <Alert>{t("intake.noAI")}</Alert>
          )}
          {fileError && (
            <Alert variant="destructive">{t("intake.invalidFile")}</Alert>
          )}
          {!!api.error && <ResumeError error={api.error} newHire />}
          <div className="flex justify-between gap-2">
            <Button type="button" variant="outline" onClick={dismiss}>
              {t("back")}
            </Button>
            <Button
              type="button"
              variant="ghost"
              disabled={busy}
              onClick={() => {
                api.clear();
                setEditing(true);
              }}
            >
              {t("intake.manual")}
              <ArrowRight />
            </Button>
          </div>
        </div>
      ) : (
        <form className="grid min-w-0 gap-4" onSubmit={submit}>
          {resume && (
            <div className="grid min-w-0 gap-2 rounded-lg bg-muted/50 p-3 text-sm">
              <div className="flex items-center gap-2">
                <Sparkles className="size-4 shrink-0" />
                <span className="wrap-anywhere font-medium">{resume.name}</span>
              </div>
              <p>
                {t(
                  Object.keys(form.formState.defaultValues?.profile ?? {})
                    .length
                    ? "intake.filled"
                    : "ai.empty",
                )}
              </p>
              {resume.items.length > 0 && (
                <Collapsible>
                  <CollapsibleTrigger className="group inline-flex items-center gap-1 text-muted-foreground hover:underline">
                    <ChevronRight
                      size={14}
                      className="group-aria-expanded:rotate-90"
                    />
                    {t("intake.evidence")}
                  </CollapsibleTrigger>
                  <CollapsibleContent>
                    <ul className="grid gap-1 pt-2">
                      {resume.items.map((item, index) => (
                        <li
                          key={index}
                          className="whitespace-pre-wrap wrap-anywhere"
                        >
                          <strong>{t("groups." + item.group)}</strong>{" "}
                          {item.page ? (
                            <PageEvidence item={item} />
                          ) : (
                            item.evidence
                          )}
                        </li>
                      ))}
                    </ul>
                  </CollapsibleContent>
                </Collapsible>
              )}
            </div>
          )}
          {!legacy && (
            <div className="grid gap-1.5">
              <span className="text-sm font-medium">
                {t("intake.department")}
              </span>
              {departments.allowed ? (
                <DirectoryReference
                  label={t("intake.department")}
                  id={Number(profile.departmentId ?? 0)}
                  source={departments}
                  disabled={busy}
                  onChange={(v) => update({ ...profile, departmentId: v })}
                />
              ) : (
                <ErrorBanner error={new ApiError("forbidden", 403)} />
              )}
            </div>
          )}
          {legacy ? (
            <RegistrationGroup
              group={{ key: "personal", fields: ["name"] }}
              profile={profile}
              disabled={busy}
              update={update}
            />
          ) : (
            <Tabs
              value={tab}
              onValueChange={(v) => setTab(String(v))}
              className="min-w-0 gap-4"
            >
              <div className="overflow-x-auto">
                <TabsList variant="line" aria-label={t("dossier")}>
                  {sections.map((section) => (
                    <TabsTrigger key={section.name} value={section.name}>
                      {t("tabs." + section.name)}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </div>
              {sections.map((section) => (
                <TabsContent
                  key={section.name}
                  value={section.name}
                  className="grid min-w-0 gap-5"
                >
                  {groups
                    ?.filter((g) => section.groups.includes(g.key))
                    .map((group) => (
                      <RegistrationGroup
                        key={group.key}
                        group={{
                          ...group,
                          fields: group.fields.filter(
                            (k) => k !== "departmentId",
                          ),
                        }}
                        profile={profile}
                        api={api}
                        disabled={busy}
                        update={update}
                      />
                    ))}
                </TabsContent>
              ))}
            </Tabs>
          )}
          {!!api.error && <ErrorBanner error={api.error} />}
          <div className="sticky bottom-0 flex flex-wrap items-center justify-end gap-2 border-t bg-background pt-3">
            {!legacy && !profile.departmentId && (
              <span className="me-auto text-sm text-muted-foreground">
                {t("intake.required")}
              </span>
            )}
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={dismiss}
            >
              {t("back")}
            </Button>
            <Button
              type="submit"
              disabled={busy || (!legacy && !profile.departmentId)}
            >
              {busy ? (
                <LoaderCircle className="animate-spin" />
              ) : legacy ? (
                <Check />
              ) : (
                <UserPlus />
              )}
              {t("intake.start")}
            </Button>
          </div>
        </form>
      )}
    </EditorDialog>
  );
}
