import {
  scopedPermissionModule,
  type FrontendPlugin,
} from "@/app/plugins/registry";
import en from "@/i18n/locales/en/digitalEmployees.json";
import zhCN from "@/i18n/locales/zh-CN/digitalEmployees.json";

const employeeModule = (name: string) =>
  scopedPermissionModule("digitalemployees", name);

export const digitalEmployeesPlugin: FrontendPlugin = {
  id: "com.horizon.digitalemployees",
  routes: [],
  menus: [],
  translations: {
    en: { digitalEmployees: en },
    "zh-CN": { digitalEmployees: zhCN },
  },
  permissionModules: {
    digitalemployees: "digitalEmployees:title",
    [employeeModule("post")]: "digitalEmployees:work.employees",
    [employeeModule("run")]: "digitalEmployees:work.runs",
    [employeeModule("draft")]: "digitalEmployees:work.draft",
    [employeeModule("agent")]: "digitalEmployees:work.mode",
    [employeeModule("source")]: "digitalEmployees:work.step.sense",
    [employeeModule("task")]: "digitalEmployees:work.review",
  },
  permissionActions: {
    "digitalEmployee.post.list": "digitalEmployees:work.employees",
    "digitalEmployee.post.get": "digitalEmployees:work.setup",
    "digitalEmployee.post.create": "digitalEmployees:work.assistantCreate",
    "digitalEmployee.post.save": "digitalEmployees:work.save",
    "digitalEmployee.post.enable": "digitalEmployees:work.actions.enable",
    "digitalEmployee.post.pause": "digitalEmployees:work.actions.pause",
    "digitalEmployee.run.list": "digitalEmployees:work.runs",
    "digitalEmployee.run.get": "digitalEmployees:work.detail",
    "digitalEmployee.run.start": "digitalEmployees:work.actions.manual",
    "digitalEmployee.draft.get": "digitalEmployees:work.draft",
    "digitalEmployee.draft.review": "digitalEmployees:work.review",
    "digitalEmployee.agent.list": "digitalEmployees:work.team.available",
    "digitalEmployee.post.remove": "digitalEmployees:work.actions.remove",
    "digitalEmployee.source.list": "digitalEmployees:work.source",
    "digitalEmployee.task.complete": "digitalEmployees:work.complete",
  },
};
