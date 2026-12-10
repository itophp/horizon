import type {
  RuntimeApplicationV2,
  RuntimeBootstrap,
} from "@/api/generated/runtime";

export function runtimeNavigationFixture(
  applications: readonly RuntimeApplicationV2[],
): RuntimeBootstrap {
  return {
    items: [],
    routes: applications.flatMap((application) =>
      (application.protocol?.pages ?? []).map((page) => ({
        applicationId: application.id,
        pageId: page.id,
        route: page.route,
        titleKey: page.titleKey,
        title: application.messages?.find(
          (message) => message.key === page.titleKey,
        ),
      })),
    ),
  };
}
