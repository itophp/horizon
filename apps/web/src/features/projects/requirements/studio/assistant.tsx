import { Checkbox } from "@/components/ui/checkbox";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { useState } from "react";
import { ListPlus, Sparkles } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Modal } from "../controls";
import type { RequirementDocument as Doc, Flow, Step } from "../model";
import { addArchitectureRows } from "./architecture-actions";
import { appendNodes } from "./operations";
import { propose, type DraftKind, type Suggestion } from "./suggest";
import { useStudio } from "./i18n";

export function Assistant({
  doc,
  flow,
  step,
  close,
  apply,
}: {
  doc: Doc;
  flow: Flow;
  step?: Step;
  close: () => void;
  apply: (doc: Doc, id?: string) => void;
}) {
  const t = useStudio();
  const [kind, setKind] = useState<DraftKind>("steps");
  const entities = doc.objects.filter((o) => flow.objectIds?.includes(o.id));
  const [objectId, choose] = useState(step?.objectIds?.[0] ?? entities[0]?.id);
  const [text, setText] = useState(flow.name);
  const [draft, setDraft] = useState<(Suggestion & { checked: boolean })[]>();
  const rows = draft?.filter((r) => r.checked);
  const ctx = {
    flow: flow.name,
    module: doc.apps.find((a) => a.id === flow.appId)?.name ?? "",
    node: step?.name ?? "",
    story: doc.stories.find((s) => step?.storyIds.includes(s.id))?.name ?? "",
    object: entities.find((o) => o.id === objectId)?.name ?? "",
  };
  const options = {
    steps: "flow",
    pages: "aiPages",
    objects: "aiObjects",
    fields: "aiFields",
  } as const;
  return (
    <Modal title={t("localAI")} close={close}>
      <div className="oa-form">
        <div className="req-strip">
          {(Object.keys(options) as DraftKind[]).map((k) => (
            <Button
              key={k}
              type="button"
              size="sm"
              disabled={k === "fields" && !entities.length}
              variant={k === kind ? "default" : "outline"}
              onClick={() => {
                setKind(k);
                setDraft(undefined);
                setText(
                  k === "fields"
                    ? ctx.object
                    : k === "pages"
                      ? [
                          flow.name,
                          ...doc.steps
                            .filter((s) => s.flowId === flow.id)
                            .map((s) => s.name),
                        ].join(" / ")
                      : flow.name,
                );
              }}
            >
              {t(options[k])}
            </Button>
          ))}
        </div>
        {kind === "fields" && (
          <label>
            {t("aiObject")}
            <NativeSelect
              value={objectId}
              onChange={(e) => {
                choose(e.target.value);
                setText(e.target.selectedOptions[0].text);
                setDraft(undefined);
              }}
            >
              {entities.map((o) => (
                <NativeSelectOption key={o.id} value={o.id}>
                  {o.name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </label>
        )}
        <label>
          {t("input")}
          <Textarea
            rows={4}
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              setDraft(undefined);
            }}
          />
        </label>
        <small>{t("localOnly")}</small>
        <div>
          <Button
            type="button"
            variant="outline"
            onClick={() =>
              setDraft(
                propose(kind, text, ctx).map((r) => ({ ...r, checked: true })),
              )
            }
          >
            <Sparkles />
            {t("generate")}
          </Button>
        </div>
        {draft?.length === 0 && <p role="status">{t("noDraft")}</p>}
        {draft?.map((row, i) => {
          const patch = (p: Partial<typeof row>) =>
            setDraft(draft.map((r) => (r === row ? { ...r, ...p } : r)));
          return (
            <div className="oa-proposal" key={i}>
              <Checkbox
                aria-label={t("pick")}
                checked={row.checked}
                onCheckedChange={(checked) => patch({ checked })}
              />
              <Input
                aria-label={t("suggestedName")}
                value={row.name}
                onChange={(e) => patch({ name: e.target.value })}
              />
              <Textarea
                rows={2}
                aria-label={t("suggestedText")}
                value={row.description}
                onChange={(e) => patch({ description: e.target.value })}
              />
            </div>
          );
        })}
        <footer>
          <Button type="button" variant="outline" onClick={close}>
            {t("cancel")}
          </Button>
          <Button
            type="button"
            disabled={!rows?.length || rows.some((r) => !r.name.trim())}
            onClick={() => {
              if (!rows?.length) return;
              const selected = rows.map((r) => ({
                name: r.name.trim(),
                description: r.description.trim(),
              }));
              if (kind === "steps") {
                const next = appendNodes(doc, flow, selected);
                apply(next.doc, next.id);
              } else
                apply(addArchitectureRows(doc, flow, kind, selected, objectId));
            }}
          >
            <ListPlus />
            {t("proposal")}
          </Button>
        </footer>
      </div>
    </Modal>
  );
}
