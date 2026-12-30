import { useState, type ComponentProps } from "react";
import { X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { MobileEditor } from "../ui/editor";
import { ErrorBanner } from "@/components/shared/feedback";
import type { PeoplePicker as RuntimePicker } from "@/features/approval/approver-choices";
import { runtimeAllows } from "@/features/application-runtime/protocol/permission";
import { useSession } from "@/features/identity/auth";
import {
  DirectorySearch,
  useReferences,
  type Person,
} from "./directory-reference";

export { ApproverChoices } from "@/features/approval/approver-choices";

export function EditorDialog(props: ComponentProps<typeof MobileEditor>) {
  return <MobileEditor {...props} size="full" />;
}

type Props = ComponentProps<typeof RuntimePicker>;

// Retain the names returned by this search scope across queries. A restored
// selection still needs an authorized lookup, never a raw ID as its label.
function PendingPeople({ selected, onChange, source, label, disabled }: Props) {
  const { t } = useTranslation();
  const [picked, setPicked] = useState(new Map<number, Person>());
  const ids = selected.filter((id) => !picked.has(id));
  const lookup = useReferences(
    source,
    { search: "", ids },
    !disabled && ids.length > 0,
  );
  function remove(id: number) {
    const remaining = new Map(picked);
    remaining.delete(id);
    setPicked(remaining);
    onChange(selected.filter((item) => item !== id));
  }
  function toggle(person: Person) {
    if (selected.includes(person.id)) return remove(person.id);
    setPicked(new Map(picked).set(person.id, person));
    onChange([...selected, person.id]);
  }
  if (disabled) {
    return <p role="status">{t("approval:route.evaluating")}</p>;
  }
  return (
    <div className="mobile-people-picker" role="group" aria-label={label}>
      <DirectorySearch
        source={source}
        selected={selected}
        multiple
        onPick={toggle}
      >
        {selected.length > 0 && (
          <div className="mobile-picked">
            <span role="status">
              {t("mobile:selectedPeople", { count: selected.length })}
            </span>
            <div>
              {selected.map((id) => {
                const person =
                  picked.get(id) ??
                  lookup.data?.data.items.find((item) => item.id === id);
                const name = person
                  ? person.label || person.code
                  : t(
                      lookup.isPending
                        ? "admin:directoryPicker.searching"
                        : "approval:unavailableValue",
                    );
                return (
                  <Button
                    key={id}
                    type="button"
                    variant="ghost"
                    aria-label={t("admin:departmentAssignments.removeNamed", {
                      name,
                    })}
                    aria-description={person?.code}
                    onClick={() => remove(id)}
                  >
                    <span>{name}</span>
                    <X aria-hidden />
                  </Button>
                );
              })}
            </div>
          </div>
        )}
        {!!ids.length && lookup.isError && (
          <ErrorBanner
            error={lookup.error}
            onRetry={() => void lookup.refetch()}
          />
        )}
      </DirectorySearch>
    </div>
  );
}

export function PeoplePicker(props: Props) {
  const { t } = useTranslation();
  const session = useSession();
  if (!runtimeAllows(session.permissions, props.source.permission)) {
    return <p role="status">{t("admin:directoryPicker.forbidden")}</p>;
  }
  const scope = JSON.stringify([
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
    props.source.permission,
    props.source.source,
  ]);
  return <PendingPeople key={scope} {...props} />;
}
