import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import {
  Check,
  Clock3,
  FileBadge,
  FileSearch,
  LogOut,
  PencilLine,
  RefreshCw,
  UserRound,
} from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  type AdminColumn,
  DataTable,
  EditorDialog,
  Loading,
  RowActions,
  ShortDate,
} from "@/features/identity/shared";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";
import {
  type LinkedEmployee,
  type RequestKind,
  type ServiceRequest,
  selfService,
} from "./self-service-contract";
import { RequestEditor } from "./self-service-forms";
import {
  ProfileDetails,
  RequestDetails,
  RequestStatus,
} from "./self-service-details";

export { ServiceDesk } from "./self-service-desk";

function MyRequests({
  items,
  readOnly,
}: {
  items: ServiceRequest[];
  readOnly: boolean;
}) {
  const { t } = useTranslation("hr");
  const [id, setId] = useState<string>();
  const current = items.find((item) => item.id === id);
  const columns = useMemo<AdminColumn<ServiceRequest>[]>(
    () => [
      {
        id: "kind",
        header: t("selfService.type"),
        cell: (item) => t("selfService.kind." + item.kind),
      },
      {
        id: "status",
        header: t("selfService.progress"),
        cell: (item) => <RequestStatus item={item} />,
      },
      {
        id: "createdAt",
        header: t("selfService.createdAt"),
        cell: (item) => <ShortDate value={item.createdAt} />,
      },
      {
        id: "actions",
        className: "actions-column",
        header: t("admin:fields.actions"),
        cell: (item) => (
          <RowActions
            actions={[
              {
                label: t("selfService.detail"),
                icon: <FileSearch />,
                onClick: () => setId(item.id),
              },
            ]}
          />
        ),
      },
    ],
    [t],
  );
  return (
    <>
      <DataTable
        rows={items}
        columns={columns}
        onRowClick={(item) => setId(item.id)}
        emptyMessage={t("selfService.empty")}
      />
      {current && (
        <EditorDialog
          open
          wide={current.kind === "profile"}
          title={t("selfService.kind." + current.kind)}
          description={t("selfService.detail")}
          onOpenChange={(open) => {
            if (!open) setId(undefined);
          }}
        >
          <RequestDetails item={current} canDownload={!readOnly} />
        </EditorDialog>
      )}
    </>
  );
}

function Requests({
  data,
  runtime,
}: {
  data: LinkedEmployee;
  runtime: RuntimeProps;
}) {
  const { t } = useTranslation("hr");
  const api = useHR(runtime);
  const [params, setParams] = useSearchParams();
  const [draft, setDraft] = useState<{
    original: Pick<LinkedEmployee, "employee" | "profile">;
    kind: RequestKind;
  }>();
  const [saved, setSaved] = useState(false);
  const canRequest =
    !runtime.readOnly &&
    runtime.events?.includes("request") &&
    data.employee.status !== "departed";
  const section = params.get("section") === "requests" ? "requests" : "contact";
  function select(next: string) {
    setParams(
      (prev) => {
        const params = new URLSearchParams(prev);
        params.set("section", next);
        return params;
      },
      { replace: true },
    );
  }
  function open(kind: RequestKind) {
    setSaved(false);
    api.clear();
    setDraft({
      original: { employee: data.employee, profile: data.profile },
      kind,
    });
  }
  return (
    <Card className="grid min-w-0 gap-4 p-4 sm:p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="font-semibold">{t("selfService.myService")}</h2>
        <div className="flex flex-wrap gap-2">
          {canRequest && (
            <>
              <Button
                type="button"
                disabled={!!api.busy}
                onClick={() => open("profile")}
              >
                <PencilLine />
                {t("selfService.kind.profile")}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={!!api.busy}
                onClick={() => open("certificate")}
              >
                <FileBadge />
                {t("selfService.kind.certificate")}
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={!!api.busy}
                onClick={() => open("departure")}
              >
                <LogOut />
                {t("selfService.kind.departure")}
              </Button>
            </>
          )}
          {!runtime.readOnly && runtime.events?.includes("reload") && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              aria-label={t("refresh")}
              disabled={!!api.busy || runtime.dataRefreshing}
              onClick={() => api.emit("reload")}
            >
              <RefreshCw
                className={runtime.dataRefreshing ? "animate-spin" : ""}
              />
            </Button>
          )}
        </div>
      </div>
      {saved && (
        <p role="status" className="flex items-center gap-2 text-sm">
          <Check size={16} />
          {t("selfService.submitted")}
        </p>
      )}
      <Tabs
        value={section}
        onValueChange={(value) => select(String(value))}
        className="min-w-0 gap-4"
      >
        <div className="overflow-x-auto">
          <TabsList variant="line" aria-label={t("selfService.myService")}>
            <TabsTrigger value="contact">
              <UserRound />
              {t("selfService.contact")}
            </TabsTrigger>
            <TabsTrigger value="requests">
              <Clock3 />
              {t("selfService.myRequests")}
            </TabsTrigger>
          </TabsList>
        </div>
        <TabsContent value="contact" className="min-w-0">
          <ProfileDetails data={data.profile} />
        </TabsContent>
        <TabsContent value="requests" className="min-w-0">
          <MyRequests items={data.items} readOnly={runtime.readOnly} />
        </TabsContent>
      </Tabs>
      {draft && canRequest && (
        <RequestEditor
          api={api}
          kind={draft.kind}
          original={draft.original}
          stale={draft.original.employee.revision !== data.employee.revision}
          close={() => setDraft(undefined)}
          saved={() => {
            setDraft(undefined);
            select("requests");
            setSaved(true);
          }}
        />
      )}
    </Card>
  );
}

export function SelfService(props: RuntimeProps) {
  const scope = useScopeKey();
  const { t } = useTranslation("hr");
  const parsed = useMemo(() => selfService.safeParse(props.data), [props.data]);
  if (!props.data) return <Loading />;
  if (!parsed.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  if (!parsed.data.linked) return <Alert>{t("selfService.unlinked")}</Alert>;
  return (
    <Requests
      key={scope + parsed.data.employee.id}
      data={parsed.data}
      runtime={props}
    />
  );
}
