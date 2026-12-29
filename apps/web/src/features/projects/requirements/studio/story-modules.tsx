import { useMemo, useState } from "react";
import type { RequirementDocument } from "../model";
import { useStudio } from "./i18n";
import {
  ModuleLine,
  ModulePanel,
  NavigationDialog,
  type NavigationEdit,
} from "./navigation";
import "./story-modules.css";

type Props = {
  doc: RequirementDocument;
  readOnly: boolean;
  appId?: string;
  onSelect: (id?: string) => void;
  onChange: (next: RequirementDocument) => void;
};

export function StoryModules({
  doc,
  readOnly,
  appId,
  onSelect,
  onChange,
}: Props) {
  const t = useStudio();
  const [edit, setEdit] = useState<NavigationEdit>();
  const counts = useMemo(() => {
    const result = new Map<string, number>();
    for (const story of doc.stories) {
      const id = story.appId ?? "";
      result.set(id, (result.get(id) ?? 0) + 1);
    }
    return result;
  }, [doc.stories]);
  return (
    <ModulePanel
      className="oa-story-modules"
      onCreate={readOnly ? undefined : () => setEdit({ kind: "apps" })}
    >
      <nav aria-label={t("module")}>
        <ModuleLine
          name={t("storyAll")}
          count={doc.stories.length}
          current={appId === undefined}
          onSelect={() => onSelect(undefined)}
        />
        <ModuleLine
          name={t("storyUnassigned")}
          count={counts.get("") ?? 0}
          current={appId === ""}
          onSelect={() => onSelect("")}
        />
        {doc.apps.map(({ id, name }) => (
          <ModuleLine
            key={id}
            name={name}
            count={counts.get(id) ?? 0}
            current={appId === id}
            onSelect={() => onSelect(id)}
            onEdit={readOnly ? undefined : () => setEdit({ kind: "apps", id })}
            onDelete={
              readOnly
                ? undefined
                : () => setEdit({ kind: "apps", id, remove: true })
            }
          />
        ))}
      </nav>
      {!readOnly && edit && (
        <NavigationDialog
          doc={doc}
          edit={edit}
          close={() => setEdit(undefined)}
          apply={(next) => {
            setEdit(undefined);
            onChange(next);
            if (!edit.id) onSelect(next.apps.at(-1)?.id);
            else if (edit.remove && edit.id === appId) onSelect(undefined);
          }}
        />
      )}
    </ModulePanel>
  );
}
