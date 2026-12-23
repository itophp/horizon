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
import { AccountReference } from "./directory-reference";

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
  canSetSupervisor,
  supervisors,
  emit,
  onClose,
}: {
  owner: "account" | "department";
  record: ProtocolRecord;
  options: ProtocolRecord[];
  canAdd: boolean;
  canRemove: boolean;
  canSetSupervisor: boolean;
  supervisors: ProtocolRecord[];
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
  const [edit, setEdit] = useState<{
    id: number;
    supervisor: number;
    initial: number;
  }>();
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

  async function change(id: number, remove: boolean, supervisor?: number) {
    if (
      running.current ||
      (supervisor !== undefined
        ? !canSetSupervisor
        : remove
          ? !canRemove
          : !canAdd)
    )
      return;
    running.current = true;
    setPending(true);
    setError(undefined);
    const action =
      supervisor !== undefined
        ? "setSupervisor"
        : remove
          ? "removeMembership"
          : "addMembership";
    const intent = JSON.stringify([action, supervisor]);
    if (retry.current?.action !== intent || retry.current.id !== id) {
      retry.current = { action: intent, id, key: crypto.randomUUID() };
    }
    try {
      await emit(
        action,
        {
          accountId: byAccount ? record.id : id,
          departmentId: byAccount ? id : record.id,
          ...(supervisor !== undefined
            ? { supervisorAccountId: supervisor }
            : {}),
          requestId: retry.current.key,
        },
        {
          onOutcome: (status) => {
            if (status === "succeeded") {
              retry.current = null;
              setConfirmId(undefined);
              setEdit(undefined);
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
                    {assigned &&
                      canSetSupervisor &&
                      confirmId !== id &&
                      (edit?.id === id ? (
                        <div className="flex w-full flex-wrap items-center gap-2">
                          <AccountReference
                            label={t("admin:departmentAssignments.supervisor")}
                            id={edit.supervisor}
                            disabled={pending}
                            onChange={(supervisor) =>
                              setEdit({ ...edit, supervisor })
                            }
                          />
                          <Button
                            type="button"
                            disabled={
                              pending || edit.supervisor === edit.initial
                            }
                            size="sm"
                            onClick={() =>
                              void change(id, false, edit.supervisor)
                            }
                          >
                            {t("admin:departmentAssignments.saveSupervisor")}
                          </Button>
                          <Button
                            type="button"
                            disabled={pending}
                            variant="ghost"
                            size="icon-sm"
                            aria-label={t(
                              "admin:departmentAssignments.cancelSupervisor",
                            )}
                            onClick={() => setEdit(undefined)}
                          >
                            <X />
                          </Button>
                        </div>
                      ) : (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={pending}
                          aria-label={t(
                            "admin:departmentAssignments.assignSupervisor",
                            { name },
                          )}
                          onClick={() => {
                            const current = supervisors.find(
                              (s) =>
                                Number(s.departmentId) ===
                                  Number(byAccount ? id : record.id) &&
                                Number(s.accountId) ===
                                  Number(byAccount ? record.id : id),
                            );
                            const initial =
                              Number(current?.supervisorAccountId) || 0;
                            setEdit({ id, initial, supervisor: initial });
                            setConfirmId(undefined);
                          }}
                        >
                          {t("admin:departmentAssignments.supervisor")}
                        </Button>
                      ))}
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
                      canRemove &&
                      edit?.id !== id && (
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
