// Syntax check for OpenCode plugins (.opencode/plugins/*.ts).
// Uses Node 24+ built-in TypeScript type stripping: `node --check <file>` parses the file
// without executing it and without resolving imports, so no extra dependencies are needed.
// Usage: node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

function expandArgument(argument) {
  argument = argument.replace(/\\/g, "/");
  if (!/[?*]/.test(argument)) return [argument];

  // Windows shells commonly pass `*.ts` literally to Node. Expand simple globs shell-independently.
  const slash = argument.lastIndexOf("/");
  const directory = slash >= 0 ? argument.slice(0, slash) || "." : ".";
  const pattern = slash >= 0 ? argument.slice(slash + 1) : argument;
  const escaped = pattern
    .replace(/[.+^${}()|[\]\\]/g, "\\$&")
    .replace(/\*/g, ".*")
    .replace(/\?/g, ".");
  const matcher = new RegExp(`^${escaped}$`, "i");

  if (!fs.existsSync(directory) || !fs.statSync(directory).isDirectory())
    return [argument];
  return fs
    .readdirSync(directory, { withFileTypes: true })
    .filter((entry) => entry.isFile() && matcher.test(entry.name))
    .map((entry) => path.join(directory, entry.name));
}

const files = process.argv.slice(2).flatMap(expandArgument);
if (files.length === 0) {
  console.error("usage: node .opencode/plugin-syntax-check.cjs <files...>");
  process.exit(2);
}

// Node >= 23.6 strips TypeScript types by default; Node 22.6+ needs the explicit flag.
const nodeMajor = Number.parseInt(process.versions.node.split(".")[0], 10);
const syntaxArgs = (file) =>
  nodeMajor >= 23
    ? ["--check", file]
    : ["--experimental-strip-types", "--check", file];

let failed = false;
for (const file of files) {
  const result = spawnSync(process.execPath, syntaxArgs(file), {
    encoding: "utf8",
  });
  if (result.status === 0) {
    console.log(`OK ${path.basename(file)}`);
    continue;
  }
  failed = true;
  console.log(`FAIL ${path.basename(file)}`);
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  for (const line of output.split(/\r?\n/).slice(0, 20))
    console.log(`  ${line}`);
}
process.exit(failed ? 1 : 0);
