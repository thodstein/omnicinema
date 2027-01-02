#!/usr/bin/env node
// Generates omnicinema_update.json and SHA256SUMS.txt for the in-app updater.
// Usage:
//   node scripts/generate_update_manifest.mjs --dist dist --version 0.1.0 --build 2 \
//     --build-seq 2 --tag auto-latest --repo thodstein/omnicinema \
//     [--notes "..."] [--released-at ISO]
// --build is the platform version code used for update comparison (universal
// APKs carry baseBuild + 5000 to outrank split-APK ABI offsets); --build-seq is
// the optional human-readable build sequence stored as `build_number`.
// Mirrors are derived from --mirrors (comma separated templates with {url}) or the
// UPDATE_MIRROR_TEMPLATES env variable, falling back to the built-in public proxy list.
import { createHash, createPrivateKey, sign } from "node:crypto";
import {
  existsSync,
  readdirSync,
  readFileSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { join, resolve } from "node:path";

const DEFAULT_MIRROR_TEMPLATES = [
  "https://gh-proxy.com/{url}",
  "https://ghproxy.net/{url}",
  "https://ghfast.top/{url}",
];

// Asset key in omnicinema_update.json -> file name inside --dist.
const ASSET_FILES = [
  ["android", "OmniCinema-android-universal.apk"],
  ["android_arm64", "OmniCinema-android-arm64-v8a.apk"],
  ["android_armv7", "OmniCinema-android-armeabi-v7a.apk"],
  ["android_tv", "OmniCinema-android-tv.apk"],
  ["android_tv_armv7", "OmniCinema-android-tv-armeabi-v7a.apk"],
  ["windows", "OmniCinema-windows-x64.zip"],
  ["linux", "OmniCinema-linux-x64.tar.gz"],
  ["web", "OmniCinema-web-pwa.zip"],
];

// Optional Windows Inno Setup installer (`OmniCinemaSetup-<version>.exe`).
// Published under the extra asset key `windows_installer`; the portable
// `windows` zip stays in the manifest so older clients keep working.
const WINDOWS_INSTALLER_KEY = "windows_installer";
const WINDOWS_INSTALLER_PATTERN = /^OmniCinemaSetup-.*\.exe$/;

function findWindowsInstaller(distDir, manifestVersion) {
  let names;
  try {
    names = readdirSync(distDir);
  } catch {
    return null;
  }
  const candidates = names
    .filter((name) => WINDOWS_INSTALLER_PATTERN.test(name))
    .filter((name) => {
      try {
        return statSync(join(distDir, name)).isFile();
      } catch {
        return false;
      }
    })
    .sort();
  if (candidates.length === 0) return null;
  const exact = `OmniCinemaSetup-${manifestVersion}.exe`;
  if (candidates.includes(exact)) return exact;
  return candidates[0];
}

function parseArgs(argv) {
  const out = {};
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (!arg.startsWith("--")) continue;
    const key = arg.slice(2);
    const value =
      argv[i + 1] && !argv[i + 1].startsWith("--") ? argv[++i] : "true";
    out[key] = value;
  }
  return out;
}

const args = parseArgs(process.argv.slice(2));
const dist = resolve(args.dist ?? "dist");
const version = (args.version ?? "").trim();
const build = Number.parseInt(args.build ?? "0", 10);
const buildSeqRaw = (args["build-seq"] ?? "").trim();
const buildNumber = buildSeqRaw ? Number.parseInt(buildSeqRaw, 10) : build;
const tag = (args.tag ?? "auto-latest").trim();
const repo = (
  args.repo ??
  process.env.GITHUB_REPOSITORY ??
  "thodstein/omnicinema"
).trim();
const notes = (
  args.notes ?? `OmniCinema ${version} (сборка ${buildNumber})`
).trim();
const channel = (args.channel ?? (tag.startsWith("v") ? "stable" : "beta"))
  .trim()
  .toLowerCase();
if (!["beta", "stable"].includes(channel)) {
  console.error(
    `generate_update_manifest: --channel должен быть beta или stable (получено ${channel})`,
  );
  process.exit(2);
}
const keyId = (
  args["key-id"] ??
  process.env.UPDATE_SIGNING_KEY_ID ??
  "omnicinema-1"
).trim();
const signingKeyRaw = (
  process.env.UPDATE_SIGNING_PRIVATE_KEY ??
  args["signing-key"] ??
  ""
).trim();
const allowUnsigned = args["allow-unsigned"] === "true";
const releasedAt = (
  args["released-at"] ?? new Date().toISOString().replace(/\.\d{3}Z$/, "Z")
).trim();
const mirrorTemplates = (
  args.mirrors ??
  process.env.UPDATE_MIRROR_TEMPLATES ??
  ""
)
  .split(/[\n,]/)
  .map((item) => item.trim())
  .filter(Boolean);
