import { useCursorQuery } from "./use-cursor-query";
import { CursorTable } from "./cursor-table";
import { PageControls } from "@/components/shared/page-controls";
import { useState } from "react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import {
  CalendarClock,
  LockKeyhole,
  LockKeyholeOpen,
  KeyRound,
  Pause,
  Play,
  RefreshCw,
  UserMinus,
  Settings,
} from "lucide-react";
import type { IdentityMembershipListOutput } from "@/api/generated/capability-identity";
import { identityMembershipList } from "@/lib/capabilities";
import { Button } from "@/components/ui/button";
import { useSession } from "./auth";
import { RowActions, ShortDate, type AdminColumn } from "./shared";

import { RevokeMembership } from "./security-membership-revoke";
import { SecurityLoginStatus } from "./security-login-status";
import { WorkspaceRegistrationPolicy } from "./workspace-registration-policy";
import { SecurityMembershipChange } from "./security-membership-change";
import { MachineCredentials } from "./machine-credentials";

type Member = IdentityMembershipListOutput["items"][number];

export function SecurityWorkspaceMembers({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const session = useSession();
  const { t } = useTranslation();
  const [params] = useSearchParams();
  if (
    !session.permissions.includes("access:manage") ||
    session.identityBindingId
  )
    return <p>{t("admin:errors.forbidden")}</p>;
  const raw = params.get("memberAfter") ?? "";
  const after =
    /^[1-9][0-9]*$/.test(raw) && Number.isSafeInteger(Number(raw))
      ? Number(raw)
      : 0;
  function pageHref(cursor: number) {
    const next = new URLSearchParams(params);
    if (cursor) next.set("memberAfter", String(cursor));
    else next.delete("memberAfter");
    return { search: next.toString() };
  }
  return (
    <MemberDirectory
      key={JSON.stringify(queryKey)}
      queryKey={queryKey}
      after={after}
      pageHref={pageHref}
    />
  );
}

function MemberDirectory({
  queryKey,
  after,
  pageHref,
}: {
  queryKey: readonly unknown[];
  after: number;
  pageHref: (after: number) => { search: string };
}) {
  const { t } = useTranslation();
  const [registrationOpen, setRegistrationOpen] = useState(false);
  const [selected, setSelected] = useState<Member>();
  const [loginSelected, setLoginSelected] = useState<Member>();
  const [machineSelected, setMachineSelected] = useState<Member>();
  const [membershipChange, setMembershipChange] = useState<{
    member: Member;
    operation: "suspend" | "restore" | "setExpiry";
  }>();
  // Keep the table mounted but discard dialogs tied to the old cursor
  // before committing a URL change, including browser back/forward.
  const [dialogCursor, setDialogCursor] = useState(after);
  if (dialogCursor !== after) {
    setDialogCursor(after);
    setRegistrationOpen(false);
    setSelected(undefined);
    setLoginSelected(undefined);
    setMachineSelected(undefined);
    setMembershipChange(undefined);
  }
  const session = useSession();
  const members = useCursorQuery(
    [...queryKey, "workspace-members", after],
    (signal) => identityMembershipList({ after }, signal),
  );
  if (
    members.isError &&
    (selected || loginSelected || machineSelected || membershipChange)
  ) {
    setSelected(undefined);
    setLoginSelected(undefined);
    setMachineSelected(undefined);
    setMembershipChange(undefined);
  }
  const states: Record<string, string> = {
    active: t("admin:security.workspaceMembers.active"),
    pending: t("admin:security.workspaceMembers.pending"),
    suspended: t("admin:security.workspaceMembers.suspended"),
    revoked: t("admin:security.workspaceMembers.revoked"),
    inactive: t("admin:security.workspaceMembers.inactive"),
    frozen: t("admin:security.workspaceMembers.frozen"),
  };
  const state = (value: string) =>
    states[value] ?? t("admin:security.workspaceMembers.unknown");
  const columns: AdminColumn<Member>[] = [
    {
      id: "name",
      header: t("admin:security.workspaceMembers.member"),
      cell: (row) => row.username,
    },
    {
      id: "membership",
      header: t("admin:security.workspaceMembers.membershipState"),
      cell: (row) => state(row.membershipStatus),
    },
    {
      id: "account",
      header: t("admin:security.workspaceMembers.accountState"),
      cell: (row) => state(row.accountStatus),
    },
    {
      id: "login",
      header: t("admin:security.workspaceMembers.loginState"),
      cell: (row) => state(row.loginStatus),
    },
    {
      id: "expires",
      header: t("admin:security.expires"),
      cell: (row) =>
        row.expiresAt ? (
          <ShortDate value={row.expiresAt} />
        ) : (
          t("admin:security.workspaceMembers.noExpiry")
        ),
    },
    {
      id: "actions",
      className: "actions-column",
      header: t("admin:fields.actions"),
      cell: (row) => {
        if (row.protected)
          return t("admin:security.workspaceMembers.protected");
        const actions = [];
        if (["agent", "service", "application"].includes(row.principalKind)) {
          actions.push({
            label: t("admin:machine.credentials"),
            icon: <KeyRound />,
            onClick: () => setMachineSelected(row),
          });
        }
        if (row.membershipStatus !== "revoked")
          actions.push({
            label: t("admin:security.workspaceMembers.revoke"),
            icon: <UserMinus />,
            danger: true,
            onClick: () => setSelected(row),
          });
        if (
          row.id !== session.account.id &&
          row.membershipStatus === "active"
        ) {
          actions.push({
            label: t("admin:security.workspaceMembers.suspend"),
            icon: <Pause />,
            danger: true,
            onClick: () =>
              setMembershipChange({ member: row, operation: "suspend" }),
          });
          if (!row.expiresAt || Date.parse(row.expiresAt) > Date.now()) {
            actions.push({
              label: t("admin:security.workspaceMembers.setExpiry"),
              icon: <CalendarClock />,
              danger: false,
              onClick: () =>
                setMembershipChange({ member: row, operation: "setExpiry" }),
            });
          }
        }
        if (
          row.id !== session.account.id &&
          row.membershipStatus === "suspended"
        )
          actions.push({
            label: t("admin:security.workspaceMembers.restoreMembership"),
            icon: <Play />,
            danger: false,
            onClick: () =>
              setMembershipChange({ member: row, operation: "restore" }),
          });
        // The dialog freezes an active login or restores a frozen one, so the
        // row action needs the grant of the change it would submit.
        if (
          session.permissions.includes(
            row.loginStatus === "frozen"
              ? "identity.login.restore"
              : "identity.login.freeze",
          ) &&
          session.account.id !== row.id &&
          ["active", "frozen"].includes(row.loginStatus)
        )
          actions.push({
            label: t(
              row.loginStatus === "frozen"
                ? "admin:security.workspaceMembers.restore"
                : "admin:security.workspaceMembers.freeze",
            ),
            icon:
              row.loginStatus === "frozen" ? (
                <LockKeyholeOpen />
              ) : (
                <LockKeyhole />
              ),
            onClick: () => setLoginSelected(row),
          });
        return actions.length ? <RowActions actions={actions} /> : null;
      },
    },
  ];
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        {t("admin:security.workspaceMembers.help")}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          onClick={() => setRegistrationOpen(true)}
        >
          <Settings />
          {t("admin:registration.settings")}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={members.isFetching}
          onClick={() => void members.refetch()}
        >
          <RefreshCw />
          {t("admin:actions.refresh")}
        </Button>
      </div>
      <CursorTable
        query={members}
        rows={members.data?.data.items}
        columns={columns}
      />
      <PageControls
        first={{
          label: t("admin:security.workspaceMembers.first"),
          disabled: !after || members.isFetching,
          to: pageHref(0),
        }}
        next={{
          label: t("admin:actions.next"),
          disabled:
            !members.data?.data.nextAfter ||
            members.isFetching ||
            !!members.error,
          to: pageHref(members.data?.data.nextAfter ?? 0),
        }}
      />
      {registrationOpen && (
        <WorkspaceRegistrationPolicy
          queryKey={queryKey}
          onClose={() => setRegistrationOpen(false)}
        />
      )}
      {machineSelected && (
        <MachineCredentials
          accountId={machineSelected.id}
          kind={machineSelected.principalKind}
          name={machineSelected.username}
          queryKey={queryKey}
          onClose={() => setMachineSelected(undefined)}
        />
      )}
      {selected && (
        <RevokeMembership
          key={selected.id}
          member={selected}
          onClose={() => setSelected(undefined)}
          onRevoked={() => {
            setSelected(undefined);
            void members.refetch();
          }}
        />
      )}
      {loginSelected && (
        <SecurityLoginStatus
          key={loginSelected.id}
          member={loginSelected}
          onClose={() => setLoginSelected(undefined)}
          onChanged={() => {
            setLoginSelected(undefined);
            void members.refetch();
          }}
        />
      )}
      {membershipChange && (
        <SecurityMembershipChange
          key={membershipChange.member.id}
          {...membershipChange}
          onClose={() => setMembershipChange(undefined)}
          onChanged={() => {
            setMembershipChange(undefined);
            void members.refetch();
          }}
        />
      )}
    </div>
  );
}
