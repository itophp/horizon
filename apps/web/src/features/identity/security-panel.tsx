import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import {
  History,
  KeyRound,
  LogOut,
  Mail,
  Unlink,
  Users,
  Bot,
} from "lucide-react";
import {
  RuntimeTabs,
  TabsContent,
} from "@/features/application-runtime/protocol/runtime-tabs";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { useSession } from "./auth";
import { SecurityDevices } from "./security-devices";
import { SecurityExternalIdentities } from "./security-external-identities";
import { SecurityContacts } from "./security-contacts";
import { SecurityMFA } from "./security-mfa";
import { SecurityAudit } from "./security-audit";
import { SecurityMemberships } from "./security-memberships";
import { SecurityWorkspaceMembers } from "./security-workspace-members";
import { AgentDelegations } from "./agent-delegations";
import { LoginAssociations } from "./login-associations";
import { SecuritySubaccounts } from "./security-subaccounts";

export function SecurityPanel(renderer: ComponentRendererProps) {
  const { t } = useTranslation();
  // Preview must neither query personal data nor expose credentials/actions.
  return renderer.readOnly ? (
    <p>{t("runtime:design.previewHint")}</p>
  ) : (
    <PersonalSecurity {...renderer} />
  );
}

function PersonalSecurity(renderer: ComponentRendererProps) {
  const { t } = useTranslation();
  const session = useSession();
  const [params, setParams] = useSearchParams();
  const manageMembers =
    session.permissions.includes("access:manage") && !session.identityBindingId;
  const tabs = [
    { id: "devices", icon: LogOut, label: "admin:security.devices" },
    { id: "mfa", icon: KeyRound, label: "admin:security.authenticator" },
    { id: "contacts", icon: Mail, label: "admin:recovery.contacts" },
    { id: "external", icon: Unlink, label: "admin:federation.title" },
    {
      id: "associated-logins",
      icon: Users,
      label: "admin:loginAssociation.title",
    },
    { id: "audit", icon: History, label: "admin:security.audit.title" },
    { id: "delegations", icon: Bot, label: "admin:delegations.title" },
    { id: "subaccounts", icon: KeyRound, label: "admin:subaccounts.title" },
    {
      id: "memberships",
      icon: Users,
      label: "admin:security.memberships.title",
    },
    {
      id: "workspace-members",
      icon: Users,
      label: "admin:security.workspaceMembers.title",
    },
  ]
    .filter(
      ({ id }) =>
        !["associated-logins", "subaccounts"].includes(id) ||
        !session.identityBindingId,
    )
    .filter(({ id }) => id !== "workspace-members" || manageMembers);
  const requestedTab = params.get("tab");
  const tab = tabs.find(({ id }) => id === requestedTab)?.id ?? "devices";
  const key = [
    "iam.security",
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.identityBindingId,
    session.authorizationVersion,
  ];
  return (
    <RuntimeTabs
      value={tab}
      label={t("admin:security.title")}
      tabs={tabs.map(({ id, icon: Icon, label }) => ({
        id,
        label: (
          <>
            <Icon aria-hidden />
            {t(label)}
          </>
        ),
      }))}
      onValueChange={(next) =>
        setParams((previous) => {
          const updated = new URLSearchParams(previous);
          updated.set("tab", next);
          updated.delete("q");
          updated.delete("page");
          updated.delete("before");
          updated.delete("auditScope");
          updated.delete("subaccountAudit");
          updated.delete("memberAfter");
          return updated;
        })
      }
    >
      <TabsContent value="devices">
        {tab === "devices" && (
          <SecurityDevices renderer={renderer} queryKey={key} />
        )}
      </TabsContent>
      <TabsContent value="mfa">
        {tab === "mfa" && <SecurityMFA queryKey={key} />}
      </TabsContent>
      <TabsContent value="contacts">
        {tab === "contacts" && <SecurityContacts queryKey={key} />}
      </TabsContent>
      <TabsContent value="external">
        {tab === "external" && (
          <SecurityExternalIdentities renderer={renderer} queryKey={key} />
        )}
      </TabsContent>
      {!session.identityBindingId && (
        <TabsContent value="associated-logins">
          {tab === "associated-logins" && (
            <LoginAssociations key={JSON.stringify(key)} queryKey={key} />
          )}
        </TabsContent>
      )}
      <TabsContent value="audit">
        {tab === "audit" && (
          <SecurityAudit key={JSON.stringify(key)} queryKey={key} />
        )}
      </TabsContent>
      <TabsContent value="delegations">
        {tab === "delegations" && (
          <AgentDelegations key={JSON.stringify(key)} queryKey={key} />
        )}
      </TabsContent>
      {!session.identityBindingId && (
        <TabsContent value="subaccounts">
          {tab === "subaccounts" && (
            <SecuritySubaccounts
              key={JSON.stringify(key)}
              renderer={renderer}
              queryKey={key}
            />
          )}
        </TabsContent>
      )}
      <TabsContent value="memberships">
        {tab === "memberships" && <SecurityMemberships queryKey={key} />}
      </TabsContent>
      {manageMembers && (
        <TabsContent value="workspace-members">
          {tab === "workspace-members" && (
            <SecurityWorkspaceMembers queryKey={key} />
          )}
        </TabsContent>
      )}
    </RuntimeTabs>
  );
}
