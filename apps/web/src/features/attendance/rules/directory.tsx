import { createContext, useContext, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { ChevronLeft, ChevronRight, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { ErrorBanner } from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import {
  references,
  rosterMembers,
  searchDirectory,
  type DirectoryKind,
} from "./api";
import { RuleDialog } from "./controls";
import type { Range } from "./model";

export const RulePreview = createContext(false);
export function useRuleScope() {
  const session = useSession();
  return JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
  ]);
}
export function useMembers(range: Range) {
  const scope = useRuleScope();
  const preview = useContext(RulePreview);
  const { t } = useTranslation("attendanceEditor");
  const query = useQuery({
    queryKey: ["rule-members", scope, range],
    queryFn: ({ signal }) => rosterMembers(range, signal),
    enabled: !preview && range.userid.length + range.party_id.length > 0,
    gcTime: 0,
  });
  return {
    items: preview ? [] : (query.data ?? []),
    loading: query.isLoading,
    error: query.error ? t("loadFailed") : "",
  };
}

type Selection = {
  value: Range;
  onChange: (next: Range) => void;
  readOnly: boolean;
  title: string;
  actionLabel?: string;
  peopleOnly?: boolean;
};
const keys = { people: "userid", departments: "party_id" } as const;
function Chosen({
  value,
  onChange,
  readOnly,
  kind,
}: Selection & { kind: DirectoryKind }) {
  const { t } = useTranslation("attendanceEditor");
  const scope = useRuleScope();
  const preview = useContext(RulePreview);
  const key = keys[kind];
  const ids = value[key];
  const query = useQuery({
    queryKey: ["rule-names", scope, kind, ids],
    queryFn: ({ signal }) => references(kind, ids, signal),
    enabled: !preview && ids.length > 0,
    gcTime: 0,
  });
  const names = new Map(query.data?.items.map((item) => [item.id, item.name]));
  if (!ids.length) return null;
  if (query.error) return <ErrorBanner error={query.error} />;
  return (
    <>
      {ids.map((id) => {
        const name = preview
          ? t("unavailable")
          : (names.get(id) ?? t(query.isLoading ? "loading" : "unavailable"));
        return (
          <span className="cr-chip" key={id}>
            {name}
            {!readOnly && (
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={t("remove", { name })}
                onClick={() =>
                  onChange({
                    ...value,
                    [key]: ids.filter((item) => item !== id),
                  })
                }
              >
                <X />
              </Button>
            )}
          </span>
        );
      })}
    </>
  );
}

