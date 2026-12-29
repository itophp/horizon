import { Card } from "@/components/ui/card";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { useState, type ReactNode } from "react";
import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import {
  Check,
  ChevronDown,
  ChevronRight,
  Folder,
  FolderPlus,
  Pencil,
  Plus,
  Trash2,
  Workflow,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Modal } from "../controls";
import { nextCode, updateRow, moduleReferences } from "../state";
import type { RequirementDocument as Doc, Flow } from "../model";
import { useStudio } from "./i18n";

export type NavigationEdit = {
  kind: "apps" | "flows";
  remove?: boolean;
  id?: string;
  appId?: string;
};
type Props = {
  doc: Doc;
  flow?: Flow;
  readOnly: boolean;
  go: (id: string) => void;
  edit: (target: NavigationEdit) => void;
};
export function ModulePanel({
  onCreate,
  className,
  children,
}: {
  onCreate?: () => void;
  className?: string;
  children: ReactNode;
}) {
  const t = useStudio();
  return (
    <Card
      size="sm"
      variant="flush"
      render={<aside />}
      className={className ? `oa-modules ${className}` : "oa-modules"}
    >
      <header className="oa-bar">
        <Folder aria-hidden="true" />
        <strong>{t("module")}</strong>
        {onCreate && (
          <Button
            variant="ghost"
            size="sm"
            type="button"
            className="oa-action oa-end"
            title={t("newModule")}
            onClick={onCreate}
          >
            <FolderPlus />
          </Button>
        )}
      </header>
      {children}
    </Card>
  );
}

export function ModuleLine({
  name,
  open,
  current,
  count,
  onSelect,
  onEdit,
  onDelete,
  children,
}: {
  name: string;
  open?: boolean;
  current?: boolean;
  count?: number;
  onSelect: () => void;
  onEdit?: () => void;
  onDelete?: () => void;
  children?: ReactNode;
}) {
  const t = useStudio();
  return (
    <div className="oa-module-line">
      <Button
        variant="ghost"
        size="sm"
        className="oa-folder"
        type="button"
        onClick={onSelect}
        aria-expanded={open}
        aria-current={current}
        aria-description={
          count === undefined ? undefined : t("count", { count })
        }
      >
        {open !== undefined && (open ? <ChevronDown /> : <ChevronRight />)}
        <Folder />
        <span>{name}</span>
        {count !== undefined && <small aria-hidden="true">{count}</small>}
      </Button>
      {onEdit && (
        <Button
          variant="ghost"
          size="sm"
          type="button"
          className="oa-action oa-modify"
          title={t("editModule")}
          onClick={onEdit}
        >
          <Pencil />
        </Button>
      )}
      {onDelete && (
        <Button
          type="button"
          className="oa-action oa-modify hover:text-destructive"
          variant="ghost"
          size="sm"
          title={t("deleteModule", { name })}
          aria-label={t("deleteModule", { name })}
          onClick={onDelete}
        >
          <Trash2 />
        </Button>
      )}
      {children}
    </div>
  );
}

