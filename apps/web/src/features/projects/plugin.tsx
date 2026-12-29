import { projectTranslations } from "./translations";
import "./project-detail.css";
import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";

// Module ids of the project capabilities (project.<module>.<action>). They are
// scoped to the application because ids such as `plan` and `task` also name
// modules of other applications (execution plans, automation tasks).
const projectsModule = (module: string) =>
  scopedPermissionModule("projects", module);

export const projectFrontendPlugin: FrontendPlugin = {
  id: "com.horizon.projects",
  routes: [],
  menus: [],
  translations: projectTranslations,
  permissionModules: {
    // The application label, and the module of capabilities named projects.<action>.
    projects: "projects:heading",
    [projectsModule("project")]: "projects:permissionModules.project",
    [projectsModule("plan")]: "projects:tabs.plans",
    [projectsModule("requirement")]: "projects:tabs.requirements",
    [projectsModule("task")]: "projects:tabs.tasks",
    [projectsModule("member")]: "projects:tabs.members",
    [projectsModule("import")]: "projects:permissionModules.import",
  },
  permissionActions: {
    // Whole-capability label overrides; the tree otherwise composes the label
    // from the module and action segments.
    "project.update": "projects:permission.write",
    "project.status.change": "projects:permission.admin",
  },
};
