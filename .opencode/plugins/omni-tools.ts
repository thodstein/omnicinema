/**
 * Project toolkit for OmniCinema (OpenCode V2 plugin).
 *
 * - Adds the local toolchain (Flutter/Dart, Go, JDK, Rust, Android SDK, user wrappers) to PATH and sets
 *   ANDROID_HOME for every shell command, so agents do not depend on the inherited environment.
 * - Registers a fallback websearch provider `omnicinema-search` (public SearXNG pool) for when the global
 *   `local-bing` provider is rate-limited or blocked.
 * - Tools (namespace `project`):
 *     status — toolchain, SDK and repo-readiness table (go/flutter/dart/cargo/node/java/adb/docker)
 *     route  — deterministic first-pass map for a task: domains → skills, docs, paths, checks
 *     verify — run the checks the changed files require (guard CLI, go vet/test, flutter analyze/test,
 *              plugin syntax, prettier) and return a per-step PASS/FAIL report
 *
 * Adapted from D:\NahemShare\.opencode\plugins\lan-sync-tools.ts (PATH + SearXNG fallback),
 * D:\BodyBuildHealth\.opencode\plugins\project-tools.ts (verify), task-router.ts (route).
 * Loaded automatically from `.opencode/plugins/`.
 */
import { Plugin } from "@opencode/plugin";
import { spawnSync } from "node:child_process";
import { existsSync, readdirSync, statSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const FLUTTER_BIN = "D:\\tools\\flutter\\bin";
const DART_BIN = "D:\\tools\\flutter\\bin\\cache\\dart-sdk\\bin";
const GO_BIN = "C:\\Program Files\\Go\\bin";
const JDK_BIN = "D:\\tools\\jdk-21\\bin";
const CARGO_BIN = join(homedir(), ".cargo", "bin");
const LOCAL_BIN = join(homedir(), ".local", "bin");
const ANDROID_SDK = join(
  process.env.LOCALAPPDATA ?? join(homedir(), "AppData", "Local"),
  "Android",
  "Sdk",
);
const PRETTIER_CJS = join(
  process.env.APPDATA ?? join(homedir(), "AppData", "Roaming"),
  "npm",
  "node_modules",
  "prettier",
  "bin",
  "prettier.cjs",
);

const OUTPUT_TAIL = 3500;
const SUCCESS_TAIL = 800;

type SearxResult = {
  url?: string;
  title?: string;
  content?: string;
  snippet?: string;
};

const SEARX_INSTANCES = [
  "https://searx.be",
  "https://search.inetol.net",
  "https://searx.tiekoetter.com",
];

function extraPathDirs(): string[] {
  return [
    FLUTTER_BIN,
    DART_BIN,
    GO_BIN,
    JDK_BIN,
    CARGO_BIN,
    LOCAL_BIN,
    join(ANDROID_SDK, "platform-tools"),
    join(ANDROID_SDK, "emulator"),
  ].filter((dir) => existsSync(dir));
}

function toolEnv(): NodeJS.ProcessEnv {
  const env = { ...process.env };
  const current = env.Path ?? env.PATH ?? "";
  const lower = current.toLowerCase();
  const missing = extraPathDirs().filter(
    (dir) => !lower.includes(dir.toLowerCase()),
  );
  if (missing.length > 0) {
    const next = `${missing.join(";")};${current}`;
    env.PATH = next;
    env.Path = next;
  }
  if (existsSync(ANDROID_SDK)) {
    if (!env.ANDROID_HOME) env.ANDROID_HOME = ANDROID_SDK;
    if (!env.ANDROID_SDK_ROOT) env.ANDROID_SDK_ROOT = ANDROID_SDK;
  }
  return env;
}

interface StepResult {
  label: string;
  command: string;
  ok: boolean;
  code: number | null;
  seconds: number;
  output: string;
  skipped?: boolean;
}

function tail(text: string, limit: number): string {
  if (!text) return "";
  return text.length > limit ? `…\n${text.slice(-limit)}` : text;
}

function run(command: string, cwd: string, timeout = 900_000): StepResult {
  const started = Date.now();
  const result = spawnSync(command, {
    cwd,
    shell: true,
    encoding: "utf8",
    timeout,
    maxBuffer: 64 * 1024 * 1024,
    env: toolEnv(),
  });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  return {
    label: "",
    command,
    ok: result.status === 0,
    code: result.status,
    seconds: Math.round((Date.now() - started) / 1000),
    output,
  };
}

function formatResults(title: string, results: StepResult[]): string {
  const failed = results.filter((r) => !r.ok && !r.skipped);
  const head = `${title}: ${results.length - failed.length}/${results.length} OK${failed.length ? `, FAIL: ${failed.map((r) => r.label).join(", ")}` : ""}`;
  const lines = results.map((r) => {
    const mark = r.skipped ? "SKIP" : r.ok ? "OK  " : "FAIL";
    const body = r.ok
      ? tail(r.output, SUCCESS_TAIL)
      : tail(r.output, OUTPUT_TAIL);
    return [`[${mark}] ${r.label} — ${r.command} (${r.seconds}s)`, body]
      .filter(Boolean)
      .join("\n");
  });
  return [head, ...lines].join("\n\n");
}

function changedFiles(cwd: string): string[] {
  const result = spawnSync("git status --porcelain --untracked-files=all", {
    cwd,
    shell: true,
    encoding: "utf8",
  });
  if (result.status !== 0 || !result.stdout) return [];
  return result.stdout
    .split(/\r?\n/)
    .filter((line) => line.trim().length > 3)
    .map((line) => {
      const raw = line.slice(3).trim().replace(/^"|"$/g, "");
      const renamed = raw.split(" -> ");
      return (renamed[renamed.length - 1] ?? raw).replace(/\\/g, "/");
    })
    .filter((path) => path && !path.endsWith("/"));
}

function firstLine(text: string): string {
  return (
    text
      .split(/\r?\n/)
      .map((line) => line.trim())
      .find((line) => line.length > 0) ?? ""
  );
}

function versionOf(command: string, cwd: string, timeout = 60_000): string {
  const result = spawnSync(command, {
    cwd,
    shell: true,
    encoding: "utf8",
    timeout,
    env: toolEnv(),
  });
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`.trim();
  if (result.error) return `ошибка: ${result.error.message}`;
  if (result.status !== 0) return `недоступно (exit ${result.status})`;
  return firstLine(output) || "ok";
}

/* ------------------------------------------------------------------ route */

type Route = {
  id: string;
  label: string;
  skills: string[];
  keywords: string[];
  docs: string[];
  paths: string[];
  checks: string[];
};

const ROUTES: Route[] = [
  {
    id: "catalog",
    label: "Каталог, метаданные, витрины",
    skills: [
      "omnicinema-architecture",
      "omnicinema-sources",
      "omnicinema-quality",
    ],
    keywords: [
      "каталог",
      "метадан",
      "tmdb",
      "kinopoisk",
      "кинопоиск",
      "trakt",
      "shikimori",
      "витрин",
      "полк",
      "жанр",
      "поиск",
      "card",
      "shelf",
      "cron",
      "ttl",
    ],
    docs: [
      "docs/01_PRD.md §5.1",
      "docs/02_ARCHITECTURE.md §2, §6",
      "docs/03_SOURCES_AND_PARSERS.md §5",
    ],
    paths: [
      "backend/internal/catalog",
      "backend/internal/metadata",
      "backend/internal/shelves",
      "backend/internal/cache",
      "backend/api/openapi.yaml",
    ],
    checks: ["go vet ./...", "go test ./...", "node scripts/oc-guard.mjs all"],
  },
  {
    id: "sources",
    label: "Манифест источников, healthcheck, split-tunnel",
    skills: [
      "omnicinema-sources",
      "omnicinema-architecture",
      "omnicinema-quality",
    ],
    keywords: [
      "манифест",
      "manifest",
      "источник",
      "source",
      "healthcheck",
      "health",
      "circuit",
      "breaker",
      "failover",
      "прокси",
      "proxy",
      "socks5",
      "split-tunnel",
      "скоринг",
      "score",
      "релиз-нейм",
      "release-name",
      "prowlarr",
      "jacred",
    ],
    docs: ["docs/03_SOURCES_AND_PARSERS.md", "docs/02_ARCHITECTURE.md §3"],
    paths: [
      "backend/config/sources.manifest.json",
      "backend/internal/manifest",
      "backend/internal/health",
      "backend/internal/transport",
      "backend/internal/resolve",
      "backend/internal/release",
    ],
    checks: [
      "go test ./internal/manifest ./internal/health ./internal/transport ./internal/resolve",
      "node scripts/oc-guard.mjs manifest",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "torrent",
    label: "Торрент-стриминг и TorrServer",
    skills: [
      "omnicinema-torrent-streaming",
      "omnicinema-sources",
      "omnicinema-architecture",
    ],
    keywords: [
      "торрент",
      "torrent",
      "torrserver",
      "magnet",
      "ram",
      "буфер",
      "piece",
      "seed",
      "сид",
      "hls",
      "fallback",
      "stream",
      "поток",
      "resolve",
      "remux",
      "read-ahead",
    ],
    docs: [
      "docs/02_ARCHITECTURE.md §4",
      "docs/03_SOURCES_AND_PARSERS.md §2, §6, §7, §9",
    ],
    paths: [
      "backend/internal/torrserver",
      "backend/internal/torrents",
      "backend/internal/resolve",
      "backend/api/openapi.yaml",
    ],
    checks: [
      "go test ./internal/torrserver ./internal/torrents ./internal/resolve",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "balancers",
    label: "HTTP/HLS-балансеры (Kodik, Rezka, Collaps, Alloha)",
    skills: [
      "omnicinema-sources",
      "omnicinema-profiles-security",
      "omnicinema-quality",
    ],
    keywords: [
      "балансер",
      "balancer",
      "kodik",
      "rezka",
      "collaps",
      "alloha",
      "озвучк",
      "дубляж",
      "фандаб",
      "субтитр",
      "hls",
      "озвуч",
    ],
    docs: ["docs/03_SOURCES_AND_PARSERS.md §4, §8, §9"],
    paths: [
      "backend/internal/balancers",
      "backend/internal/transport",
      "backend/internal/resolve",
    ],
    checks: [
      "go test ./internal/balancers ./internal/resolve",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "iptv",
    label: "IPTV: плейлисты M3U, XMLTV EPG, каналы",
    skills: [
      "omnicinema-iptv-ai",
      "omnicinema-architecture",
      "omnicinema-quality",
    ],
    keywords: [
      "iptv",
      "m3u",
      "m3u8",
      "плейлист",
      "playlist",
      "epg",
      "xmltv",
      "канал",
      "channel",
      "телегид",
      "catch-up",
      "timeshift",
      "acestream",
      "телепередач",
    ],
    docs: [
      "docs/03_SOURCES_AND_PARSERS.md §10",
      "docs/04_UI_UX_AND_PROFILES.md §7",
    ],
    paths: [
      "backend/internal/iptv",
      "backend/config/sources.manifest.json",
      "apps/client/lib/features/iptv",
    ],
    checks: [
      "go test ./internal/iptv/...",
      "flutter analyze --no-pub",
      "flutter test --no-pub",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "ai",
    label: "ИИ-сериалы, RSS/JSON-витрины, перевод субтитров",
    skills: ["omnicinema-iptv-ai", "omnicinema-sources", "omnicinema-quality"],
    keywords: [
      " ии ",
      " ai ",
      "ai_series",
      "ии-сериал",
      "ии-кино",
      "ии сериал",
      "rss",
      "oembed",
      "фид",
      "feed",
      "sora",
      "runway",
      "kling",
      "veo",
      "субтитр",
      "перевод",
      "translation",
      "subtitle",
    ],
    docs: ["docs/03_SOURCES_AND_PARSERS.md §11", "docs/01_PRD.md §5.6"],
    paths: [
      "backend/internal/ai",
      "backend/internal/subtitles",
      "backend/config/sources.manifest.json",
    ],
    checks: [
      "go test ./internal/ai ./internal/subtitles",
      "node scripts/oc-guard.mjs manifest",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "vault",
    label: "Профили, Kids, Vault 18+, безопасность",
    skills: [
      "omnicinema-profiles-security",
      "omnicinema-architecture",
      "omnicinema-quality",
    ],
    keywords: [
      "vault",
      "18+",
      "adult",
      "kids",
      "детск",
      "pin",
      "биометр",
      "local_auth",
      "token",
      "токен",
      "x-vault-token",
      "секрет",
      "secret",
      "безопасн",
      "security",
      "изоляц",
      "ram-only",
      "whitelist",
      "white-list",
    ],
    docs: [
      "docs/01_PRD.md §3, §5.7, §5.10",
      "docs/02_ARCHITECTURE.md §8",
      "docs/03_SOURCES_AND_PARSERS.md §12",
      "docs/04_UI_UX_AND_PROFILES.md §6",
    ],
    paths: [
      "backend/internal/vault",
      "backend/internal/api",
      "backend/api/openapi.yaml",
      "apps/client/lib/security",
      "apps/client/lib/profiles",
    ],
    checks: [
      "go test ./internal/vault/... ./internal/api/...",
      "flutter analyze --no-pub",
      "flutter test --no-pub",
      "node scripts/oc-guard.mjs secrets",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "client",
    label: "Flutter-клиент: каркас, экраны, Drift, синхронизация",
    skills: [
      "omnicinema-flutter-client",
      "omnicinema-ui-ux",
      "flutter-quality",
      "omnicinema-quality",
    ],
    keywords: [
      "flutter",
      "dart",
      "клиент",
      "client",
      "экран",
      "screen",
      "widget",
      "drift",
      "sqlite",
      "pocketbase",
      "синхрониз",
      "sync",
      "lww",
      "d-pad",
      "dpad",
      "пульт",
      "layoutdetector",
      "mobile",
      "desktop",
      "tv",
    ],
    docs: [
      "docs/02_ARCHITECTURE.md §5, §7",
      "docs/04_UI_UX_AND_PROFILES.md",
      "docs/05_ROADMAP_TASKS.md M4–M5",
    ],
    paths: ["apps/client/lib", "apps/client/test", "apps/client/pubspec.yaml"],
    checks: [
      "dart format lib test",
      "flutter analyze --no-pub",
      "flutter test --no-pub",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "ui",
    label: "UI/UX, адаптивность, доступность, локализация",
    skills: [
      "omnicinema-ui-ux",
      "omnicinema-flutter-client",
      "flutter-quality",
    ],
    keywords: [
      "ui",
      "ux",
      "дизайн",
      "design",
      "вёрстк",
      "верстк",
      "тем",
      "theme",
      "цвет",
      "шрифт",
      "доступн",
      "a11y",
      "локализац",
      "русск",
      "leanback",
      "10-foot",
      "карусел",
      "навигац",
      "focus",
      "фокус",
    ],
    docs: ["docs/04_UI_UX_AND_PROFILES.md"],
    paths: ["apps/client/lib/ui", "apps/client/lib/l10n", "apps/client/test"],
    checks: ["flutter analyze --no-pub", "flutter test --no-pub", "/ui-review"],
  },
  {
    id: "player",
    label: "Плеер: media_kit/ExoPlayer, дорожки, офлайн-загрузки",
    skills: [
      "omnicinema-flutter-client",
      "omnicinema-torrent-streaming",
      "omnicinema-ui-ux",
    ],
    keywords: [
      "плеер",
      "player",
      "media_kit",
      "libmpv",
      "exoplayer",
      "afr",
      "passthrough",
      "ass",
      "дорожк",
      "track",
      "introdb",
      "главы",
      "chapters",
      "офлайн",
      "оффлайн",
      "download",
      "скачиван",
      "pip",
      "жест",
    ],
    docs: [
      "docs/04_UI_UX_AND_PROFILES.md §5",
      "docs/01_PRD.md §5.9",
      "docs/02_ARCHITECTURE.md §7",
    ],
    paths: [
      "apps/client/lib/player",
      "apps/client/lib/downloads",
      "apps/client/test",
    ],
    checks: [
      "flutter analyze --no-pub",
      "flutter test --no-pub",
      "node scripts/oc-guard.mjs all",
    ],
  },
  {
    id: "quality",
    label: "Качество, guard CLI, агентская обвязка, документация",
    skills: ["omnicinema-quality", "self-learning", "omnicinema-project"],
    keywords: [
      "guard",
      "гард",
      "проверк",
      "quality",
      "качеств",
      "opencode",
      "плагин",
      "plugin",
      "навык",
      "skill",
      "команд",
      "command",
      "агент",
      "agent",
      "docs",
      "документац",
      "prettier",
      "oc-guard",
      "todo",
      "заглушк",
    ],
    docs: ["AGENTS.md", "docs/07_AGENT_TOOLING.md", "docs/05_ROADMAP_TASKS.md"],
    paths: [
      ".opencode",
      "tools/oc-guard",
      "scripts/oc-guard.mjs",
      "docs",
      "PROGRESS.md",
    ],
    checks: [
      "node scripts/oc-guard.mjs all",
      "node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts",
    ],
  },
  {
    id: "ci",
    label: "CI/CD, релизные сборки, Docker",
    skills: ["omnicinema-release", "ci-triage", "omnicinema-quality"],
    keywords: [
      "ci",
      "cd",
      "github actions",
      "workflow",
      " релиз ",
      "release",
      "apk",
      "aab",
      "leanback",
      "windows x64",
      "pwa",
      "docker",
      "compose",
      "сборк",
      "artifact",
      "артефакт",
      "тег",
      "gh run",
    ],
    docs: [
      "docs/05_ROADMAP_TASKS.md M0, M6",
      "docs/02_ARCHITECTURE.md §1.1",
      "docs/03_SOURCES_AND_PARSERS.md §1",
    ],
    paths: [
      ".github/workflows",
      "docker-compose.yml",
      "backend/Dockerfile",
      "deploy",
      "apps/client/android",
    ],
    checks: [
      "node scripts/oc-guard.mjs all",
      "gh run list -L 5",
      "gh run view <id> --log-failed",
    ],
  },
];

function keywordMatches(text: string, keyword: string): boolean {
  if (keyword.startsWith(" ") || keyword.endsWith(" "))
    return text.includes(keyword);
  if (/^[a-z0-9_\-+.]+$/i.test(keyword)) {
    const escaped = keyword.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    return new RegExp(`(?:^|[^a-z0-9_])${escaped}(?:$|[^a-z0-9_])`, "i").test(
      text,
    );
  }
  return text.includes(keyword);
}

function routeTask(task: string): string {
  const t = ` ${task.toLowerCase()} `;
  const hits: { route: Route; score: number; words: string[] }[] = [];
  for (const route of ROUTES) {
    const words = route.keywords.filter((kw) => keywordMatches(t, kw));
    if (words.length > 0) hits.push({ route, score: words.length, words });
  }
  hits.sort((a, b) => b.score - a.score);
  if (hits.length === 0) {
    return [
      "project_route: домен не распознан по ключевым словам — выбери вручную из карты.",
      "",
      ...ROUTES.map(
        (r) => `- ${r.id}: ${r.label} → навыки: ${r.skills.join(", ")}`,
      ),
    ].join("\n");
  }
  const lines: string[] = [
    `project_route: «${task.trim()}» → домены: ${hits.map((h) => h.route.id).join(", ")}`,
    "",
  ];
  for (const hit of hits) {
    const r = hit.route;
    lines.push(`## ${r.id} — ${r.label} (совпадения: ${hit.words.join(", ")})`);
    lines.push(`- Навыки: ${r.skills.join(", ")}`);
    lines.push(`- Документы: ${r.docs.join("; ")}`);
    lines.push(`- Файлы/области: ${r.paths.join(", ")}`);
    lines.push(`- Проверки: ${r.checks.join("; ")}`);
    lines.push("");
  }
  lines.push(
    "Маршрут — подсказка, не доказательство: загрузи навыки, проверь файлы и ТЗ самостоятельно.",
  );
  return lines.join("\n");
}