function DirectoryDialog(props: Selection & { close: () => void }) {
  const { t } = useTranslation("attendanceEditor");
  const [pending, setPending] = useState(props.value);
  const [kind, setKind] = useState<DirectoryKind>("people");
  const [keyword, setKeyword] = useState("");
  const [page, setPage] = useState(1);
  const scope = useRuleScope();
  const query = useQuery({
    queryKey: ["rule-directory", scope, kind, keyword, page],
    gcTime: 0,
    queryFn: ({ signal }) => searchDirectory(kind, keyword, page, signal),
  });
  const key = keys[kind];
  const selected = pending[key];
  const items = query.data?.items ?? [];
  const pageCount = Math.max(1, Math.ceil((query.data?.total ?? 0) / 20));
  function toggle(ids: number[], add: boolean) {
    const changed = new Set(selected);
    for (const id of ids)
      if (add) changed.add(id);
      else changed.delete(id);
    setPending({ ...pending, [key]: Array.from(changed) });
  }
  const selection = { ...props, value: pending, onChange: setPending };
  return (
    <RuleDialog
      open
      title={props.title}
      onClose={props.close}
      saveLabel={t("confirm")}
      onSave={() => {
        props.onChange(pending);
        props.close();
      }}
    >
      <div className="cr-directory">
        <div>
          <Input
            value={keyword}
            placeholder={t("search")}
            aria-label={t("search")}
            onChange={(e) => {
              setPage(1);
              setKeyword(e.target.value);
            }}
          />
          {!props.peopleOnly && (
            <div className="cr-inline">
              {(["people", "departments"] as const).map((k) => (
                <Button
                  type="button"
                  key={k}
                  variant="link"
                  className="cr-link"
                  aria-pressed={kind === k}
                  onClick={() => {
                    setKind(k);
                    setPage(1);
                  }}
                >
                  {t(k)}
                </Button>
              ))}
            </div>
          )}
          <div className="cr-choices">
            {query.error ? (
              <ErrorBanner error={query.error} />
            ) : query.isLoading ? (
              t("loading")
            ) : !items.length ? (
              t("empty")
            ) : (
              <>
                <label>
                  <Checkbox
                    checked={items.every((item) => selected.includes(item.id))}
                    onCheckedChange={(checked) =>
                      toggle(
                        items.map((item) => item.id),
                        checked,
                      )
                    }
                  />
                  {t("allPage")}
                </label>
                {items.map((item) => (
                  <label key={item.id}>
                    <Checkbox
                      checked={selected.includes(item.id)}
                      onCheckedChange={(checked) => toggle([item.id], checked)}
                    />
                    {item.name}
                  </label>
                ))}
              </>
            )}
          </div>
          <div className="cr-inline">
            <Button
              type="button"
              aria-label={t("prev")}
              variant="outline"
              size="icon-sm"
              disabled={page === 1}
              onClick={() => setPage(page - 1)}
            >
              <ChevronLeft />
            </Button>
            <span>{t("page", { page, pageCount })}</span>
            <Button
              type="button"
              aria-label={t("next")}
              variant="outline"
              size="icon-sm"
              disabled={page >= pageCount}
              onClick={() => setPage(page + 1)}
            >
              <ChevronRight />
            </Button>
          </div>
        </div>
        <div>
          <strong>
            {t("selected", {
              count: pending.userid.length + pending.party_id.length,
            })}
          </strong>
          <div className="cr-choices">
            <Chosen {...selection} kind="departments" />
            <Chosen {...selection} kind="people" />
          </div>
        </div>
      </div>
    </RuleDialog>
  );
}
export function RangePicker(props: Selection) {
  const { t } = useTranslation("attendanceEditor");
  const [open, setOpen] = useState(false);
  const { value, title, readOnly } = props;
  const preview = useContext(RulePreview);
  return (
    <div className="cr-inline">
      {!!(value.userid.length + value.party_id.length) && (
        <div className="cr-selected">
          <Chosen {...props} kind="departments" />
          <Chosen {...props} kind="people" />
        </div>
      )}
      {!!value.tagid.length && (
        <span className="cr-hint">{t("unavailable")}</span>
      )}
      {readOnly ? (
        !value.userid.length && !value.party_id.length && t("none")
      ) : (
        <Button
          type="button"
          variant="outline"
          className="cr-btn"
          aria-label={
            props.actionLabel
              ? t("attendanceOptions:settingsLabel", { title })
              : t("addLabel", { title })
          }
          onClick={() => setOpen(true)}
        >
          {props.actionLabel ?? t("add")}
        </Button>
      )}
      {open && !preview && !readOnly && (
        <DirectoryDialog {...props} close={() => setOpen(false)} />
      )}
    </div>
  );
}
export function PeoplePicker({
  ids,
  actionLabel,
  onChange,
  readOnly,
  title,
}: {
  ids: number[];
  actionLabel?: string;
  onChange: (ids: number[]) => void;
  readOnly: boolean;
  title?: string;
}) {
  const { t } = useTranslation("attendanceEditor");
  return (
    <RangePicker
      peopleOnly
      actionLabel={actionLabel}
      title={title ?? t("people")}
      value={{ userid: ids, party_id: [], tagid: [] }}
      readOnly={readOnly}
      onChange={(value) => onChange(value.userid)}
    />
  );
}
