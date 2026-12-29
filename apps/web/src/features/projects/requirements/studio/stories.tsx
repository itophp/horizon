import { Card } from "@/components/ui/card";
import {
  Table,
  TableHead,
  TableHeader,
  TableBody,
  TableCell,
  TableRow,
} from "@/components/ui/table";
import { Input } from "@/components/ui/input";
import { StoryPicker } from "./story-picker";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { BookOpen, Link2, Plus, Workflow } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Modal } from "../controls";
import type { RequirementDocument as Doc, Flow, Story } from "../model";
import { updateRow } from "../state";
import { linkStory } from "./operations";
import { useStudio } from "./i18n";

type Props = {
  doc: Doc;
  flow?: Flow;
  readOnly: boolean;
  openStory: (id: string) => void;
  newStory?: () => void;
  onChange: (doc: Doc) => void;
};
function Role({
  story,
  doc,
  onChange,
  readOnly,
}: Pick<Props, "doc" | "onChange" | "readOnly"> & { story: Story }) {
  const t = useStudio();
  const input = useRef<HTMLInputElement>(null);
  const [editing, setEditing] = useState(false);
  const label = t("roleOf", { name: story.name });
  if (readOnly) return <span>{story.role || "—"}</span>;
  if (!editing)
    return (
      <Button
        variant="ghost"
        size="sm"
        className="oa-role"
        type="button"
        aria-label={label}
        onClick={() => setEditing(true)}
      >
        {story.role || "—"}
      </Button>
    );
  return (
    <Input
      autoFocus
      ref={input}
      aria-label={label}
      onFocus={(e) => e.target.select()}
      defaultValue={story.role}
      onKeyDown={(e) => {
        if (e.nativeEvent.isComposing) return;
        if (e.key === "Escape" || e.key === "Enter") {
          e.stopPropagation();
          e.preventDefault();
          if (e.key === "Escape") e.currentTarget.value = story.role ?? "";
          e.currentTarget.blur();
        }
      }}
      onBlur={(e) => {
        const role = e.target.value.trim();
        if (role !== (story.role ?? ""))
          onChange(updateRow(doc, "stories", { ...story, role }));
        setEditing(false);
      }}
    />
  );
}
export function FlowStories(
  props: Props & { flow: Flow; stepStories: string[] },
) {
  const { doc, flow, onChange, readOnly, openStory, newStory, stepStories } =
    props;
  const [picking, pick] = useState(false);
  const t = useStudio();
  const ids = new Set(flow.storyIds);
  const stories = doc.stories.filter((s) => ids.has(s.id));
  return (
    <Card size="sm" variant="flush" render={<section />} className="oa-stories">
      <header className="oa-bar">
        <BookOpen aria-hidden="true" />
        <strong>{t("stories")}</strong>
        <small>{t("count", { count: stories.length })}</small>
        {!readOnly && (
          <Button
            variant="ghost"
            size="sm"
            type="button"
            className="oa-action oa-end"
            onClick={() => pick(true)}
          >
            <Link2 />
            {t("link")}
          </Button>
        )}
      </header>
      {picking && !readOnly && (
        <StoryPicker
          key={flow.id}
          doc={doc}
          flow={flow}
          onChange={onChange}
          newStory={newStory}
          close={() => pick(false)}
        />
      )}
      <div className="oa-story-scroll">
        {stories.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("storyName")}</TableHead>
                <TableHead>{t("role")}</TableHead>
                <TableHead>{t("developmentStatus")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {stories.map((s) => (
                <TableRow key={s.id} data-related={stepStories.includes(s.id)}>
                  <TableCell>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="oa-story-name"
                      type="button"
                      onClick={() => openStory(s.id)}
                    >
                      {s.name}
                    </Button>
                  </TableCell>
                  <TableCell>
                    <Role {...props} story={s} />
                  </TableCell>
                  <TableCell>
                    {t(s.developmentStatus ?? "unsetStatus")}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <small>{t("noStory")}</small>
        )}
      </div>
    </Card>
  );
}
export function StoryCoverage(
  props: Props & {
    close: () => void;
    go: (flow: Flow, storyId: string) => void;
  },
) {
  const { doc, flow, onChange, openStory, readOnly, newStory, close, go } =
    props;
  const [filter, setFilter] = useState<"all" | "linked" | "unlinked">("all");
  const [search, setSearch] = useState("");
  const t = useStudio();
  const { t: tr } = useTranslation();
  const linked = doc.stories.map((story) => ({
    story,
    flows: doc.flows.filter((f) => f.storyIds?.includes(story.id)),
  }));
  const counts = {
    all: linked.length,
    linked: linked.filter((r) => r.flows.length).length,
    unlinked: linked.filter((r) => !r.flows.length).length,
  };
  const rows = linked.filter(
    ({ story, flows }) =>
      (filter === "all" || !!flows.length === (filter === "linked")) &&
      [story.name, story.role]
        .join(" ")
        .toLowerCase()
        .includes(search.trim().toLowerCase()),
  );
  return (
    <Modal title={t("stories")} close={close}>
      <div className="oa-directory">
        <div className="req-strip">
          {(["all", "linked", "unlinked"] as const).map((key) => (
            <Button
              type="button"
              variant={filter === key ? "default" : "outline"}
              size="sm"
              key={key}
              aria-pressed={filter === key}
              onClick={() => setFilter(key)}
            >
              {t(key)} {counts[key]}
            </Button>
          ))}
          <Input
            placeholder={t("search")}
            aria-label={t("search")}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          {!readOnly && newStory && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={newStory}
            >
              <Plus />
              {tr("projects:req.create_stories")}
            </Button>
          )}
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("storyName")}</TableHead>
              <TableHead>{t("role")}</TableHead>
              <TableHead>{t("processes")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(({ story, flows }) => (
              <TableRow key={story.id}>
                <TableCell>
                  <Button
                    variant="ghost"
                    size="sm"
                    className="oa-story-name"
                    type="button"
                    onClick={() => openStory(story.id)}
                  >
                    {story.name}
                  </Button>
                </TableCell>
                <TableCell>
                  <Role {...props} story={story} />
                </TableCell>
                <TableCell>
                  {flows.map((f) => (
                    <Button
                      variant="ghost"
                      size="sm"
                      className="oa-action"
                      type="button"
                      key={f.id}
                      onClick={() => go(f, story.id)}
                    >
                      <Workflow />
                      {f.name}
                    </Button>
                  ))}
                  {!flows.length &&
                    (flow && !readOnly ? (
                      <Button
                        variant="ghost"
                        size="sm"
                        className="oa-action"
                        type="button"
                        onClick={() =>
                          onChange(linkStory(doc, flow, story.id, true))
                        }
                      >
                        <Link2 />
                        {t("linkHere")}
                      </Button>
                    ) : (
                      t("unlinked")
                    ))}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {!rows.length && <p>{t("noMatches")}</p>}
      </div>
    </Modal>
  );
}
