import { studioLabels } from "./requirements/studio/labels";
import en from "@/i18n/locales/en/projects.json";
import zhCN from "@/i18n/locales/zh-CN/projects.json";
import { gridZh, gridEn } from "./requirements/grid-translations";
import { graphZh, graphEn } from "./requirements/graph-translations";
import { reqZh, reqEn } from "./requirements/translations";
import {
  architectureZh,
  architectureEn,
} from "./requirements/architecture-translations";
import { reviewZh, reviewEn } from "./requirements/review-translations";

// Kept separate from page imports so i18n initialization has no React cycle.
export const projectTranslations = {
  en: {
    projects: {
      ...en,
      studio: studioLabels(1),
      grid: gridEn,
      graph: graphEn,
      req: reqEn,
      architecture: architectureEn,
      review: reviewEn,
    },
  },
  "zh-CN": {
    projects: {
      ...zhCN,
      studio: studioLabels(0),
      grid: gridZh,
      graph: graphZh,
      req: reqZh,
      architecture: architectureZh,
      review: reviewZh,
    },
  },
};
