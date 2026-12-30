import { approvalFrontendPlugin } from "@/features/approval/plugin";
import { attendanceFrontendPlugin } from "@/features/attendance/plugin";
import { hrFrontendPlugin } from "@/features/hr/plugin";
import { digitalEmployeesPlugin } from "@/features/digitalemployees/plugin";
import { projectFrontendPlugin } from "@/features/projects/plugin";
import { wecomFrontendPlugin } from "@/features/wecom/plugin";
import { registerFrontendPlugins } from "./registry";

export const frontendExtensions = registerFrontendPlugins([
  approvalFrontendPlugin,
  attendanceFrontendPlugin,
  hrFrontendPlugin,
  projectFrontendPlugin,
  wecomFrontendPlugin,
  digitalEmployeesPlugin,
]);
