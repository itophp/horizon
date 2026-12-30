import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import {
  ChevronDown,
  ChevronUp,
  Command,
  KeyRound,
  LogOut,
  UserRound,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu";
import { useSession } from "./auth";
import { useMenuCatalog } from "./console-menus";
import { EditorDialog, initials, StatusBadge } from "./shared";

export function ConsoleAccount({
  displayName,
  email,
  home,
  onSignOut,
}: {
  displayName: string;
  email?: string;
  home: boolean;
  onSignOut: () => void;
}) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const session = useSession();
  const catalog = useMenuCatalog();
  const [profileOpen, setProfileOpen] = useState(false);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              className={
                home ? "sidebar-profile home-profile" : "sidebar-profile"
              }
              aria-label={displayName}
              title={displayName}
            >
              <Avatar className="person-avatar" aria-hidden>
                <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
                  {initials(displayName)}
                </AvatarFallback>
              </Avatar>
              <span className="sidebar-profile-name">{displayName}</span>
              {home ? (
                <ChevronDown className="size-3.5" aria-hidden />
              ) : (
                <ChevronUp className="size-3.5" aria-hidden />
              )}
            </Button>
          }
        />
        <DropdownMenuContent
          align={home ? "end" : "start"}
          side={home ? "bottom" : "top"}
          sideOffset={6}
        >
          <DropdownMenuItem onClick={() => setProfileOpen(true)}>
            <UserRound size={15} />
            {t("admin:profile.title")}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => navigate("/account-security")}>
            <KeyRound size={15} />
            {t("admin:security.title")}
          </DropdownMenuItem>
          {catalog?.hasRuntimePage("/iam-governance") && (
            <DropdownMenuItem onClick={() => navigate("/iam-governance")}>
              <KeyRound size={15} />
              {t("admin:policy.title")}
            </DropdownMenuItem>
          )}
          {catalog?.hasRuntimePage("/mcp") && (
            <DropdownMenuItem onClick={() => navigate("/mcp")}>
              <Command size={15} />
              {t("mcp:hub.nav")}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onClick={onSignOut}>
            <LogOut size={15} />
            {t("admin:actions.signOut")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <EditorDialog
        open={profileOpen}
        onOpenChange={setProfileOpen}
        title={t("admin:profile.title")}
        description={t("admin:profile.session")}
      >
        <div className="profile-summary">
          <Avatar className="person-avatar tone-1">
            <AvatarFallback className="rounded-[inherit] bg-transparent text-[inherit] font-[inherit]">
              {initials(displayName)}
            </AvatarFallback>
          </Avatar>
          <h3>{displayName}</h3>
          {email && <p>{email}</p>}
          <StatusBadge status={session.account.status} />
          {session.actingOrganizationName && (
            <dl>
              <div>
                <dt>{t("admin:fields.organization")}</dt>
                <dd>{session.actingOrganizationName}</dd>
              </div>
            </dl>
          )}
        </div>
      </EditorDialog>
    </>
  );
}
