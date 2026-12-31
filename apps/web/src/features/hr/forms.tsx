import { useState, useEffect, useEffectEvent, useRef } from "react";
import { useTranslation } from "react-i18next";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import {
  ScanText,
  Check,
  ClipboardCheck,
  FileText,
  History,
  LoaderCircle,
  Save,
  RefreshCw,
  Sparkles,
  Undo2,
  UserRound,
} from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs";
import { EntityAvatar } from "@/components/shared/controls";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { Checks, Timeline } from "./overview";
import {
  ack,
  assessment,
  dossier,
  formSchema,
  textOf,
  type Dossier,
  type Assessment,
  type Profile,
} from "./contract";
import { useHR, useScopeKey, type RuntimeProps } from "./runtime";
import { Handling } from "./handling";
import { RegistrationGroup } from "./registration";
import { ReissueCode } from "./supplement-code";
import { Documents } from "./documents";

const sections = [
  { name: "basic", groups: ["personal", "identity"], icon: UserRound },
  { name: "job", groups: ["appointment", "arrival"], icon: ClipboardCheck },
  { name: "family", groups: ["family", "contacts"], icon: UserRound },
  {
    name: "background",
    groups: ["education", "experience", "projects", "certificates"],
    icon: FileText,
  },
];
export function DossierEditor(props: RuntimeProps) {
  const scope = useScopeKey();
  const { t } = useTranslation("hr");
  if (!props.data) return <Loading />;
  const parsed = dossier.safeParse(props.data);
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return (
    <CaseEditor
      key={scope + parsed.data.id}
      record={parsed.data}
      runtime={props}
    />
  );
}
function CaseEditor({
  record,
  runtime,
}: {
  record: Dossier;
  runtime: RuntimeProps;
}) {
  const { t, i18n } = useTranslation("hr");
  const api = useHR(runtime);
  const [tab, setTab] = useState(
    ["draft", "returned", "failed"].includes(record.status)
      ? "basic"
      : "handling",
  );
  const [review, setReview] = useState<{
    revision: number;
    data: Assessment;
  }>();
  const [editRevision, setEditRevision] = useState<number>();
  const [saved, setSaved] = useState(false);
  const form = useForm({
    resolver: zodResolver(formSchema),
    values: { profile: record.profile },
    resetOptions: { keepDirtyValues: true },
  });
  const profile = useWatch({
    control: form.control,
    name: "profile",
    defaultValue: record.profile,
  });
  const dirty = form.formState.isDirty;
  const stale =
    dirty && editRevision !== undefined && editRevision !== record.revision;
  const name = textOf(profile.name) || t("unnamed");
  const editable =
    api.can("save", "hr.onboarding.save") &&
    ["draft", "preview", "failed", "returned", "ready", "confirmed"].includes(
      record.status,
    );
  const disabled = !!api.busy || !editable || stale;
  const advice = review?.revision === record.revision ? review.data : undefined;
  const canReview =
    editable &&
    record.stage !== "confirmed" &&
    api.ai &&
    api.can("review", "hr.onboarding.review");
  const submitted =
    record.stage === "draft" &&
    record.history.at(-1)?.event === "hr.onboarding.supplemented";
  const reviewed = useRef<number | null>(null);
  const checkSubmitted = useEffectEvent(() => {
    if (reviewed.current === record.revision) return;
    reviewed.current = record.revision;
    summarize();
  });
  useEffect(() => {
    if (!submitted || !canReview || disabled || dirty) return;
    const timer = window.setTimeout(checkSubmitted, 0);
    return () => window.clearTimeout(timer);
  }, [submitted, canReview, disabled, dirty, record.revision]);
  function update(next: Profile) {
    if (disabled) return;
    if (!dirty) setEditRevision(record.revision);
    setSaved(false);
    setReview(undefined);
    form.setValue("profile", next, { shouldDirty: true });
  }
  function reset() {
    form.reset({ profile: record.profile });
    api.clear();
    setEditRevision(undefined);
    setSaved(false);
  }
  const save = form.handleSubmit(({ profile }) =>
    api.run("save", async (signal) => {
      if (stale) return;
      await api.request(
        "save",
        { id: record.id, revision: record.revision, profile },
        ack,
        signal,
        true,
      );
      form.reset({ profile });
      setEditRevision(undefined);
      setSaved(true);
      await api.emit("reload");
    }),
  );
  function summarize() {
    void api.run("review", async (signal) => {
      const data = await api.request(
        "review",
        {
          id: record.id,
          revision: record.revision,
          locale: i18n.resolvedLanguage === "zh-CN" ? "zh-CN" : "en",
        },
        assessment,
        signal,
      );
      setReview({ revision: record.revision, data });
    });
  }
  return (
    <div className="grid min-w-0 gap-4">
      <Card className="grid min-w-0 gap-4 p-5">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex min-w-0 items-center gap-3">
            <EntityAvatar name={name} seed={name.codePointAt(0)} />
            <div className="grid min-w-0 gap-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-lg font-semibold wrap-anywhere">{name}</h2>
                <Badge variant="secondary">
                  {t("status." + record.status)}
                </Badge>
              </div>
              <p className="text-sm wrap-anywhere text-muted-foreground">
                {[
                  record.department,
                  textOf(profile.job),
                  record.employee.actualDate ||
                    record.appointments.at(-1)?.arrivalDate ||
                    textOf(profile.plannedDate),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {api.busy && (
              <LoaderCircle
                className="animate-spin"
                aria-label={t("working")}
              />
            )}
            {record.stage === "draft" && (
              <>
                <Button
                  type="button"
                  variant="outline"
                  disabled={dirty || !!api.busy}
                  onClick={() => void api.emit("reload")}
                >
                  <RefreshCw />
                  {t("supplement.refresh")}
                </Button>
                {api.can(
                  "issueSupplement",
                  "hr.onboarding.issueSupplement",
                ) && (
                  <ReissueCode
                    api={api}
                    record={record}
                    disabled={dirty || !!api.busy}
                  />
                )}
              </>
            )}
            {dirty && (
              <Button
                type="button"
                variant="outline"
                disabled={!!api.busy}
                onClick={reset}
              >
                <Undo2 />
                {t("discard")}
              </Button>
            )}
            {editable &&
              ["draft", "preview"].includes(record.stage) &&
              tab !== "documents" &&
              api.can("upload", "hr.document.upload") && (
                <Button
                  type="button"
                  variant="outline"
                  disabled={disabled}
                  onClick={() => setTab("documents")}
                >
                  <ScanText />
                  {t("resumeEntry")}
                </Button>
              )}
            {canReview && (
              <Button
                type="button"
                variant="outline"
                disabled={disabled || dirty}
                onClick={summarize}
              >
                <Sparkles />
                {t("review")}
              </Button>
            )}
            {editable && (
              <Button
                type="button"
                disabled={
                  disabled ||
                  (!dirty && !["failed", "returned"].includes(record.status))
                }
                onClick={() => void save()}
              >
                <Save />
                {t("save")}
              </Button>
            )}
          </div>
        </div>
        {submitted && (
          <p
            role="status"
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            <Check size={15} />
            {t("supplement.submitted")}
            {api.busy === "review" && t("supplement.reviewing")}
            {!canReview && t("supplement.noAI")}
          </p>
        )}
        {saved && !dirty && (
          <p role="status" className="flex items-center gap-1 text-sm">
            <Check size={15} />
            {t("saved")}
          </p>
        )}
        {stale && <Alert variant="destructive">{t("stale")}</Alert>}
        {dirty && record.status === "ready" && <Alert>{t("reapprove")}</Alert>}
        {!!api.error && <ErrorBanner error={api.error} />}
        {record.stage !== "cancelled" && <Checks record={record} />}
        {advice && (
          <div className="grid gap-2 rounded-lg bg-muted/50 p-3 text-sm">
            <h3 className="font-medium">{t("ai.summary")}</h3>
            <p>{advice.summary}</p>
            <ul className="list-inside list-disc">
              {advice.reminders.map((v, i) => (
                <li key={i}>{v}</li>
              ))}
            </ul>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!!textOf(profile.note) || disabled}
                onClick={() => update({ ...profile, note: advice.summary })}
              >
                <Check />
                {t("ai.useSummary")}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setReview(undefined)}
              >
                {t("back")}
              </Button>
            </div>
          </div>
        )}
      </Card>
      <Card className="min-w-0 p-4 sm:p-5">
        <Tabs
          value={tab}
          onValueChange={(v) => setTab(String(v))}
          className="min-w-0 gap-5"
        >
          <div className="overflow-x-auto">
            <TabsList variant="line" aria-label={t("dossier")}>
              {sections.map(({ name, icon: Icon }) => (
                <TabsTrigger key={name} value={name}>
                  <Icon />
                  {t("tabs." + name)}
                </TabsTrigger>
              ))}
              <TabsTrigger value="documents">
                <FileText />
                {t("documents")}
              </TabsTrigger>
              <TabsTrigger value="handling">
                <ClipboardCheck />
                {t("handling")}
              </TabsTrigger>
              <TabsTrigger value="history">
                <History />
                {t("history")}
              </TabsTrigger>
            </TabsList>
          </div>
          {sections.map((section) => (
            <TabsContent
              key={section.name}
              value={section.name}
              className="grid min-w-0 gap-6"
            >
              {record.registration.groups
                .filter((g) => section.groups.includes(g.key))
                .map((group) => (
                  <RegistrationGroup
                    key={group.key}
                    group={group}
                    profile={profile}
                    record={record}
                    disabled={disabled}
                    api={api}
                    update={update}
                  />
                ))}
            </TabsContent>
          ))}
          <TabsContent value="documents">
            <Documents
              record={record}
              profile={profile}
              update={update}
              api={api}
              dirty={dirty}
              editable={editable}
            />
          </TabsContent>
          <TabsContent value="handling">
            <Handling record={record} api={api} dirty={dirty} />
          </TabsContent>
          <TabsContent value="history">
            <Timeline record={record} />
          </TabsContent>
        </Tabs>
      </Card>
    </div>
  );
}
