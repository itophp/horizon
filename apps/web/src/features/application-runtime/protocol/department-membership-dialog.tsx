import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Plus, UserMinus, X } from "lucide-react";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import {
  EditorDialog,
  ErrorBanner,
  ListSearch,
} from "@/features/identity/shared";
import type { ComponentRendererProps } from "./component-registry";
import type { ProtocolRecord } from "./types";

function belongsTo(account: ProtocolRecord, department: ProtocolRecord) {
  return (
    Array.isArray(account.memberships) &&
    account.memberships.some(
      (membership) => membership?.departmentId === department.id,
    )
  );
}

export function DepartmentMembershipDialog({
  owner,
  record,
  options,
  canAdd,
  canRemove,
  emit,
  onClose,
}: {
  owner: "account" | "department";
  record: ProtocolRecord;
  options: ProtocolRecord[];
  canAdd: boolean;
  canRemove: boolean;
  emit: ComponentRendererProps["emit"];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  const [confirmId, setConfirmId] = useState<number>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>();
  const running = useRef(false);
  const retry = useRef<{ action: string; id: number; key: string } | null>(
    null,
  );
  const byAccount = owner === "account";
  const matches = options
    .map((option) => {
      const name = String(
        byAccount ? option.name : option.fullName || option.username,
      );
      const detail = String((byAccount ? option.code : option.username) ?? "");
      return {
        id: Number(option.id),
        name,
        detail,
        assigned: byAccount
          ? belongsTo(record, option)
          : belongsTo(option, record),
      };
    })
    .filter((option) =>
      [option.name, option.detail].some((value) =>
        value.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()),
      ),
    );

  async function change(id: number, remove: boolean) {
    if (running.current || (remove ? !canRemove : !canAdd)) return;
    running.current = true;
    setPending(true);
    setError(undefined);
    const action = remove ? "removeMembership" : "addMembership";
    if (retry.current?.action !== action || retry.current.id !== id) {
      retry.current = { action, id, key: crypto.randomUUID() };
    }
    try {
      await emit(
        action,
        {
          accountId: byAccount ? record.id : id,
          departmentId: byAccount ? id : record.id,
          requestId: retry.current.key,
        },
        {
          onOutcome: (status) => {
            if (status === "succeeded") {
              retry.current = null;
              setConfirmId(undefined);
            }
          },
          onError: (code, cause?: ApiError) =>
            setError(cause ?? new ApiError(code, 400)),
        },
      );
    } catch (cause) {
      setError(cause);
    } finally {
      running.current = false;
      setPending(false);
    }
  }

  return (
    <EditorDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(
        byAccount
          ? "admin:departmentAssignments.departments"
          : "admin:departmentAssignments.members",
      )}
      description={String(
        (byAccount ? record.fullName || record.username : record.name) ?? "",
      )}
    >
      <div className="grid min-w-0 gap-3">
        <ListSearch value={query} onChange={setQuery} />
        {!!error && <ErrorBanner error={error} />}
        <div className="grid max-h-[55vh] min-w-0 gap-4 overflow-y-auto">
          {(canAdd ? [true, false] : [true]).map((assigned) => {
            const items = matches.filter((item) => item.assigned === assigned);
            return (
              <section key={String(assigned)} className="grid gap-1">
                <h3 className="text-sm font-semibold">
                  {t(
                    assigned
                      ? "admin:departmentAssignments.assigned"
                      : "admin:departmentAssignments.available",
                  )}
                </h3>
                {items.length === 0 && (
                  <p className="text-sm text-muted-foreground">
                    {t(
                      query.trim()
                        ? "admin:search.none"
                        : assigned
                          ? "admin:departmentAssignments.emptyAssigned"
                          : "admin:departmentAssignments.emptyAvailable",
                    )}
                  </p>
                )}
                {items.map(({ id, name, detail }) => (
                  <div
                    key={id}
                    className="flex min-w-0 flex-wrap items-center justify-between gap-2 border-b py-2"
                  >
                    <div className="min-w-0 flex-1 break-words">
                      <span>{name}</span>
                      {detail && detail !== name && (
                        <small className="block text-muted-foreground">
                          {detail}
                        </small>
                      )}
                    </div>
                    {assigned && canRemove && confirmId === id ? (
                      <div className="flex flex-wrap gap-1">
                        <Button
                          type="button"
                          size="sm"
                          variant="destructive"
                          disabled={pending}
                          onClick={() => void change(id, true)}
                        >
                          <Check />
                          {t("admin:departmentAssignments.confirmRemove")}
                        </Button>
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={pending}
                          onClick={() => setConfirmId(undefined)}
                        >
                          <X />
                          {t("admin:actions.cancel")}
                        </Button>
                      </div>
                    ) : assigned ? (
                      canRemove && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={pending}
                          aria-label={t(
                            "admin:departmentAssignments.removeNamed",
                            { name },
                          )}
                          onClick={() => setConfirmId(id)}
                        >
                          <UserMinus />
                          {t("admin:departmentAssignments.remove")}
                        </Button>
                      )
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={pending}
                        aria-label={t("admin:departmentAssignments.addNamed", {
                          name,
                        })}
                        onClick={() => void change(id, false)}
                      >
                        <Plus />
                        {t("admin:departmentAssignments.add")}
                      </Button>
                    )}
                  </div>
                ))}
              </section>
            );
          })}
        </div>
      </div>
    </EditorDialog>
  );
}