/* ------------------------------------------------------------------ verify */

function hasGoModule(cwd: string): boolean {
  return existsSync(join(cwd, "backend", "go.mod"));
}

function hasFlutterProject(cwd: string): boolean {
  return existsSync(join(cwd, "apps", "client", "pubspec.yaml"));
}

function isHarnessFile(file: string): boolean {
  return (
    file.startsWith(".opencode/") ||
    file.startsWith("docs/") ||
    file.startsWith("scripts/") ||
    file.startsWith("tools/oc-guard/") ||
    [
      "AGENTS.md",
      "PROGRESS.md",
      "README.md",
      ".gitignore",
      ".editorconfig",
      ".env.example",
      "docker-compose.yml",
    ].includes(file)
  );
}

function verifyChanged(cwd: string, files: string[], full: boolean): string {
  const steps: string[] = [];
  const cwdOf = (step: string): string => {
    if (step.startsWith("cd:"))
      return join(cwd, step.slice(3).split("&&")[0].trim());
    return cwd;
  };
  const cmdOf = (step: string): string => {
    if (step.startsWith("cd:"))
      return step.slice(3).split("&&").slice(1).join("&&").trim();
    return step;
  };

  // Repository guards are cheap and cover structure/manifest/openapi/no-python/stubs/secrets/skills.
  steps.push("node scripts/oc-guard.mjs all");

  const hasGo = files.some(
    (f) =>
      f === "backend/go.mod" ||
      f === "backend/go.sum" ||
      (f.startsWith("backend/") && f.endsWith(".go")) ||
      f.startsWith("backend/api/") ||
      f.startsWith("backend/config/") ||
      f.startsWith("backend/Dockerfile") ||
      f === "docker-compose.yml",
  );
  if (hasGo && hasGoModule(cwd)) {
    steps.push("cd:backend&&gofmt -l .");
    steps.push("cd:backend&&go vet ./...");
    steps.push("cd:backend&&go test ./...");
  }

  const hasFlutter = files.some(
    (f) =>
      f.startsWith("apps/client/") &&
      (f.endsWith(".dart") ||
        f === "apps/client/pubspec.yaml" ||
        f === "apps/client/pubspec.lock" ||
        f.endsWith("analysis_options.yaml")),
  );
  if (hasFlutter && hasFlutterProject(cwd)) {
    steps.push("cd:apps/client&&flutter analyze --no-pub");
    if (full !== false) steps.push("cd:apps/client&&flutter test --no-pub");
  }

  if (
    files.some((f) => f.startsWith(".opencode/plugins/") && f.endsWith(".ts"))
  ) {
    steps.push("node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts");
  }

  if (files.some(isHarnessFile)) {
    const prettier = existsSync(PRETTIER_CJS)
      ? `node "${PRETTIER_CJS}" --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md`.replace(
          /\\/g,
          "/",
        )
      : 'prettier --check ".opencode/**" "docs/**/*.md" AGENTS.md PROGRESS.md README.md';
    steps.push(prettier);
  }

  const labels: Record<string, string> = {
    "node scripts/oc-guard.mjs all": "guard CLI (all)",
    "cd:backend&&gofmt -l .": "gofmt",
    "cd:backend&&go vet ./...": "go vet",
    "cd:backend&&go test ./...": "go test",
    "cd:apps/client&&flutter analyze --no-pub": "flutter analyze",
    "cd:apps/client&&flutter test --no-pub": "flutter test",
    "node .opencode/plugin-syntax-check.cjs .opencode/plugins/*.ts":
      "plugin syntax",
  };

  const results: StepResult[] = [];
  for (const step of steps) {
    const command = cmdOf(step);
    const result = run(command, cwdOf(step));
    result.label =
      labels[step] ?? (step.startsWith('node "') ? "prettier check" : command);
    results.push(result);
  }
  return formatResults("verify", results);
}

