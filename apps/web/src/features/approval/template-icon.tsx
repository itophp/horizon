import {
  BriefcaseBusiness,
  CalendarDays,
  ClipboardCheck,
  Clock,
  FileText,
  Package,
  Plane,
  Receipt,
  Users,
  Wallet,
} from "lucide-react";
import type { Design } from "./design";

const blue = "text-sky-600 dark:text-sky-400";
const gold = "text-amber-600 dark:text-amber-400";
const green = "text-teal-600 dark:text-teal-400";
const icons = {
  clipboard: [ClipboardCheck, blue],
  clock: [Clock, blue],
  calendar: [CalendarDays, gold],
  briefcase: [BriefcaseBusiness, blue],
  receipt: [Receipt, gold],
  wallet: [Wallet, gold],
  plane: [Plane, blue],
  package: [Package, green],
  file: [FileText, blue],
  users: [Users, green],
} as const;

export function TemplateIcon({
  name = "clipboard",
}: {
  name?: Design["icon"];
}) {
  const [Icon, color] = icons[name];
  return <Icon aria-hidden="true" className={`size-5 shrink-0 ${color}`} />;
}
