import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import {
  CheckCheck,
  ChevronDown,
  Eraser,
  RefreshCw,
  Shield,
} from "lucide-react";
import { capabilityDefinitions } from "@/api/generated/baseline";
import type { PermissionDefinition } from "@/api/generated/models";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useCapabilityKey } from "@/features/capabilities/shared";
import { riskOrder } from "@/lib/capability";
import { useSession } from "./auth";
import type { Effect, PermissionEditor } from "./permission-table";

type SelectionProps = {
  definitions: PermissionDefinition[];
  editor: PermissionEditor;
};

function applySelection(
  editor: PermissionEditor,
  entries: PermissionDefinition[],
  effect: Effect,
) {
  editor.setGrants(entries.map((definition) => ({ definition, effect })));
}

export function PermissionQuickSelection({
  definitions,
  editor,
}: SelectionProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const unallowed = definitions.filter(
    (entry) => editor.effectOf(entry) !== "allow",
  );
  const selected = definitions.filter(
    (entry) => editor.effectOf(entry) !== "inherit",
  );

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        render={<Button type="button" variant="outline" size="sm" />}
      >
        {t("admin:permissions.quickSelect.title")}
        <ChevronDown aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-max max-w-64">
        <DropdownMenuItem
          disabled={unallowed.length === 0}
          onClick={() => applySelection(editor, unallowed, "allow")}
        >
          <CheckCheck aria-hidden />
          {t(
            editor.account
              ? "admin:permissions.quickSelect.allowAll"
              : "admin:permissions.quickSelect.selectAll",
          )}
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={selected.length === 0}
          onClick={() => applySelection(editor, selected, "inherit")}
        >
          <Eraser aria-hidden />
          {t(
            editor.account
              ? "admin:permissions.quickSelect.inheritAll"
              : "admin:permissions.quickSelect.clearAll",
          )}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {open && (
          <RiskSelectionItems definitions={definitions} editor={editor} />
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function RiskSelectionItems({ definitions, editor }: SelectionProps) {
  const { t } = useTranslation();
  const { authorizationVersion } = useSession();
  const queryKey = useCapabilityKey(
    "permission-risks",
    authorizationVersion ?? "",
  );
  const catalog = useQuery({
    queryKey,
    retry: false,
    queryFn: async ({ signal }) => {
      const response = await capabilityDefinitions({ signal });
      if (response.status !== 200)
        throw new Error("Capability definitions unavailable");
      return response.data.map(({ name, risk }) => ({ name, risk }));
    },
  });
  const riskByCode = new Map(
    catalog.data?.map(({ name, risk }) => [name, riskOrder.indexOf(risk)]),
  );
  const known = definitions.filter(
    (definition) => (riskByCode.get(definition.code) ?? -1) >= 0,
  );

  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>
        {t("admin:permissions.quickSelect.byRisk")}
      </DropdownMenuLabel>
      {catalog.isPending || catalog.isFetching ? (
        <DropdownMenuLabel>
          {t("admin:permissions.quickSelect.loadingRisk")}
        </DropdownMenuLabel>
      ) : catalog.isError ? (
        <DropdownMenuItem
          closeOnClick={false}
          onClick={() => void catalog.refetch()}
        >
          <RefreshCw aria-hidden />
          {t("admin:permissions.quickSelect.retryRisk")}
        </DropdownMenuItem>
      ) : known.length === 0 ? (
        <DropdownMenuLabel>
          {t("admin:permissions.quickSelect.noRisk")}
        </DropdownMenuLabel>
      ) : (
        <>
          {riskOrder.map((risk, rank) => {
            const entries = known.filter(
              (definition) =>
                (riskByCode.get(definition.code) ?? Infinity) <= rank &&
                editor.effectOf(definition) === "inherit",
            );
            return (
              <DropdownMenuItem
                key={risk}
                disabled={entries.length === 0}
                onClick={() => applySelection(editor, entries, "allow")}
              >
                <Shield aria-hidden />
                {t("admin:permissions.quickSelect.addThroughRisk", {
                  risk: t(`capability:risk.${risk}`),
                })}
              </DropdownMenuItem>
            );
          })}
          {known.length < definitions.length && (
            <DropdownMenuLabel className="whitespace-normal">
              {t("admin:permissions.quickSelect.knownRiskOnly")}
            </DropdownMenuLabel>
          )}
        </>
      )}
    </DropdownMenuGroup>
  );
}