/* ------------------------------------------------------------------ status */

function statusReport(cwd: string): string {
  const rows: [string, string][] = [
    ["go", versionOf("go version", cwd)],
    [
      "gofmt",
      existsSync(join(GO_BIN, "gofmt.exe")) || existsSync(join(GO_BIN, "gofmt"))
        ? "есть"
        : versionOf("gofmt -h", cwd, 15000),
    ],
    ["flutter", versionOf("flutter --version", cwd, 90_000)],
    ["dart", versionOf("dart --version", cwd, 60_000)],
    ["cargo", versionOf("cargo --version", cwd, 30_000)],
    ["rustc", versionOf("rustc --version", cwd, 30_000)],
    ["node", process.version],
    ["java", versionOf("java -version", cwd, 30_000)],
    ["gh", versionOf("gh --version", cwd, 30_000)],
    ["adb", versionOf("adb version", cwd, 30_000)],
    ["emulator", versionOf("emulator -version", cwd, 30_000)],
    ["docker", versionOf("docker --version", cwd, 20_000)],
    ["git", versionOf("git --version", cwd, 20_000)],
  ];
  const files: [string, boolean][] = [
    [
      "backend/config/sources.manifest.json",
      existsSync(join(cwd, "backend", "config", "sources.manifest.json")),
    ],
    [
      "backend/api/openapi.yaml",
      existsSync(join(cwd, "backend", "api", "openapi.yaml")),
    ],
    ["backend/go.mod", existsSync(join(cwd, "backend", "go.mod"))],
    [
      "apps/client/pubspec.yaml",
      existsSync(join(cwd, "apps", "client", "pubspec.yaml")),
    ],
    [
      "tools/oc-guard/target/release/oc-guard.exe",
      existsSync(
        join(
          cwd,
          "tools",
          "oc-guard",
          "target",
          "release",
          process.platform === "win32" ? "oc-guard.exe" : "oc-guard",
        ),
      ),
    ],
    [
      "docs/AGENTS-MEMORY.md",
      existsSync(join(cwd, "docs", "AGENTS-MEMORY.md")),
    ],
    [
      ".opencode/opencode.jsonc",
      existsSync(join(cwd, ".opencode", "opencode.jsonc")),
    ],
  ];
  const skillsDir = join(cwd, ".opencode", "skills");
  let skillCount = 0;
  try {
    skillCount = readdirSync(skillsDir).filter((name) =>
      existsSync(join(skillsDir, name, "SKILL.md")),
    ).length;
  } catch {
    skillCount = 0;
  }
  const lines = [
    "project_status: окружение и готовность репозитория",
    "",
    "Тулчейн:",
    ...rows.map(([name, value]) => `- ${name}: ${value}`),
    "",
    "Репозиторий:",
    ...files.map(([name, ok]) => `- ${ok ? "OK  " : "НЕТ "} ${name}`),
    `- навыков .opencode/skills: ${skillCount}`,
    "",
    "Напоминание: Docker на этой машине не установлен — compose-проверки локально BLOCKED; Flutter-сборки Windows/Android доступны.",
  ];
  return lines.join("\n");
}