export function Modules({ doc, flow, readOnly, go, edit }: Props) {
  const t = useStudio();
  const [collapsed, collapse] = useState<Record<string, boolean>>({});
  const apps = doc.flows.some((f) => !f.appId)
    ? [...doc.apps, { id: "", name: t("unassigned") }]
    : doc.apps;
  return (
    <ModulePanel onCreate={readOnly ? undefined : () => edit({ kind: "apps" })}>
      {!readOnly && (
        <Button
          size="sm"
          variant="outline"
          type="button"
          className="oa-new-flow"
          onClick={() =>
            edit(
              doc.apps.length
                ? { kind: "flows", appId: flow?.appId ?? doc.apps[0].id }
                : { kind: "apps" },
            )
          }
        >
          <Plus />
          {t(doc.apps.length ? "createFlow" : "newModule")}
        </Button>
      )}
      <nav>
        {apps.map((a) => {
          const open = !(collapsed[a.id] ?? false);
          return (
            <div key={a.id}>
              <ModuleLine
                name={a.name}
                onDelete={
                  !readOnly && a.id
                    ? () => edit({ kind: "apps", id: a.id, remove: true })
                    : undefined
                }
                open={open}
                onSelect={() => collapse({ ...collapsed, [a.id]: open })}
                onEdit={
                  !readOnly && a.id
                    ? () => edit({ kind: "apps", id: a.id })
                    : undefined
                }
              >
                {!readOnly && a.id && (
                  <Button
                    variant="ghost"
                    size="sm"
                    type="button"
                    className="oa-action"
                    title={t("inModule", { name: a.name })}
                    onClick={() => {
                      collapse({ ...collapsed, [a.id]: false });
                      edit({ kind: "flows", appId: a.id });
                    }}
                  >
                    <Plus />
                  </Button>
                )}
              </ModuleLine>
              {open &&
                doc.flows
                  .filter((f) => (f.appId ?? "") === a.id)
                  .map((f) => (
                    <Button
                      variant="ghost"
                      size="sm"
                      type="button"
                      key={f.id}
                      className="oa-flow-link tree-child"
                      aria-current={flow?.id === f.id}
                      onClick={() => go(f.id)}
                    >
                      <Workflow />
                      <span>{f.name}</span>
                      {f.developmentStatus && (
                        <small className="ml-auto shrink-0">
                          {t(f.developmentStatus)}
                        </small>
                      )}
                    </Button>
                  ))}
            </div>
          );
        })}
      </nav>
    </ModulePanel>
  );
}
export function NavigationDialog({
  doc,
  edit,
  close,
  apply,
}: {
  doc: Doc;
  edit: NavigationEdit;
  close: () => void;
  apply: (doc: Doc, flowId?: string) => void;
}) {
  const t = useStudio();
  const app = edit.kind === "apps";
  const { t: tr } = useTranslation("projects");
  const record = doc[edit.kind].find((r) => r.id === edit.id);
  const flow = doc.flows.find((f) => f.id === edit.id);
  const {
    register,
    handleSubmit,
    formState: { errors },
  } = useForm({
    defaultValues: {
      name: record?.name ?? "",
      appId: edit.appId ?? flow?.appId ?? doc.apps[0]?.id,
    },
  });
  if (app && edit.remove && record) {
    const groups = moduleReferences(doc, record.id);
    return (
      <Modal title={t("deleteModule", { name: record.name })} close={close}>
        <div className="oa-form">
          {groups.length ? (
            <>
              <p>{t("moduleInUse")}</p>
              <ul className="max-h-64 overflow-auto break-words">
                {groups.map(({ kind, rows }) => (
                  <li key={kind}>
                    <strong>
                      {t("moduleRefCount", {
                        kind: tr("req." + kind),
                        count: rows.length,
                      })}
                    </strong>{" "}
                    {rows.map((r) => r.name).join(tr("req.moduleSeparator"))}
                  </li>
                ))}
              </ul>
            </>
          ) : (
            <p>{t("confirmModuleDelete")}</p>
          )}
          <footer>
            <Button variant="outline" type="button" onClick={close}>
              {t(groups.length ? "close" : "cancel")}
            </Button>
            {!groups.length && (
              <Button
                variant="destructive"
                type="button"
                onClick={() =>
                  apply({
                    ...doc,
                    apps: doc.apps.filter((a) => a.id !== record.id),
                  })
                }
              >
                {t("deleteModuleAction")}
              </Button>
            )}
          </footer>
        </div>
      </Modal>
    );
  }
  return (
    <Modal
      title={t(
        app
          ? record
            ? "editModule"
            : "newModule"
          : record
            ? "editFlow"
            : "createFlow",
      )}
      close={close}
    >
      <form
        className="oa-form"
        onSubmit={handleSubmit((v) => {
          const name = v.name.trim();
          const id = record?.id ?? nextCode(doc, edit.kind);
          if (app) {
            apply(
              updateRow(doc, "apps", {
                group: "",
                version: "1.0",
                ...doc.apps.find((a) => a.id === id),
                id,
                name,
              }),
            );
          } else {
            apply(
              updateRow(doc, "flows", {
                version: "1.0",
                featureIds: [],
                storyIds: [],
                pageIds: [],
                objectIds: [],
                ...flow,
                id,
                name,
                appId: v.appId,
              }),
              id,
            );
          }
        })}
      >
        {!app && (
          <label>
            {t("module")}
            <NativeSelect required {...register("appId")}>
              {doc.apps.map((a) => (
                <NativeSelectOption key={a.id} value={a.id}>
                  {a.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
        )}
        <label>
          {t(app ? "moduleName" : "flowName")}
          <Input
            autoFocus
            {...register("name", {
              validate: (name) =>
                !name.trim()
                  ? t("required")
                  : app &&
                      doc.apps.some(
                        (a) => a.id !== edit.id && a.name === name.trim(),
                      )
                    ? t("duplicate")
                    : true,
            })}
          />
        </label>
        {errors.name && <p role="alert">{errors.name.message}</p>}
        <footer>
          <Button variant="outline" type="button" onClick={close}>
            {t("cancel")}
          </Button>
          <Button type="submit">
            <Check />
            {t(record ? "confirm" : "create")}
          </Button>
        </footer>
      </form>
    </Modal>
  );
}
