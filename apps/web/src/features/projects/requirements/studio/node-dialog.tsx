import { useState } from "react";
import { useForm } from "react-hook-form";
import { Check, ChevronDown, Plus, Trash2, X } from "lucide-react";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Modal } from "../controls";
import type { Step, Flow, RequirementDocument as Doc } from "../model";
import { updateRow } from "../state";
import { useStudio } from "./i18n";
import { edge, insertNode, removal, type SiblingSide } from "./operations";

export type Action = {
  type: "add" | "insert" | "edit" | "delete";
  step: Step;
  edgeId?: string;
  side?: SiblingSide;
};
type Props = {
  doc: Doc;
  flow: Flow;
  action: Action;
  close: () => void;
  apply: (doc: Doc, id: string) => void;
};

function targetNames(doc: Doc, flow: Flow) {
  const flows = new Map(doc.flows.map((f) => [f.id, f.name]));
  return new Map(
    doc.steps.map((s) => [
      s.id,
      s.flowId === flow.id ? s.name : [flows.get(s.flowId), s.name].join(" / "),
    ]),
  );
}

function Cancel({ close }: Pick<Props, "close">) {
  const t = useStudio();
  return (
    <Button variant="outline" type="button" onClick={close}>
      <X />
      {t("cancel")}
    </Button>
  );
}

function DeleteNode({ doc, flow, action: { step }, close, apply }: Props) {
  const t = useStudio();
  const [join, setJoin] = useState("");
  const targets = targetNames(doc, flow);
  const { inbound, choices, remove } = removal(doc, step);
  const choose = inbound.length > 0 && choices.length > 0;
  return (
    <Modal title={t("deleteStep")} close={close}>
      <form
        className="oa-form"
        onSubmit={(e) => {
          e.preventDefault();
          apply(remove(choices.find((b) => "edge:" + b.id === join)), "");
        }}
      >
        <p>{t("deletePrompt", { name: step.name })}</p>
        {!!inbound.length && (
          <p>
            <strong>{t("incoming")}</strong>{" "}
            {inbound.map((s) => targets.get(s.id)).join(" / ")}
          </p>
        )}
        {choose && (
          <label>
            {t("join")}
            <ChoiceSelect
              required
              aria-label={t("join")}
              className="w-full"
              value={join || null}
              placeholder={t("target")}
              onChange={setJoin}
              options={[
                ...choices.map((b) => ({
                  value: "edge:" + b.id,
                  label: [targets.get(b.to), b.condition]
                    .filter(Boolean)
                    .join(" · "),
                })),
                { value: "disconnect", label: t("disconnect") },
              ]}
            />
          </label>
        )}
        <footer>
          <Cancel close={close} />
          <Button
            type="submit"
            variant="destructive"
            disabled={choose && !join}
          >
            <Trash2 />
            {t("deleteStep")}
          </Button>
        </footer>
      </form>
    </Modal>
  );
}

