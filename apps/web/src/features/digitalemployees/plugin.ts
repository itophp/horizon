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
    [employeeModule("aiva")]: "digitalEmployees:work.aiva.role",
    [employeeModule("employee")]: "digitalEmployees:employee.title",
    [employeeModule("duty")]: "digitalEmployees:duty.title",
    [employeeModule("signal")]: "digitalEmployees:signal.title",
    [employeeModule("item")]: "digitalEmployees:item.title",
    [employeeModule("record")]: "digitalEmployees:record.title",
    [employeeModule("task")]: "digitalEmployees:task.title",
    [employeeModule("receipt")]: "digitalEmployees:receipt.title",
    [employeeModule("automation")]: "digitalEmployees:automation.title",
  },
  permissionActions: {
    "digitalEmployee.post.list": "digitalEmployees:work.employees",
    "digitalEmployee.post.get": "digitalEmployees:work.setup",
    "digitalEmployee.post.save": "digitalEmployees:work.save",
    "digitalEmployee.post.enable": "digitalEmployees:work.actions.enable",
    "digitalEmployee.post.pause": "digitalEmployees:work.actions.pause",
    "digitalEmployee.run.list": "digitalEmployees:work.runs",
    "digitalEmployee.run.get": "digitalEmployees:work.detail",
    "digitalEmployee.run.start": "digitalEmployees:work.actions.manual",
    "digitalEmployee.draft.get": "digitalEmployees:work.draft",
    "digitalEmployee.draft.review": "digitalEmployees:work.review",
    "digitalEmployee.agent.list": "digitalEmployees:work.team.available",
    "digitalEmployee.aiva.ask": "digitalEmployees:work.aiva.send",
    "digitalEmployee.employee.create": "digitalEmployees:employee.create",
    "digitalEmployee.employee.get": "digitalEmployees:employee.get",
    "digitalEmployee.employee.update": "digitalEmployees:employee.edit",
    "digitalEmployee.duty.publish": "digitalEmployees:duty.publish",
    "digitalEmployee.duty.enable": "digitalEmployees:duty.enable",
    "digitalEmployee.duty.pause": "digitalEmployees:duty.pause",
    "digitalEmployee.signal.receive": "digitalEmployees:signal.title",
    "digitalEmployee.task.take": "digitalEmployees:task.take",
    "digitalEmployee.task.release": "digitalEmployees:task.release",
    "digitalEmployee.task.file": "digitalEmployees:task.file",
    "digitalEmployee.task.complete": "digitalEmployees:task.complete",
    "digitalEmployee.task.decline": "digitalEmployees:task.decline",
    "digitalEmployee.task.targets": "digitalEmployees:task.targets",
    "digitalEmployee.task.forward": "digitalEmployees:task.forward",
    "digitalEmployee.automation.approve": "digitalEmployees:automation.approve",
    "digitalEmployee.automation.revoke": "digitalEmployees:automation.revoke",
  },
};
