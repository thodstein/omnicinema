use std::path::Path;

use regex::Regex;

use crate::util::{extension, file_name, list_files, read_rel, Report};

/* ------------------------------------------------------------------ no-python */

fn comment_line(trimmed: &str) -> bool {
    trimmed.starts_with('#')
        || trimmed.starts_with("//")
        || trimmed.starts_with('*')
        || trimmed.starts_with("/*")
        || trimmed.starts_with("<!--")
        || trimmed.starts_with(";")
}

pub fn run_no_python(root: &Path) -> i32 {
    let mut report = Report::new();
    // `python`, `python3`, `pythonw`, `py.exe` as standalone tokens; the `no-python` subcommand name is not a match.
    let pattern = Regex::new(r"(?i)(^|[^A-Za-z0-9_-])(python3?|pythonw|py\.exe)($|[^A-Za-z0-9_-])")
        .expect("валидная regex-строка");
    let files = list_files(root);
    let mut scanned = 0usize;

    for rel in &files {
        // Docs and the agent harness itself discuss the "no Python" rule in prose.
        if rel.starts_with("docs/")
            || rel.starts_with(".opencode/")
            || rel.starts_with("tools/oc-guard/")
        {
            continue;
        }
        let ext = extension(rel);
        let name = file_name(rel);
        if ext == "py" || ext == "pyw" || ext == "pyc" {
            report.err(format!("Python-файл запрещён: `{rel}`"));
            continue;
        }
        let candidate = name.eq_ignore_ascii_case("dockerfile")
            || name.to_lowercase().starts_with("dockerfile")
            || name == "docker-compose.yml"
            || rel.ends_with(".sh")
            || rel.ends_with(".ps1")
            || rel.starts_with("scripts/")
            || rel.starts_with("backend/")
            || rel.starts_with("apps/")
            || rel.starts_with("deploy/");
        if !candidate {
            continue;
        }
        scanned += 1;
        let text = read_rel(root, rel);
        for (index, line) in text.lines().enumerate() {
            let trimmed = line.trim_start();
            if comment_line(trimmed) {
                continue;
            }
            if pattern.is_match(line) {
                report.err(format!(
                    "обнаружен Python в `{rel}:{}` — запрещено ТЗ (ноль Python): {}",
                    index + 1,
                    trimmed.chars().take(100).collect::<String>()
                ));
            }
        }
    }

    if report.errors.is_empty() {
        report.note(format!(
            "Python не найден (просканировано {scanned} файлов сервисов/скриптов)"
        ));
    }
    report.finish("no-python")
}

/* ------------------------------------------------------------------ stubs */

const SOURCE_EXTENSIONS: &[&str] = &[
    "go", "dart", "rs", "ts", "tsx", "js", "mjs", "cjs", "kt", "kts", "swift", "cpp", "cc", "c",
    "h", "hpp",
];

fn is_generated(rel: &str) -> bool {
    let name = file_name(rel).to_lowercase();
    name.ends_with(".g.dart")
        || name.ends_with(".freezed.dart")
        || name.ends_with(".mocks.dart")
        || name.ends_with(".pb.go")
        || name.ends_with(".gen.go")
        || rel.contains("/generated/")
        || rel.contains("/ephemeral/")
        // Vendored Drift web worker (built from drift 2.36.0 release assets);
        // it contains framework strings such as "UnimplementedError".
        || rel == "apps/client/web/drift_worker.js"
}

pub fn run_stubs(root: &Path) -> i32 {
    let mut report = Report::new();
    let pattern = Regex::new(
        r#"\b(TODO|FIXME|XXX)\b|panic\(\s*"implement|UnimplementedError|NotImplementedException|unimplemented!\(|todo!\(|throw UnimplementedError"#,
    )
    .expect("валидная regex-строка");

    let files = list_files(root);
    let mut scanned = 0usize;
    let mut hits = 0usize;
    for rel in &files {
        let ext = extension(rel);
        if !SOURCE_EXTENSIONS.contains(&ext.as_str()) {
            continue;
        }
        let in_source_area = rel.starts_with("backend/")
            || rel.starts_with("apps/")
            || rel.starts_with("services/")
            || rel.starts_with("deploy/")
            || rel.starts_with("scripts/");
        if !in_source_area {
            continue;
        }
        if is_generated(rel) || rel.starts_with("tools/") {
            continue;
        }
        scanned += 1;
        let text = read_rel(root, rel);
        for (index, line) in text.lines().enumerate() {
            if let Some(matched) = pattern.find(line) {
                hits += 1;
                report.err(format!(
                    "заглушка `{}` в `{rel}:{}`: {}",
                    matched.as_str(),
                    index + 1,
                    line.trim().chars().take(120).collect::<String>()
                ));
            }
        }
    }

    if !report.errors.is_empty() {
        report.err(format!(
            "найдено заглушек: {hits} — запрещены в критических путях (AGENTS.md)"
        ));
    } else if scanned == 0 {
        report.note("исходников backend/ и apps/ пока нет (M0 не начат) — проверять нечего");
    } else {
        report.note(format!(
            "заглушек не найдено (просканировано {scanned} исходников)"
        ));
    }
    report.finish("stubs")
}

