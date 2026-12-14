const { spawnSync } = require("node:child_process");
const { mkdtempSync, rmSync } = require("node:fs");
const { tmpdir } = require("node:os");
const { join } = require("node:path");
const assert = require("node:assert/strict");

// Synthetic staged blobs only. Keep both the real index and object store untouched.
const temp = mkdtempSync(join(tmpdir(), "marketplace-scan-"));
const env = { ...process.env, GIT_INDEX_FILE: join(temp, "index"), GIT_OBJECT_DIRECTORY: temp };
const git = (args, input) => {
  const result = spawnSync("git", args, { env, input, encoding: "utf8" });
  assert.equal(result.status, 0, "test index setup failed");
  return result.stdout.trim();
};
function check(path, data, blocked) {
  git(["read-tree", "--empty"]);
  const oid = git(["hash-object", "-w", "--stdin"], data);
  git(["update-index", "--add", "--cacheinfo", "100644," + oid + "," + path]);
  const result = spawnSync(process.execPath, [join(__dirname, "check-secrets.cjs")], { env, encoding: "utf8" });
  assert.equal(result.status, blocked ? 1 : 0, "unexpected scan outcome for " + path);
  assert.equal(result.stdout, "");
  assert.ok(!result.stderr.includes("synthetic"), "scanner echoed input");
}
try {
  const marker = "synthetic" + "0".repeat(12);
  const uri = "postgres" + "ql://test:" + marker + "@example.invalid/db";
  check(".env.example", "DATABASE_URL" + "=\n", false);
  check("backend/.env.production", "empty", true);
  check("notes.md", uri, true);
  check("notes.txt", Buffer.from(uri, "utf16le"), true);
  check("example.ts", "rnd_" + marker, true);
  check("backend/auth_sessions_test.go", JSON.stringify({password: marker.slice(0,12)}), true);
  check("config.js", "VITE_" + "TOKEN=" + marker, true);
} finally {
  rmSync(temp, { recursive: true, force: true });
}
