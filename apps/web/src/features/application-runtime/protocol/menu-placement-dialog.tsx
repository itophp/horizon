import { useTranslation } from "react-i18next";
import { Check, X } from "lucide-react";
import { Controller, useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import type { RuntimeMenuPosition } from "@/api/generated/runtime";
import type { PlacementEdit } from "./menu-placement-model";

const name = z.string().trim().min(1).max(200);
const order = z.number().int().min(0).max(1000000);
const schema = z.object({
  domainZh: name,
  domainEn: name,
  domainOrder: order,
  icon: z.string().min(1),
  groupZh: name,
  groupEn: name,
  groupOrder: order,
});
const icons = [
  "boxes",
  "dashboard",
  "users",
  "network",
  "mail",
  "sparkles",
  "book-open",
  "settings",
  "shield",
] as const;

export function MenuPlacementDialog({
  edit,
  close,
  apply,
}: {
  edit: PlacementEdit;
  close: () => void;
  apply: (position: RuntimeMenuPosition) => void;
}) {
  const { t } = useTranslation("governance");
  const p = edit.row.position;
  const newDomain = edit.kind === "domain";
  const creating = edit.kind !== "edit";
  const {
    register,
    handleSubmit,
    control,
    formState: { errors },
  } = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      domainZh: newDomain
        ? ""
        : p.domainLabel.zhCN || t(p.domainLabel.key, { lng: "zh-CN" }),
      domainEn: newDomain
        ? ""
        : p.domainLabel.en || t(p.domainLabel.key, { lng: "en" }),
      domainOrder: p.domainOrder,
      icon: newDomain ? "boxes" : p.domainIcon,
      groupZh: creating ? "" : p.groupLabel.zhCN,
      groupEn: creating ? "" : p.groupLabel.en,
      groupOrder: p.groupOrder,
    },
  });
  const submit = handleSubmit((values) => {
    apply({
      ...p,
      domain: newDomain ? "custom-" + crypto.randomUUID() : p.domain,
      domainLabel:
        edit.kind === "group"
          ? p.domainLabel
          : { ...p.domainLabel, zhCN: values.domainZh, en: values.domainEn },
      domainIcon: values.icon,
      domainOrder: values.domainOrder,
      group: creating ? "custom-" + crypto.randomUUID() : p.group,
      groupLabel: { ...p.groupLabel, zhCN: values.groupZh, en: values.groupEn },
      groupOrder: values.groupOrder,
    });
  });
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t(`placement.${edit.kind}`)}</DialogTitle>
          <DialogDescription>
            {t(creating ? "placement.moveHint" : "placement.editHint")}
          </DialogDescription>
        </DialogHeader>
        <form className="grid gap-4" onSubmit={submit}>
          {edit.kind !== "group" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <Label className="grid">
                {t("placement.domainZh")}
                <Input {...register("domainZh")} required maxLength={200} />
              </Label>
              <Label className="grid">
                {t("placement.domainEn")}
                <Input {...register("domainEn")} required maxLength={200} />
              </Label>
              <Label className="grid">
                {t("placement.domainOrder")}
                <Input
                  type="number"
                  required
                  min={0}
                  max={1000000}
                  {...register("domainOrder", { valueAsNumber: true })}
                />
              </Label>
              <Controller
                name="icon"
                control={control}
                render={({ field }) => (
                  <div className="grid gap-2 text-sm font-medium">
                    {t("placement.icon")}
                    <ChoiceSelect
                      value={field.value}
                      aria-label={t("placement.icon")}
                      className="w-full"
                      onChange={field.onChange}
                      options={icons.map((value) => ({
                        value,
                        label: t(`placement.icons.${value}`),
                      }))}
                    />
                  </div>
                )}
              />
            </div>
          )}
          <div className="grid gap-3 sm:grid-cols-2">
            <Label className="grid">
              {t("placement.groupZh")}
              <Input {...register("groupZh")} required maxLength={200} />
            </Label>
            <Label className="grid">
              {t("placement.groupEn")}
              <Input {...register("groupEn")} required maxLength={200} />
            </Label>
            <Label className="grid">
              {t("placement.groupOrder")}
              <Input
                type="number"
                required
                min={0}
                max={1000000}
                {...register("groupOrder", { valueAsNumber: true })}
              />
            </Label>
          </div>
          {Object.keys(errors).length > 0 && (
            <p role="alert" className="text-sm text-destructive">
              {t("placement.invalid")}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close}>
              <X />
              {t("placement.cancel")}
            </Button>
            <Button type="submit">
              <Check />
              {t("placement.preview")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
