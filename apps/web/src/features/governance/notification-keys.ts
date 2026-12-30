import { useSession } from "@/features/identity/auth";
import { governanceKey } from "./runtime";

// Sending an announcement affects these lists and the caller's unread count,
// but neither the audience directory nor governance configuration.
export function useNotificationListsKey() {
  const session = useSession();
  return [
    governanceKey,
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId,
    session.portal,
    session.authorizationVersion,
    "notifications",
  ] as const;
}