type Links = Pick<Step, "storyIds" | "objectIds">;
function RelatedItems({
  doc,
  flow,
  links,
  change,
}: Pick<Props, "doc" | "flow"> & {
  links: Links;
  change: (links: Links) => void;
}) {
  const t = useStudio();
  return (
    <Collapsible>
      <CollapsibleTrigger
        render={<Button variant="ghost" type="button" size="sm" />}
      >
        <ChevronDown />
        {t("involves")}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="oa-pair">
          {(["storyIds", "objectIds"] as const).map((key) => {
            const selected = links[key] ?? [];
            const items = key === "storyIds" ? doc.stories : doc.objects;
            return (
              <div key={key}>
                <strong>
                  {t(key === "storyIds" ? "stories" : "aiObjects")}
                </strong>
                {items
                  .filter((item) => flow[key]?.includes(item.id))
                  .map((item) => (
                    <label className="oa-check" key={item.id}>
                      <Checkbox
                        aria-label={item.name}
                        checked={selected.includes(item.id)}
                        onCheckedChange={(checked) =>
                          change({
                            ...links,
                            [key]: checked
                              ? [...selected, item.id]
                              : selected.filter((id) => id !== item.id),
                          })
                        }
                      />
                      {item.name}
                      {"role" in item && typeof item.role === "string" && (
                        <small>{item.role}</small>
                      )}
                    </label>
                  ))}
              </div>
            );
          })}
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}

function Branches({
  doc,
  targets,
  branches,
  edgeId,
  change,
}: Pick<Props, "doc"> & {
  targets: Map<string, string>;
  branches: Step["edges"];
  edgeId?: string;
  change: (branches: Step["edges"]) => void;
}) {
  const t = useStudio();
  const options = doc.steps.map((s) => ({
    value: s.id,
    label: targets.get(s.id),
  }));
  return (
    <>
      <div className="oa-pair">
        <strong>{t("next")}</strong>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => change([...branches, edge("")])}
        >
          <Plus />
          {t("addBranch")}
        </Button>
      </div>
      {branches.map((b) => (
        <div key={b.id} className="oa-route">
          <Input
            autoFocus={b.id === edgeId}
            aria-label={t("condition")}
            placeholder={t("condition")}
            value={b.condition}
            onChange={(e) =>
              change(
                branches.map((x) =>
                  x.id === b.id ? { ...x, condition: e.target.value } : x,
                ),
              )
            }
          />
          <ChoiceSelect
            aria-label={t("target")}
            required
            className="w-full min-w-0"
            placeholder={t("target")}
            value={b.to || null}
            onChange={(to) =>
              change(branches.map((x) => (x.id === b.id ? { ...x, to } : x)))
            }
            options={options}
          />
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t("removeEdge")}
            onClick={() => change(branches.filter((x) => x.id !== b.id))}
          >
            <Trash2 />
          </Button>
        </div>
      ))}
    </>
  );
}

export function NodeDialog(props: Props) {
  return props.action.type === "delete" ? (
    <DeleteNode {...props} />
  ) : (
    <NodeForm {...props} />
  );
}

