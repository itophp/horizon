import type { ReactNode } from "react";
import { BookOpen } from "lucide-react";
import type { RequirementDocument } from "../model";
import { DraftHistory, type DraftControls } from "./draft-history";
import { StoryDirectory } from "./story-directory";
import { useStudio } from "./i18n";
import "./studio.css";

type Props = DraftControls & {
  doc: RequirementDocument;
  readOnly: boolean;
  onChange: (next: RequirementDocument) => void;
  toolbar: ReactNode;
  selectedModule?: string;
  onSelect: (appId?: string) => void;
};

export function StoryManager({
  doc,
  readOnly,
  onChange,
  toolbar,
  selectedModule,
  onSelect,
  ...history
}: Props) {
  const t = useStudio();
  return (
    <div className="oa-studio">
      <div className="oa-top">
        <div className="oa-title">
          <BookOpen aria-hidden="true" />
          <h2>{t("stories")}</h2>
          <small>{t("count", { count: doc.stories.length })}</small>
        </div>
        <DraftHistory {...history} readOnly={readOnly} />
        {toolbar}
      </div>
      <StoryDirectory
        selectedModule={selectedModule}
        onSelect={onSelect}
        doc={doc}
        readOnly={readOnly}
        onChange={onChange}
      />
    </div>
  );
}
