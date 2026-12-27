import { PageControls } from "@/components/shared/page-controls";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { runtimeRead } from "@/lib/capabilities";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { Button } from "@/components/ui/button";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";

const pageSchema = z.object({
  names: z.array(z.string()),
  hasMore: z.boolean(),
  nextOffset: z.number().int().nonnegative(),
});
const detailSchema = z.object({
  contract: z.object({
    name: z.string(),
    version: z.string(),
    description: z.string(),
    propsSchema: z.string(),
    slots: z.array(z.string()),
    events: z.array(z.string()),
    binding: z.string(),
    readOnly: z.string(),
    example: z.string(),
  }),
});

export function DesignContracts({ identity }: { identity: string }) {
  const { t } = useTranslation("runtime");
  const [kind, setKind] = useState<"element" | "layout">("element");
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<string>();
  const list = useQuery({
    queryKey: ["runtime-design-contracts", identity, kind, offset],
    queryFn: async ({ signal }) =>
      pageSchema.parse(
        await runtimeRead(
          "application.runtime.definition.contracts",
          { kind, offset },
          signal,
        ),
      ),
    retry: false,
  });
  const detail = useQuery({
    queryKey: ["runtime-design-contract", identity, kind, selected],
    enabled: !!selected,
    queryFn: async ({ signal }) =>
      detailSchema.parse(
        await runtimeRead(
          "application.runtime.definition.contracts",
          { kind, name: selected },
          signal,
        ),
      ),
    retry: false,
  });

  return (
    <section
      className="design-contracts"
      aria-labelledby="runtime-contracts-heading"
    >
      <h2 id="runtime-contracts-heading" className="design-kicker">
        {t("contracts.heading")}
      </h2>
      <p className="design-tab-hint">{t("design.contractsHint")}</p>
      <label className="flex flex-wrap items-center gap-2">
        {t("contracts.kind")}
        <NativeSelect
          value={kind}
          onChange={(event) => {
            setKind(event.target.value === "layout" ? "layout" : "element");
            setSelected(undefined);
            setOffset(0);
          }}
        >
          <NativeSelectOption value="element">
            {t("contracts.elements")}
          </NativeSelectOption>
          <NativeSelectOption value="layout">
            {t("contracts.layouts")}
          </NativeSelectOption>
        </NativeSelect>
      </label>
      {list.isPending && <Loading />}
      {list.isError && <ErrorBanner error={list.error} />}
      {list.data && (
        <>
          <div className="design-contract-list">
            {list.data.names.map((name) => (
              <Button
                key={name}
                type="button"
                size="sm"
                variant={selected === name ? "default" : "outline"}
                aria-pressed={selected === name}
                onClick={() => setSelected(name)}
              >
                {name}
              </Button>
            ))}
          </div>
          <PageControls
            className="justify-start"
            previous={{
              label: t("contracts.previous"),
              disabled: offset === 0,
              onClick: () => setOffset(Math.max(0, offset - 50)),
            }}
            next={{
              label: t("contracts.next"),
              disabled: !list.data.hasMore,
              onClick: () => setOffset(list.data.nextOffset),
            }}
          />
        </>
      )}
      {detail.isPending && selected && <Loading />}
      {detail.isError && <ErrorBanner error={detail.error} />}
      {detail.data && (
        <div className="design-contract-detail">
          <h3>
            {`${detail.data.contract.name}@${detail.data.contract.version}`}
          </h3>
          <p>{detail.data.contract.description}</p>
          <dl className="design-facts">
            <div>
              <dt>{t("contracts.events")}</dt>
              <dd>{detail.data.contract.events.join(", ") || "—"}</dd>
            </div>
            <div>
              <dt>{t("contracts.slots")}</dt>
              <dd>{detail.data.contract.slots.join(", ") || "—"}</dd>
            </div>
            <div>
              <dt>{t("contracts.binding")}</dt>
              <dd>{detail.data.contract.binding || "—"}</dd>
            </div>
            <div>
              <dt>{t("contracts.readOnly")}</dt>
              <dd>{detail.data.contract.readOnly}</dd>
            </div>
          </dl>
          <Collapsible className="design-definition">
            <CollapsibleTrigger className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-ring">
              {t("contracts.properties")}
            </CollapsibleTrigger>
            <CollapsibleContent keepMounted>
              <pre>{detail.data.contract.propsSchema}</pre>
            </CollapsibleContent>
          </Collapsible>
          {detail.data.contract.example && (
            <Collapsible className="design-definition">
              <CollapsibleTrigger className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-ring">
                {t("contracts.example")}
              </CollapsibleTrigger>
              <CollapsibleContent keepMounted>
                <pre>{detail.data.contract.example}</pre>
              </CollapsibleContent>
            </Collapsible>
          )}
        </div>
      )}
    </section>
  );
}