function NodeForm({
  doc,
  flow,
  action: { step, type, edgeId, side },
  close,
  apply,
}: Props) {
  const t = useStudio();
  const editing = type === "edit";
  const [branches, setBranches] = useState(step.edges);
  const [appId, setAppId] = useState(editing ? step.appId : flow.appId);
  const [links, setLinks] = useState<Links>({
    storyIds: step.storyIds,
    objectIds: step.objectIds,
  });
  const [pageIds, setPageIds] = useState(step.pageIds);
  const pages = doc.pages.filter(
    (p) => flow.pageIds?.includes(p.id) && p.kind !== "button",
  );
  const targets = targetNames(doc, flow);
  const upstream = doc.steps.filter(
    (s) =>
      !edgeId &&
      s.id !== step.id &&
      s.flowId === flow.id &&
      s.edges.some((b) => b.to === step.id),
  );
  const canAddRoot = !!side && !upstream.length;
  const [route, setRoute] = useState(() => {
    if (edgeId) return "edge:" + edgeId;
    if (side) return canAddRoot ? "root" : "parallel:" + upstream[0].id;
    return step.edges.length === 1 ? "edge:" + step.edges[0].id : "";
  });
  const {
    register,
    handleSubmit,
    formState: { errors, dirtyFields },
  } = useForm({
    defaultValues: {
      name: editing ? step.name : "",
      description: editing ? (step.description ?? "") : "",
      role: editing ? step.role : "",
      condition: "",
    },
  });
  const title = t(
    editing ? "editStep" : type === "insert" ? "insertStep" : "addStep",
  );

  return (
    <Modal title={title} close={close}>
      <form
        className="oa-form"
        onSubmit={handleSubmit((v) => {
          const row = {
            name: v.name.trim(),
            role: v.role.trim(),
            description: v.description,
            appId,
          };
          if (!editing) {
            const next = insertNode(
              doc,
              flow,
              row,
              step,
              route,
              v.condition.trim(),
              side,
            );
            apply(next.doc, next.id);
            return;
          }
          // Only drop legacy field links for entities the user explicitly removed.
          const removed =
            step.objectIds?.filter((id) => !links.objectIds?.includes(id)) ??
            [];
          const fieldIds = removed.length
            ? step.fieldIds.filter(
                (id) =>
                  !doc.fields.some(
                    (f) => f.id === id && removed.includes(f.objectId),
                  ),
              )
            : step.fieldIds;
          apply(
            updateRow(doc, "steps", {
              ...step,
              ...links,
              appId: appId!,
              name: dirtyFields.name ? row.name : step.name,
              role: dirtyFields.role ? row.role : step.role,
              description: dirtyFields.description
                ? row.description
                : step.description,
              fieldIds,
              pageIds,
              edges: branches,
            }),
            step.id,
          );
        })}
      >
        <label>
          {t("step")}
          <Input
            autoFocus={!editing || !edgeId}
            {...register("name", { validate: (v) => !!v.trim() })}
          />
        </label>
        {errors.name && <div role="alert">{t("required")}</div>}
        <label>
          {t("description")}
          <Textarea rows={5} {...register("description")} />
        </label>
        <div className="oa-pair">
          <label>
            {t("role")}
            <Input {...register("role")} />
          </label>
          <label>
            {t("app")}
            <ChoiceSelect
              aria-label={t("app")}
              required
              className="w-full"
              value={appId ?? null}
              onChange={setAppId}
              options={doc.apps.map((a) => ({ value: a.id, label: a.name }))}
            />
          </label>
        </div>
        {!editing ? (
          <>
            {(canAddRoot || !!(step.edges.length + upstream.length)) && (
              <label>
                {t("position")}
                <ChoiceSelect
                  aria-label={t("position")}
                  className="w-full"
                  value={route}
                  onChange={setRoute}
                  options={[
                    ...(canAddRoot
                      ? [{ value: "root", label: t("parallelRoot") }]
                      : []),
                    { value: "", label: t("successor", { name: step.name }) },
                    ...step.edges.map((b) => ({
                      value: "edge:" + b.id,
                      label: [
                        t("before", { name: targets.get(b.to)! }),
                        b.condition,
                      ]
                        .filter(Boolean)
                        .join(" · "),
                    })),
                    ...upstream.map((s) => ({
                      value: "parallel:" + s.id,
                      label: t("parallel", { name: s.name }),
                    })),
                  ]}
                />
              </label>
            )}
            {route !== "root" && !route.startsWith("edge:") && (
              <label>
                {t("condition")}
                <Input {...register("condition")} />
              </label>
            )}
          </>
        ) : (
          <>
            <label>
              {t("stepPage")}
              <ChoiceSelect
                aria-label={t("stepPage")}
                className="w-full"
                value={
                  pageIds.length > 1
                    ? "keep"
                    : pageIds.length
                      ? "page:" + pageIds[0]
                      : ""
                }
                placeholder={doc.pages.find((p) => p.id === pageIds[0])?.name}
                onChange={(value) =>
                  setPageIds(
                    value === "keep"
                      ? step.pageIds
                      : value
                        ? [value.slice(5)]
                        : [],
                  )
                }
                options={[
                  { value: "", label: t("noPage") },
                  ...(step.pageIds.length > 1
                    ? [{ value: "keep", label: t("keepPages") }]
                    : []),
                  ...pages.map((p) => ({
                    value: "page:" + p.id,
                    label: p.name,
                  })),
                ]}
              />
            </label>
            <Branches
              doc={doc}
              targets={targets}
              branches={branches}
              edgeId={edgeId}
              change={setBranches}
            />
            <RelatedItems
              doc={doc}
              flow={flow}
              links={links}
              change={setLinks}
            />
          </>
        )}
        <footer>
          <Cancel close={close} />
          <Button
            type="submit"
            disabled={!appId || (editing && branches.some((b) => !b.to))}
          >
            <Check />
            {editing ? t("confirm") : title}
          </Button>
        </footer>
      </form>
    </Modal>
  );
}
