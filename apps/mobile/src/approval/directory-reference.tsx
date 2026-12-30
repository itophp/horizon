import {
  useEffect,
  useId,
  useState,
  type ComponentProps,
  type ReactNode,
} from "react";
import { useTranslation } from "react-i18next";
import { Building2, Plus, X } from "lucide-react";
import { EntityAvatar } from "@/components/shared/controls";
import { ErrorBanner } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import { Sheet, SheetTrigger } from "@/components/ui/sheet";
import {
  type DirectoryReference as RuntimeReference,
  useReferences,
} from "@/features/application-runtime/protocol/directory-reference";
import { runtimeAllows } from "@/features/application-runtime/protocol/permission";
import { useSession } from "@/features/identity/auth";
import { MobileOption } from "../ui/option";
import { MobileList } from "../ui/list";
import { MobilePanel } from "../ui/panel";
import { MobileSearch } from "../ui/search";

export { useReferences };

type Props = ComponentProps<typeof RuntimeReference>;
export type Person = NonNullable<Parameters<Props["onChange"]>[1]>;

function DirectoryLabel({
  person,
  id,
  department,
}: {
  person: Person;
  id?: string;
  department: boolean;
}) {
  return (
    <>
      {department ? (
        <span className="mobile-directory-plus">
          <Building2 aria-hidden />
        </span>
      ) : (
        <EntityAvatar name={person.label || person.code} seed={person.id} />
      )}
      <span className="mobile-person-name" id={id}>
        {person.label || person.code}
        {person.label && person.code && <small>{person.code}</small>}
      </span>
    </>
  );
}

export function DirectorySearch({
  source,
  selected,
  multiple = false,
  onPick,
  children,
}: {
  source: Props["source"];
  selected: number[];
  multiple?: boolean;
  onPick: (person: Person) => void;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const [term, setTerm] = useState("");
  const [search, setSearch] = useState("");
  const [composing, setComposing] = useState(false);
  useEffect(() => {
    if (composing) return;
    const timer = setTimeout(() => setSearch(term.trim()), 300);
    return () => clearTimeout(timer);
  }, [term, composing]);
  const ready = !composing && term.trim() === search;
  const results = useReferences(source, { search, ids: [] }, ready);
  const items = results.data?.data.items;
  const department = source.source === "departments";
  return (
    <>
      <MobileSearch
        label={t(
          department ? "approval:searchDepartment" : "mobile:searchPeople",
        )}
        value={term}
        onChange={setTerm}
        onComposingChange={setComposing}
      />
      {children}
      <MobileList>
        {!ready || results.isPending ? (
          <p role="status">{t("admin:directoryPicker.searching")}</p>
        ) : results.isError ? (
          <ErrorBanner
            error={results.error}
            onRetry={() => void results.refetch()}
          />
        ) : !items?.length ? (
          <p role="status">{t("admin:directoryPicker.empty")}</p>
        ) : (
          items.map((person) => (
            <MobileOption
              key={person.id}
              selected={selected.includes(person.id)}
              multiple={multiple}
              onClick={() => onPick(person)}
            >
              <DirectoryLabel person={person} department={department} />
            </MobileOption>
          ))
        )}
      </MobileList>
    </>
  );
}

export function DirectoryReference({
  source,
  id,
  label,
  disabled,
  showClear = true,
  onChange,
}: Props) {
  const { t } = useTranslation("admin", { keyPrefix: "directoryPicker" });
  const allowed = runtimeAllows(useSession().permissions, source.permission);
  const enabled = allowed && !disabled;
  const [open, setOpen] = useState(false);
  const description = useId();
  const selected = useReferences(
    source,
    { search: "", ids: [id] },
    enabled && id > 0,
  );
  const person = allowed && id > 0 ? selected.data?.data.items[0] : undefined;
  const missing = id > 0 && selected.isSuccess && !person;
  return (
    <div className="mobile-directory">
      <div className="mobile-directory-row">
        <Sheet open={open && enabled} onOpenChange={setOpen}>
          <SheetTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                className="mobile-directory-trigger"
                disabled={!enabled}
                aria-label={label}
                aria-describedby={person ? description : undefined}
              />
            }
          >
            {person ? (
              <DirectoryLabel
                person={person}
                id={description}
                department={source.source === "departments"}
              />
            ) : (
              <>
                <span className="mobile-directory-plus">
                  <Plus aria-hidden />
                </span>
                {id > 0 && selected.isLoading ? t("searching") : label}
              </>
            )}
          </SheetTrigger>
          <MobilePanel title={label} size="full">
            {open && enabled && (
              <DirectorySearch
                source={source}
                selected={[id]}
                onPick={(person) => {
                  setOpen(false);
                  onChange(person.id, person);
                }}
              />
            )}
          </MobilePanel>
        </Sheet>
        {showClear && enabled && id > 0 && (
          <Button
            type="button"
            variant="ghost"
            className="mobile-directory-clear"
            aria-label={t("clear", { label })}
            onClick={() => onChange(0)}
          >
            <X aria-hidden />
          </Button>
        )}
      </div>
      {enabled && selected.error && (
        <ErrorBanner
          error={selected.error}
          onRetry={() => void selected.refetch()}
        />
      )}
      {!disabled && (!allowed || missing) && (
        <p role="status">{t(!allowed ? "forbidden" : "missing", { label })}</p>
      )}
    </div>
  );
}
