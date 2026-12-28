import { useMemo, type ReactNode } from "react";
import { I18nextProvider, useTranslation } from "react-i18next";
import type { RuntimeApplicationV2 } from "@/api/generated/runtime";

// A preview and a published page may share keys with different values.
// Neither should add tenant-owned text to the global translation store.
export function ApplicationMessages({
  application,
  children,
}: {
  application: RuntimeApplicationV2;
  children: ReactNode;
}) {
  const { i18n } = useTranslation();
  const language = i18n.language;
  const scoped = useMemo(() => {
    if (!application.messages?.length) return;
    const instance = i18n.cloneInstance({
      forkResourceStore: true,
      lng: language,
      initAsync: false,
    });
    const namespace = application.id + "_local";
    for (const message of application.messages) {
      if (!message.key.startsWith(namespace + ":")) continue;
      const key = message.key.slice(namespace.length + 1);
      instance.addResource("en", namespace, key, message.en);
      instance.addResource("zh-CN", namespace, key, message.zhCN);
    }
    return instance;
  }, [application.id, application.messages, i18n, language]);
  return scoped ? (
    <I18nextProvider i18n={scoped}>{children}</I18nextProvider>
  ) : (
    <>{children}</>
  );
}
