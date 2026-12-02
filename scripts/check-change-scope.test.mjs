import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

function repository(t) {
  const root = mkdtempSync(join(tmpdir(), "horizon-change-scope-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const git = (...args) =>
    execFileSync("git", args, { cwd: root, encoding: "utf8" }).trim();
  const write = (path, content) => writeFileSync(join(root, path), content);
  const commit = () =>
    git(
      "-c",
      "user.name=Horizon Tests",
      "-c",
      "user.email=test@example.test",
      "commit",
      "--no-gpg-sign",
      "-qm",
      "Fixture",
    );
  git("init", "-q");
  for (const dir of ["foundation", "applications", "scripts"])
    mkdirSync(join(root, dir));
  write("foundation/kept.go", "original\n");
  write("applications/business.go", "app\n");
  write(".gitignore", "foundation/ignored.go\n");
  git("add", ".");
  commit();

  const script = join(root, "scripts/check-change-scope.mjs");
  copyFileSync(new URL("./check-change-scope.mjs", import.meta.url), script);
  function check(...args) {
    const result = spawnSync(process.execPath, [script, ...args], {
      cwd: tmpdir(),
      encoding: "utf8",
    });
    assert.ifError(result.error);
    assert.equal(result.signal, null);
    return result;
  }
  return { git, write, commit, check };
}

test("permits application-only changes and ignores untracked Git-ignored files", (t) => {
  const repo = repository(t);
  repo.write("applications/business.go", "changed\n");
  repo.write("foundation/ignored.go", "ignored\n");
  const result = repo.check();
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /no foundation\/ changes/);
});

test("blocks staged and unstaged foundation changes, including new files", (t) => {
  const repo = repository(t);
  repo.write("foundation/kept.go", "staged\n");
  repo.git("add", "foundation/kept.go");
  repo.write("foundation/kept.go", "original\n");
  repo.write("foundation/new file.go", "untracked\n");

  const result = repo.check();
  assert.equal(result.status, 1);
  assert.match(result.stderr, /foundation\/kept\.go/);
  assert.match(result.stderr, /foundation\/new file\.go/);
  const staged = repo.check("--staged");
  assert.equal(staged.status, 1);
  assert.match(staged.stderr, /foundation\/kept\.go/);
  assert.doesNotMatch(staged.stderr, /new file/);

  const authorized = repo.check("--staged", "--allow-foundation");
  assert.equal(authorized.status, 0, authorized.stderr);
  assert.match(authorized.stdout, /foundation\/kept\.go/);
});

test("checks both endpoints of committed renames and rejects invalid ranges", (t) => {
  const repo = repository(t);
  const base = repo.git("rev-parse", "HEAD");
  repo.git("mv", "foundation/kept.go", "applications/moved.go");
  repo.git("mv", "applications/business.go", "foundation/moved.go");
  repo.commit();
  repo.write("foundation/uncommitted.go", "uncommitted\n");

  const result = repo.check("--base", base);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /foundation\/kept\.go/);
  assert.match(result.stderr, /foundation\/moved\.go/);
  assert.doesNotMatch(result.stderr, /uncommitted/);
  assert.equal(repo.check("--staged", "--base", base).status, 1);
  const invalid = repo.check("--base", "no-such-ref", "--allow-foundation");
  assert.equal(invalid.status, 1);
  assert.match(invalid.stderr, /verification failed/);
});
