import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";

const root = fileURLToPath(new URL("../", import.meta.url));
const usage =
  "Usage: check-change-scope [--staged | --base <ref>] [--allow-foundation]";

function git(...args) {
  return execFileSync("git", args, {
    cwd: root,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });
}

function changedFoundationPaths({ staged, base }) {
  const foundation = ["--", ":(top,literal)foundation"];
  // Treat a rename as a deletion and an addition to check both endpoints.
  const diff = (...args) =>
    git(
      "diff",
      "--no-ext-diff",
      "--name-only",
      "--no-renames",
      "-z",
      ...args,
      ...foundation,
    );
  if (base !== undefined) {
    const commit = git(
      "rev-parse",
      "--verify",
      "--end-of-options",
      `${base}^{commit}`,
    ).trim();
    return diff("--merge-base", commit, "HEAD");
  }

  const indexed = diff("--cached", "HEAD");
  if (staged) return indexed;
  return (
    indexed +
    diff() +
    git("ls-files", "--others", "--exclude-standard", "-z", ...foundation)
  );
}

try {
  const { values } = parseArgs({
    options: {
      staged: { type: "boolean" },
      base: { type: "string" },
      "allow-foundation": { type: "boolean" },
      help: { type: "boolean", short: "h" },
    },
  });
  if (values.help) {
    console.log(usage);
  } else {
    if (values.staged && values.base !== undefined) throw new Error(usage);
    const paths = [
      ...new Set(changedFoundationPaths(values).split("\0").filter(Boolean)),
    ].sort();
    if (paths.length === 0) {
      console.log("Change scope verified: no foundation/ changes.");
    } else {
      const list = paths.map((path) => `  ${JSON.stringify(path)}`).join("\n");
      if (values["allow-foundation"]) {
        console.log(
          `Foundation changes checked with explicit authorization declared:\n${list}`,
        );
      } else {
        console.error(
          `Foundation changes require explicit user authorization:\n${list}`,
        );
        process.exitCode = 1;
      }
    }
  }
} catch (error) {
  const diagnostic = error.stderr?.trim() || error.message;
  console.error(`Change scope verification failed: ${diagnostic}`);
  process.exitCode = 1;
}