/* ------------------------------------------------------------------ plugin */

export default Plugin.define({
  id: "omni-tools",
  async setup(ctx) {
    const cwd = ctx.location?.directory || process.cwd();

    await ctx.shell.hook("create.before", (event) => {
      const env = event.env;
      const current =
        env.Path ?? env.PATH ?? process.env.Path ?? process.env.PATH ?? "";
      const lower = current.toLowerCase();
      const missing = extraPathDirs().filter(
        (dir) => !lower.includes(dir.toLowerCase()),
      );
      if (missing.length > 0) {
        const next = current
          ? `${missing.join(";")};${current}`
          : missing.join(";");
        env.PATH = next;
        env.Path = next;
      }
      if (existsSync(ANDROID_SDK)) {
        if (!env.ANDROID_HOME) env.ANDROID_HOME = ANDROID_SDK;
        if (!env.ANDROID_SDK_ROOT) env.ANDROID_SDK_ROOT = ANDROID_SDK;
      }
    });

    // Fallback search provider: only registered, NOT set as default (global `local-bing` stays default).
    await ctx.websearch.transform((editor) => {
      editor.add({
        id: "omnicinema-search",
        name: "SearXNG (OmniCinema fallback)",
        execute: async ({ query }, { signal }) => {
          let lastError: unknown = null;
          for (const base of SEARX_INSTANCES) {
            try {
              const url = `${base}/search?q=${encodeURIComponent(query)}&format=json&language=ru-RU`;
              const response = await fetch(url, {
                signal,
                headers: {
                  Accept: "application/json",
                  "User-Agent":
                    "Mozilla/5.0 (compatible; OmniCinema-OpenCode/1.0)",
                },
              });
              if (!response.ok) throw new Error(`HTTP ${response.status}`);
              const payload = (await response.json()) as {
                results?: SearxResult[];
              };
              const results = Array.isArray(payload.results)
                ? payload.results
                : [];
              const mapped = results
                .slice(0, 12)
                .map((item) => ({
                  url: String(item.url ?? ""),
                  title: String(item.title ?? ""),
                  content: String(item.content ?? item.snippet ?? ""),
                  time: {},
                }))
                .filter((item) => item.url.length > 0);
              if (mapped.length > 0) return mapped;
            } catch (error) {
              lastError = error;
            }
          }
          throw new Error(
            `SearXNG search failed: ${String(lastError ?? "no results")}`,
          );
        },
      });
    });

    await ctx.tool.transform((editor) => {
      editor.namespace({
        name: "project",
        description:
          "OmniCinema project checks and self-learning (memory, skills, verify, route, status)",
      });

      editor.add({
        name: "status",
        description:
          "Показать состояние окружения и репозитория OmniCinema: версии go/flutter/dart/cargo/node/java/adb/emulator/docker, " +
          "наличие ключевых файлов (go.mod, pubspec.yaml, guard-бинарник) и число навыков. Ничего не меняет.",
        options: { namespace: "project", codemode: true },
        input: { type: "object", properties: {}, additionalProperties: false },
        execute: async () => ({ content: statusReport(cwd) }),
      });

      editor.add({
        name: "route",
        description:
          "Детерминированная карта задачи: по ключевым словам определяет домены OmniCinema (catalog, sources, torrent, " +
          "balancers, iptv, ai, vault, client, ui, player, quality, ci) и возвращает нужные навыки, документы, файлы и проверки. " +
          "Это подсказка для планирования, а не доказательство: файлы и ТЗ проверяй сам.",
        options: { namespace: "project", codemode: true },
        input: {
          type: "object",
          properties: {
            task: {
              type: "string",
              description: "Формулировка задачи пользователя.",
            },
          },
          required: ["task"],
          additionalProperties: false,
        },
        execute: async (input) => ({
          content: routeTask(String((input ?? {}).task ?? "")),
        }),
      });

      editor.add({
        name: "verify",
        description:
          "Запустить проверки, которые нужны изменённым файлам: guard CLI (всегда), а также gofmt/go vet/go test (Go), " +
          "flutter analyze/test (Dart/Flutter), синтаксис плагинов и prettier (агентская обвязка/доки). " +
          "Возвращает отчёт PASS/FAIL по шагам с хвостом вывода. Без аргументов берёт изменения из git status.",
        options: { namespace: "project", codemode: true },
        input: {
          type: "object",
          properties: {
            paths: {
              type: "array",
              items: { type: "string" },
              description:
                "Пути относительно корня репозитория. По умолчанию — изменённые/новые файлы из git status.",
            },
            full: {
              type: "boolean",
              description:
                "false — пропустить flutter test (быстрый прогон). По умолчанию true.",
            },
          },
          additionalProperties: false,
        },
        execute: async (input) => {
          const args = (input ?? {}) as { paths?: string[]; full?: boolean };
          const files =
            Array.isArray(args.paths) && args.paths.length > 0
              ? args.paths.map((p) => p.replace(/\\/g, "/"))
              : changedFiles(cwd);
          if (files.length === 0) {
            return {
              content:
                "verify: изменений не найдено (git status пуст или репозиторий не инициализирован). Передай paths явно, если нужно проверить конкретные файлы.",
            };
          }
          return { content: verifyChanged(cwd, files, args.full !== false) };
        },
      });
    });
  },
});
