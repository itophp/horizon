import { fileURLToPath } from "node:url";

import { runHorizon } from "./horizon-cli.mjs";

const root = fileURLToPath(new URL("../", import.meta.url));

try {
  const result = runHorizon(root, ["check-rule-inventory"], "inherit");
  if (result.signal) console.error(`Horizon CLI stopped by ${result.signal}`);
  process.exitCode = result.status ?? 1;
} catch (error) {
  console.error(`Agent rule verification failed: ${error.message}`);
  process.exitCode = 1;
}
