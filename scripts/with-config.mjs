import { existsSync } from "node:fs";
import { constants } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { runHorizon } from "./horizon-cli.mjs";

const root = fileURLToPath(new URL("../", import.meta.url));
const binary = join(
  root,
  process.platform === "win32" ? "horizon-cli.exe" : "horizon-cli",
);
if (!process.env.HORIZON_CLI_EXECUTABLE && existsSync(binary)) {
  process.env.HORIZON_CLI_EXECUTABLE = binary;
}

try {
  const result = runHorizon(root, process.argv.slice(2), "inherit");
  if (result.signal) {
    process.exitCode = 128 + (constants.signals[result.signal] ?? 1);
    if (process.platform !== "win32") {
      process.kill(process.pid, result.signal);
    }
  } else {
    process.exitCode = result.status ?? 1;
  }
} catch (error) {
  console.error(`horizon-cli: ${error.message}`);
  process.exitCode = 1;
}
