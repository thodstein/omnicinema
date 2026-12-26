use std::path::Path;

use crate::util::{exists_rel, read_rel, Report};

const REQUIRED_FILES: &[&str] = &[
    "AGENTS.md",
    "PROGRESS.md",
    "README.md",
    "docker-compose.yml",
    ".env.example",
    ".gitignore",
    "docs/01_PRD.md",
    "docs/02_ARCHITECTURE.md",
    "docs/03_SOURCES_AND_PARSERS.md",
    "docs/04_UI_UX_AND_PROFILES.md",
    "docs/05_ROADMAP_TASKS.md",
    "docs/06_START_PROMPT.md",
    "docs/07_AGENT_TOOLING.md",
    "docs/AGENTS-MEMORY.md",
    "backend/config/sources.manifest.json",
    "backend/api/openapi.yaml",
    ".opencode/opencode.jsonc",
    ".opencode/plugin-syntax-check.cjs",
    "scripts/oc-guard.mjs",
    "scripts/keep-awake.ps1",
    "tools/oc-guard/Cargo.toml",
    "tools/oc-guard/src/main.rs",
];

const REQUIRED_DIRS: &[&str] = &[
    "docs",
    "backend/config",
    "backend/api",
    ".opencode/agents",
    ".opencode/commands",
    ".opencode/plugins",
    ".opencode/skills",
];

/// Files that must exist only in their canonical place (no duplicates at the repo root).
const CANONICAL_ONLY: &[(&str, &str)] = &[
    (
        "sources.manifest.json",
        "backend/config/sources.manifest.json",
    ),
    ("openapi.yaml", "backend/api/openapi.yaml"),
];

pub fn run(root: &Path) -> i32 {
    let mut report = Report::new();

    for rel in REQUIRED_FILES {
        if !exists_rel(root, rel) {
            report.err(format!("нет обязательного файла `{rel}`"));
        }
    }
    for rel in REQUIRED_DIRS {
        if !root.join(rel).is_dir() {
            report.err(format!("нет обязательного каталога `{rel}/`"));
        }
    }

    for (root_copy, canonical) in CANONICAL_ONLY {
        if exists_rel(root, root_copy) {
            report.err(format!(
                "`{root_copy}` не должен лежать в корне — единственный источник правды `{canonical}`"
            ));
        }
    }

    // docker-compose must build ./backend and mount the manifest from ./backend/config.
    let compose = read_rel(root, "docker-compose.yml");
    if !compose.is_empty() {
        if !compose.contains("context: ./backend") {
            report
                .err("docker-compose.yml: ожидается `context: ./backend` у сборки omnicinema-hub");
        }
        if !compose.contains("./backend/config:/app/config") {
            report.err(
                "docker-compose.yml: ожидается монтирование `./backend/config:/app/config:ro`",
            );
        }
        if !compose.contains("MANIFEST_PATH=/app/config/sources.manifest.json") {
            report.err(
                "docker-compose.yml: ожидается `MANIFEST_PATH=/app/config/sources.manifest.json`",
            );
        }
        for service in [
            "omnicinema-hub",
            "torrserver",
            "prowlarr",
            "flaresolverr",
            "jacred",
            "pocketbase",
        ] {
            if !compose.contains(&format!("{service}:")) {
                report.err(format!("docker-compose.yml: нет сервиса `{service}`"));
            }
        }
    }

    if report.errors.is_empty() {
        report.note(format!(
            "структура репозитория соответствует ТЗ ({} файлов и {} каталогов на месте)",
            REQUIRED_FILES.len(),
            REQUIRED_DIRS.len()
        ));
    }
    report.finish("structure")
}
