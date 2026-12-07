// Agent usage is reached from the AI workbench or Agent settings.
export function isConsoleMenuRoute(route: string): boolean {
  return route !== "/ai/usage";
}
