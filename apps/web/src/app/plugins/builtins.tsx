import { approvalFrontendPlugin } from "@/features/approval/plugin";
import { hrFrontendPlugin } from "@/features/hr/plugin";
import { projectFrontendPlugin } from "@/features/projects/plugin";
import { wecomFrontendPlugin } from "@/features/wecom/plugin";
import { registerFrontendPlugins } from "./registry";

export const frontendExtensions = registerFrontendPlugins([
  approvalFrontendPlugin,
  hrFrontendPlugin,
  projectFrontendPlugin,
  wecomFrontendPlugin,
]);
