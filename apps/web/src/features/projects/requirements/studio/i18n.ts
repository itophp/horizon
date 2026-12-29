import { useTranslation } from "react-i18next";
import type { StudioKey } from "./labels";
export function useStudio() {
  const { t } = useTranslation("projects", { keyPrefix: "studio" });
  return (key: StudioKey, params?: Record<string, string | number>) =>
    t(key, params);
}
