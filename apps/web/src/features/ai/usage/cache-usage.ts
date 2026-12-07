type CacheUsage = {
  cachedTokens?: number;
  uncachedTokens?: number;
  cacheRate?: number;
};

export function requestCacheUsage({
  inputTokens,
  cachedTokens,
}: {
  inputTokens?: number;
  cachedTokens?: number;
}): Omit<CacheUsage, "cachedTokens"> {
  if (
    inputTokens === undefined ||
    cachedTokens === undefined ||
    cachedTokens < 0 ||
    cachedTokens > inputTokens
  ) {
    return {};
  }
  return {
    uncachedTokens: inputTokens - cachedTokens,
    cacheRate: inputTokens > 0 ? cachedTokens / inputTokens : undefined,
  };
}

export function usageRateFormat(locale: string | undefined) {
  return new Intl.NumberFormat(locale, {
    style: "percent",
    maximumFractionDigits: 1,
  });
}
export function cacheUsageColumns(
  token: (value?: number) => string,
  rate: (value?: number) => string,
) {
  return [
    { field: "cached", cell: (row: CacheUsage) => token(row.cachedTokens) },
    { field: "uncached", cell: (row: CacheUsage) => token(row.uncachedTokens) },
    { field: "cacheRate", cell: (row: CacheUsage) => rate(row.cacheRate) },
  ];
}
