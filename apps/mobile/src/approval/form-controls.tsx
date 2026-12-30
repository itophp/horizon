import { useContext, type ComponentProps } from "react";
import { ChevronDown, ImagePlus, Paperclip, Sparkles } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { Input as TextInput } from "@/components/ui/input";
import { Label as FieldLabel } from "@/components/ui/label";
import { Sheet, SheetTrigger } from "@/components/ui/sheet";
import { MobilePanel } from "../ui/panel";
import { RuntimeRouteParams } from "@/features/application-runtime/route-params";

// Keep the original file input, accept filter and upload callback. The entire
// visible action is the system picker target, including for keyboard input.
export function Input({
  type,
  placeholder,
  ...props
}: ComponentProps<typeof TextInput>) {
  const { t } = useTranslation("mobile");
  if (type === "file") {
    const image = props.accept === "image/*";
    return (
      <span className="mobile-attachment">
        <TextInput type="file" {...props} />
        <span aria-hidden>
          {image ? <ImagePlus /> : <Paperclip />}
          {t(image ? "attachImage" : "attachFile")}
        </span>
      </span>
    );
  }
  return (
    <TextInput
      type={type}
      {...props}
      placeholder={
        placeholder || (!props.readOnly ? t("enterValue") : undefined)
      }
    />
  );
}

// The brief is optional when a template was already picked. Its textarea
// stays mounted when collapsed so a pending suggestion is never discarded.
export function Label(props: ComponentProps<typeof FieldLabel>) {
  const { t } = useTranslation("mobile");
  const { versionId } = useContext(RuntimeRouteParams);
  if (!versionId || versionId === "suggest") return <FieldLabel {...props} />;
  return (
    <Collapsible className="mobile-brief">
      <CollapsibleTrigger type="button">
        <Sparkles aria-hidden />
        {t("smartFill")}
        <ChevronDown aria-hidden />
      </CollapsibleTrigger>
      <CollapsibleContent keepMounted>
        <FieldLabel {...props} />
      </CollapsibleContent>
    </Collapsible>
  );
}

// DepartmentPicker still owns the authorized tree, search and selection.
// Its popup uses the mobile sheet's focus management and safe-area layout.
export const Popover = Sheet;
export const PopoverTrigger = SheetTrigger;
export function PopoverContent({
  children,
  "aria-label": label,
}: Pick<ComponentProps<typeof MobilePanel>, "children"> & {
  "aria-label": string;
}) {
  return (
    <MobilePanel title={label} size="list" className="department-sheet">
      {children}
    </MobilePanel>
  );
}
