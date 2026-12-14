const { execFileSync } = require("node:child_process");
const git = (...args) => execFileSync("git", args, { stdio: ["ignore", "pipe", "ignore"], maxBuffer: 64 * 1024 * 1024 });
const privateFile = /(^|\/)([^/]*\.env(\..*)?|\.pgpass|[^/]*\.(pem|key|p12|pfx|exe~?|zip|rar|log))$/i;
const { createHash } = require("node:crypto");
// Only existing synthetic login fixtures qualify, never arbitrary short passwords.
const fixtureDigests = new Set([
  "008c70392e3abfbd0fa47bbc2ed96aa99bd49e159727fcba0f2e6abeb3a9d601",
  "0e446a2ed7ffd3b5a420d0149f461d1e2936f5442eaffb46464e7e733018ac88",
  "11f4ee44745044115dc76706fa7899655ffd1a9c327994ac3f826e65ea296d05"
]);
const patterns = [
  /[a-z][\w+.-]*:\/\/[^\s/@:]+:[^\s/@]+@/i,
  /-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----/,
  /\b(?:gh[pousr]_\w{30,}|github_pat_\w{40,}|AKIA[A-Z0-9]{16}|sk-[\w-]{25,})/,
  /\b(?:\w+_)?(?:PASSWORD|PASSWD|SECRET|API_KEY|TOKEN|KEY_ENCRYPTION_KEY|DATABASE_URL)["']?\s*(?:=|:(?!\?))\s*(?!\[System\.)["']?[^\s"'<>$\x60{]+/,
  /(?<!-)\b(?:\w+_)?(?:password|passwd|secret|api_key|token|key_encryption_key|database_url)["']?\s*[:=]\s*["'][^\s"'<>$\x60{]{8,}/i,
  /\brnd_[a-zA-Z0-9_-]{20,}/,
  /\bVITE_\w*(?:PASSWORD|SECRET|TOKEN|DATABASE_URL|PRIVATE_KEY|KEY_ENCRYPTION_KEY)\s*=/i
];

try {
  const files = git("ls-files", "-s", "-z").toString().split("\0").filter(Boolean);
  for (const entry of files) {
    const [meta, ...parts] = entry.split("\t");
    const path = parts.join("\t");
    if (path !== ".env.example" && privateFile.test(path)) throw Error();
    const data = git("cat-file", "blob", meta.split(" ")[1]).toString("utf8");
    for (const line of data.replaceAll("\0", "").split(/\r?\n/)) {
      if (patterns.some((re, index) => {
        // Keep scanning the rest of the line, including additional assignments.
        if (index === 4 && /^backend\/auth_(sessions|rate_limit)_test\.go$/.test(path)) {
          return re.test(line.replace(/"password":"([^"]+)"/g, (pair, value) =>
            fixtureDigests.has(createHash("sha256").update(value).digest("hex")) ? "" : pair));
        }
        return re.test(line);
      })) {
        console.error("Potential secret detected. Check the staged snapshot privately.");
        process.exit(1);
      }
    }
  }
} catch {
  console.error("Sensitive file or incomplete scan. Commit blocked.");
  process.exit(1);
}
