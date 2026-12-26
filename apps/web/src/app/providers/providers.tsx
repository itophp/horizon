import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { I18nextProvider } from "react-i18next";
import type { PropsWithChildren } from "react";
import { ThemeProvider } from "./theme";
import { i18n } from "@/i18n";
const client = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, staleTime: 30000 },
    mutations: { retry: false },
  },
});
if (import.meta.hot) {
  const hot = import.meta.hot;
  const refresh = () => void client.invalidateQueries();
  hot.on("horizon:api-ready", refresh);
  hot.dispose(() => hot.off("horizon:api-ready", refresh));
}
export function Providers({ children }: PropsWithChildren) {
  return (
    <I18nextProvider i18n={i18n}>
      <ThemeProvider>
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      </ThemeProvider>
    </I18nextProvider>
  );
}