/* ------------------------------------------------------------------ secrets */

const SECRET_SCAN_EXTENSIONS: &[&str] = &[
    "go", "dart", "rs", "ts", "tsx", "js", "mjs", "cjs", "yml", "yaml", "json", "toml", "sh",
    "ps1", "env",
];

fn is_secret_scan_file(rel: &str) -> bool {
    if rel.starts_with("docs/")
        || rel.starts_with(".opencode/")
        || rel.starts_with("tools/oc-guard/")
        || rel.starts_with("node_modules/")
    {
        return false;
    }
    let name = file_name(rel);
    if name == ".env.example" || name.ends_with(".env.example") || name.ends_with(".md") {
        return false;
    }
    if name == ".env" || name.starts_with(".env.") {
        return true;
    }
    if name.eq_ignore_ascii_case("dockerfile") || name.starts_with("Dockerfile") {
        return true;
    }
    SECRET_SCAN_EXTENSIONS.contains(&extension(rel).as_str())
}

pub fn run_secrets(root: &Path) -> i32 {
    let mut report = Report::new();
    let private_key =
        Regex::new(r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----").expect("валидная regex-строка");
    let hardcoded = Regex::new(
        r#"(?i)["']?(api[_-]?key|client[_-]?secret|secret|password|passwd|token)["']?\s*[:=]\s*["']([A-Za-z0-9_\-+/=]{16,})["']"#,
    )
    .expect("валидная regex-строка");
    let placeholder_markers = [
        "change_me",
        "your_",
        "example",
        "placeholder",
        "replace_with",
        "test_",
        "dummy",
        "xxx",
    ];

    // .gitignore must protect secrets and Rust build artifacts.
    let gitignore = read_rel(root, ".gitignore");
    for required in [".env", "tools/oc-guard/target/"] {
        if !gitignore.lines().any(|line| line.trim() == required) {
            report.err(format!(".gitignore: нет обязательной записи `{required}`"));
        }
    }
    // A local .env is allowed (gitignored) but must never be committed; warn loudly.
    for candidate in [".env", ".env.local"] {
        if root.join(candidate).exists() {
            report.warn(format!(
                "`{candidate}` существует локально — убедись, что он в .gitignore и не коммитится"
            ));
        }
    }

    let files = list_files(root);
    let mut scanned = 0usize;
    for rel in &files {
        if !is_secret_scan_file(rel) {
            continue;
        }
        scanned += 1;
        let text = read_rel(root, rel);
        for (index, line) in text.lines().enumerate() {
            if private_key.is_match(line) {
                report.err(format!("похоже на приватный ключ: `{rel}:{}`", index + 1));
                continue;
            }
            if let Some(captures) = hardcoded.captures(line) {
                let value = captures.get(2).map(|m| m.as_str()).unwrap_or("");
                let lowered = value.to_lowercase();
                if placeholder_markers
                    .iter()
                    .any(|marker| lowered.contains(marker))
                {
                    continue;
                }
                // Env-индирекшены и шаблоны без литерала не считаем секретом.
                if value.starts_with("${") || value.contains("${") {
                    continue;
                }
                report.err(format!(
                    "возможный захардкоженный секрет ({}): `{rel}:{}`",
                    captures.get(1).map(|m| m.as_str()).unwrap_or("secret"),
                    index + 1
                ));
            }
        }
    }

    if report.errors.is_empty() {
        report.note(format!(
            "секретов в коде/конфигах не найдено (просканировано {scanned} файлов)"
        ));
    }
    report.finish("secrets")
}