const templates =
  mirrorTemplates.length > 0 ? mirrorTemplates : DEFAULT_MIRROR_TEMPLATES;

if (
  !version ||
  !Number.isFinite(build) ||
  build <= 0 ||
  !Number.isFinite(buildNumber) ||
  buildNumber <= 0
) {
  console.error(
    "generate_update_manifest: нужны --version X.Y.Z и --build N (> 0), --build-seq N (> 0) если указан",
  );
  process.exit(2);
}
if (!existsSync(dist) || !statSync(dist).isDirectory()) {
  console.error(`generate_update_manifest: каталог ${dist} не найден`);
  process.exit(2);
}

const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");

const assets = {};
const checksumLines = [];
const assetEntries = [...ASSET_FILES];
const windowsInstaller = findWindowsInstaller(dist, version);
if (windowsInstaller) {
  assetEntries.push([WINDOWS_INSTALLER_KEY, windowsInstaller]);
}
for (const [key, fileName] of assetEntries) {
  const filePath = join(dist, fileName);
  if (!existsSync(filePath)) continue;
  const data = readFileSync(filePath);
  const primaryUrl = `https://github.com/${repo}/releases/download/${encodeURIComponent(tag)}/${encodeURIComponent(fileName)}`;
  assets[key] = {
    file_name: fileName,
    size: data.length,
    sha256: sha256(data),
    url: primaryUrl,
    mirrors: templates.map((template) =>
      template.replaceAll("{url}", primaryUrl),
    ),
  };
  checksumLines.push(`${sha256(data)}  ${fileName}`);
}

if (Object.keys(assets).length === 0) {
  console.error(
    `generate_update_manifest: в ${dist} нет ни одного известного артефакта (${ASSET_FILES.map(([, f]) => f).join(", ")}, OmniCinemaSetup-*.exe)`,
  );
  process.exit(1);
}

// Deterministic JSON with sorted object keys (no whitespace). Must stay
// byte-identical to canonicalJson() in apps/client/lib/features/updates/.
function canonicalJson(value) {
  if (value === null || value === undefined) return "null";
  if (typeof value === "boolean") return value ? "true" : "false";
  if (typeof value === "number") {
    if (Number.isInteger(value)) return String(value);
    return String(value);
  }
  if (typeof value === "string") return JSON.stringify(value);
  if (Array.isArray(value))
    return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  if (typeof value === "object") {
    const keys = Object.keys(value).sort();
    return `{${keys
      .map((key) => `${JSON.stringify(key)}:${canonicalJson(value[key])}`)
      .join(",")}}`;
  }
  return JSON.stringify(String(value));
}

const manifest = {
  format: 1,
  version,
  build,
  build_number: buildNumber,
  channel,
  release_tag: tag,
  released_at: releasedAt,
  notes,
  assets,
};

if (signingKeyRaw) {
  let pem = signingKeyRaw.replaceAll("\\n", "\n");
  if (!pem.startsWith("-----BEGIN")) {
    pem = Buffer.from(pem, "base64").toString("utf8");
  }
  let privateKey;
  try {
    privateKey = createPrivateKey(pem);
  } catch (error) {
    console.error(
      `generate_update_manifest: не удалось прочитать приватный ключ подписи: ${error.message}`,
    );
    process.exit(3);
  }
  const payload = canonicalJson(manifest);
  const signatureValue = sign(
    null,
    Buffer.from(payload, "utf8"),
    privateKey,
  ).toString("base64");
  manifest.signature = {
    algorithm: "ed25519",
    key_id: keyId,
    value: signatureValue,
  };
} else if (!allowUnsigned) {
  console.error(
    "generate_update_manifest: нужен приватный ключ Ed25519 в UPDATE_SIGNING_PRIVATE_KEY (или --signing-key/--allow-unsigned)",
  );
  process.exit(3);
}

const manifestPath = join(dist, "omnicinema_update.json");
writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`, "utf8");
// Checksums for every artifact plus already-generated files in dist (excluding the manifest itself).
for (const name of readdirSync(dist).sort()) {
  if (name === "omnicinema_update.json" || name === "SHA256SUMS.txt") continue;
  if (checksumLines.some((line) => line.endsWith(`  ${name}`))) continue;
  const full = join(dist, name);
  if (statSync(full).isFile())
    checksumLines.push(`${sha256(readFileSync(full))}  ${name}`);
}
writeFileSync(
  join(dist, "SHA256SUMS.txt"),
  `${checksumLines.join("\n")}\n`,
  "utf8",
);

console.log(`manifest: ${manifestPath}`);
console.log(`assets: ${Object.keys(assets).join(", ")}`);
console.log(
  `version ${version}, build ${build}, build_number ${buildNumber}, tag ${tag}, channel ${channel}, ` +
    `signed ${manifest.signature ? "yes" : "no"}, mirrors per asset: ${templates.length}`,
);
