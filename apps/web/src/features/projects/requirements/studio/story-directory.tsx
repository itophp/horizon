import { Fragment, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { flowsByStory } from "./operations";
import { tableFeatures, useTable, type ColumnDef } from "@tanstack/react-table";
import { useTranslation } from "react-i18next";
import { Eye, EyeOff, Search, Trash2, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { StoryFilter } from "./story-filter";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { StoryModulePicker } from "./story-module-picker";
import { StoryDetails } from "./story-details";
import { StoryModules } from "./story-modules";
import { DevelopmentField } from "./development-status";
import {
  developmentStatus,
  type RequirementDocument,
  type Story,
} from "../model";
import { references, updateRow } from "../state";
import { useStudio } from "./i18n";
import { storyColumns } from "./story-rows";
import { NewStoryRow, StoryValue } from "./story-cells";
import "./story-directory.css";

const features = tableFeatures({});
const storyFields = ["name", "role", "appId", "description"] as const;
const columns: ColumnDef<typeof features, Story>[] = [
  ...storyFields,
  "flows",
  "developmentStatus",
  "actions",
].map((id) => ({ id }));

type Props = {
  selectedModule?: string;
  onSelect: (appId?: string) => void;
  doc: RequirementDocument;
  readOnly: boolean;
  onChange: (doc: RequirementDocument) => void;
};

export function StoryDirectory({
  doc,
  readOnly,
  onChange,
  selectedModule,
  onSelect,
}: Props) {
  const t = useStudio();
  const { t: tr } = useTranslation("projects");
  const [expanded, setExpanded] = useState<string>();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<string>();
  const [role, setRole] = useState<string>();
  const [unlinkedOnly, setUnlinkedOnly] = useState(false);
  const [params] = useSearchParams();
  const linkedFlows = useMemo(
    () => flowsByStory(doc.flows, doc.steps),
    [doc.flows, doc.steps],
  );
  function flowTarget(id: string) {
    const query = new URLSearchParams(params);
    query.set("tab", "requirements");
    query.set("flowId", id);
    return { search: query.toString() };
  }
  const [error, setError] = useState("");
  const { stories, apps } = doc;
  const roles = useMemo(() => {
    const names = new Map<string, string>();
    for (const story of stories) {
      const name = story.role?.trim();
      if (name) names.set(name, name);
    }
    if (role) names.set(role, role);
    return names;
  }, [stories, role]);
  const modules = useMemo(
    () => new Map(apps.map((app) => [app.id, app.name])),
    [apps],
  );
  // Undoing the creation of a module also removes its option from the filter.
  const appId =
    selectedModule && !modules.has(selectedModule) ? undefined : selectedModule;
  const hasFilters =
    unlinkedOnly || status !== undefined || !!search || role !== undefined;
  const filtered = hasFilters || appId !== undefined;
  function clearSearch() {
    setUnlinkedOnly(false);
    setRole(undefined);
    setStatus(undefined);
    setSearch("");
    setError("");
  }
  const data = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!filtered) return stories;
    return stories.filter((story) => {
      if (unlinkedOnly && linkedFlows.has(story.id)) return false;
      if (status !== undefined && (story.developmentStatus ?? "") !== status)
        return false;
      if (role !== undefined && (story.role?.trim() ?? "") !== role)
        return false;
      if (appId !== undefined && (story.appId ?? "") !== appId) return false;
      return (
        !query ||
        modules
          .get(story.appId ?? "")
          ?.toLowerCase()
          .includes(query) ||
        storyColumns.some((key) => story[key]?.toLowerCase().includes(query))
      );
    });
  }, [
    stories,
    search,
    role,
    appId,
    modules,
    filtered,
    status,
    unlinkedOnly,
    linkedFlows,
  ]);
  const table = useTable({
    features,
    columns,
    data,
    getRowId: (story) => story.id,
  });
  const headers = {
    name: t("storyName"),
    role: t("role"),
    description: t("storyColumn"),
    appId: t("storyModule"),
    flows: t("storyFlows"),
    developmentStatus: t("developmentStatus"),
    actions: t("storyActions"),
  };
  function change(next: RequirementDocument) {
    setError("");
    onChange(next);
  }
  function remove(story: Story) {
    const refs = references(doc, { kind: "stories", id: story.id });
    if (refs.length)
      return setError(
        tr("req.referenced", { refs: refs.map((r) => r.name).join("、") }),
      );
    if (expanded === story.id) setExpanded(undefined);
    change({ ...doc, stories: stories.filter((s) => s.id !== story.id) });
  }
  return (
    <div className="oa-story-layout">
      <StoryModules
        doc={doc}
        appId={appId}
        onSelect={(id) => {
          setExpanded(undefined);
          setError("");
          onSelect(id);
        }}
        onChange={change}
        readOnly={readOnly}
      />
      <Card
        size="sm"
        variant="flush"
        render={<section />}
        className="oa-story-directory"
      >
        <header className="req-strip">
          <label className="oa-story-search">
            <Search aria-hidden="true" />
            <Input
              type="search"
              placeholder={t("storySearch")}
              aria-label={t("storySearch")}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
          <StoryFilter
            label={t("storyFilterRole")}
            all={t("storyAllRoles")}
            empty={t("storyRoleEmpty")}
            options={roles}
            value={role}
            onChange={setRole}
          />

          <StoryFilter
            label={t("filterStatus")}
            all={t("allStatuses")}
            empty={t("unsetStatus")}
            options={new Map(developmentStatus.options.map((k) => [k, t(k)]))}
            value={status}
            onChange={setStatus}
          />
          <Button
            type="button"
            size="sm"
            variant={unlinkedOnly ? "default" : "outline"}
            aria-pressed={unlinkedOnly}
            onClick={() => setUnlinkedOnly(!unlinkedOnly)}
          >
            {t("storyUnlinkedOnly")}
          </Button>
          {hasFilters && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={clearSearch}
            >
              <X />
              {t("storyClearFilters")}
            </Button>
          )}
          {filtered && (
            <small role="status">
              {t("storyMatches", { count: data.length })}
            </small>
          )}
          {!readOnly && (
            <small className="oa-help">{t("storyTableHelp")}</small>
          )}
        </header>
        {error && (
          <div className="req-error" role="alert">
            {error}
          </div>
        )}
        <Table aria-label={t("storyManager")}>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {group.headers.map((h) => (
                  <TableHead scope="col" key={h.id} data-field={h.column.id}>
                    {headers[h.column.id as keyof typeof headers]}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {table.getRowModel().rows.map(({ original: story }) => {
              const open = expanded === story.id;
              const view = t(open ? "storyCollapse" : "storyView", {
                name: story.name,
              });
              return (
                <Fragment key={story.id}>
                  <TableRow data-expanded={open}>
                    {storyFields.map((key) =>
                      key === "appId" ? (
                        <TableCell key={key} data-field="appId">
                          <StoryModulePicker
                            doc={doc}
                            value={story.appId}
                            label={t("storyInput", {
                              name: story.name,
                              column: t("storyModule"),
                            })}
                            onChange={
                              readOnly
                                ? undefined
                                : (id) => {
                                    const next = { ...story };
                                    if (id) next.appId = id;
                                    else delete next.appId;
                                    change(updateRow(doc, "stories", next));
                                  }
                            }
                          />
                        </TableCell>
                      ) : (
                        <TableCell key={key} data-field={key}>
                          <StoryValue
                            field={key}
                            label={headers[key]}
                            story={story}
                            readOnly={readOnly}
                            onCommit={(next) =>
                              change(updateRow(doc, "stories", next))
                            }
                          />
                        </TableCell>
                      ),
                    )}
                    <TableCell data-field="flows">
                      <div className="oa-story-links">
                        {linkedFlows.get(story.id)?.map((flow) => (
                          <Link
                            key={flow.id}
                            to={flowTarget(flow.id)}
                            title={
                              flow.appId ? modules.get(flow.appId) : undefined
                            }
                          >
                            {flow.name}
                          </Link>
                        )) ?? t("unlinked")}
                      </div>
                    </TableCell>
                    <TableCell data-field="developmentStatus">
                      <DevelopmentField
                        record={story}
                        readOnly={readOnly}
                        onCommit={(next) =>
                          change(updateRow(doc, "stories", next))
                        }
                      />
                    </TableCell>
                    <TableCell>
                      <Button
                        size="icon-xs"
                        variant="ghost"
                        type="button"
                        aria-label={view}
                        aria-expanded={open}
                        title={view}
                        onClick={() => setExpanded(open ? undefined : story.id)}
                      >
                        {open ? <EyeOff /> : <Eye />}
                      </Button>
                      {!readOnly && (
                        <Button
                          size="icon-xs"
                          variant="ghost"
                          type="button"
                          aria-label={t("storyDelete", { name: story.name })}
                          title={t("storyDelete", { name: story.name })}
                          onClick={() => remove(story)}
                        >
                          <Trash2 />
                        </Button>
                      )}
                    </TableCell>
                  </TableRow>
                  {open && (
                    <TableRow>
                      <TableCell
                        colSpan={columns.length}
                        className="oa-story-detail"
                      >
                        <StoryDetails
                          story={story}
                          readOnly={readOnly}
                          onCommit={(next) =>
                            change(updateRow(doc, "stories", next))
                          }
                        />
                      </TableCell>
                    </TableRow>
                  )}
                </Fragment>
              );
            })}
            {!data.length && (
              <TableRow>
                <TableCell colSpan={columns.length} className="oa-story-blank">
                  {hasFilters
                    ? t("noMatches")
                    : appId !== undefined
                      ? t("storyEmptyModule")
                      : readOnly
                        ? tr("req.empty_stories")
                        : t("storyBlank")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
          {!readOnly && (
            <NewStoryRow
              doc={doc}
              headers={headers}
              appId={appId}
              onAdd={(next) => {
                clearSearch();
                if (
                  appId !== undefined &&
                  next.stories
                    .slice(stories.length)
                    .some((story) => (story.appId ?? "") !== appId)
                )
                  onSelect(undefined);
                change(next);
              }}
            />
          )}
        </Table>
      </Card>
    </div>
  );
}
