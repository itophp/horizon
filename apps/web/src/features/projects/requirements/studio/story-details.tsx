import { useTranslation } from "react-i18next";
import { MarkdownDisplay } from "@/features/application-runtime/markdown";
import type { Story } from "../model";
import { StoryValue } from "./story-cells";

export function StoryDetails({
  story,
  readOnly,
  onCommit,
}: {
  story: Story;
  readOnly: boolean;
  onCommit: (story: Story) => void;
}) {
  const { t: tr } = useTranslation("projects");
  const fields = { source: tr("req.source"), acceptance: tr("req.acceptance") };
  return (
    <>
      {story.description && <MarkdownDisplay value={story.description} />}
      <div className="oa-story-properties">
        {(["source", "acceptance"] as const).map((field) => (
          <div key={field}>
            <strong>{fields[field]}</strong>
            <StoryValue
              field={field}
              label={fields[field]}
              story={story}
              readOnly={readOnly}
              onCommit={onCommit}
            />
          </div>
        ))}
      </div>
    </>
  );
}
