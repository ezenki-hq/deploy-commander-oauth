import assert from "node:assert/strict";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import test from "node:test";

test("Prettier check rejects a deliberately unformatted source file", async () => {
  const directory = await mkdtemp(join(tmpdir(), "oauth-manager-format-"));
  const file = join(directory, "input.ts");
  await writeFile(file, "const answer={value:42};\n");

  const result = spawnSync("npx", ["prettier", "--check", file], {
    encoding: "utf8",
  });

  await rm(directory, { recursive: true, force: true });
  assert.notEqual(result.status, 0, result.stdout + result.stderr);
});
