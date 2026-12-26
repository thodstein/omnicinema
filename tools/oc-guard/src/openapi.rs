use std::path::Path;

use crate::util::{read_rel, Report};

const REQUIRED_PATHS: &[&str] = &[
    "/health",
    "/catalog/home",
    "/catalog/search",
    "/streams/resolve",
    "/torrents/stream",
    "/iptv/channels",
    "/vault/adult/catalog",
    "/sources/manifest",
];

const REQUIRED_SNIPPETS: &[(&str, &str)] = &[
    ("info:", "секция info"),
    ("title:", "название API"),
    ("version:", "версия API"),
    ("servers:", "секция servers"),
    ("securitySchemes:", "схемы безопасности"),
    ("BearerAuth:", "схема BearerAuth"),
    ("VaultToken:", "схема VaultToken"),
    ("X-Vault-Token", "заголовок X-Vault-Token"),
    ("    MediaCard:", "схема MediaCard"),
    ("    StreamOption:", "схема StreamOption"),
];

fn has_method(block: &str) -> bool {
    block.lines().any(|line| {
        let trimmed = line.trim_start();
        [
            "get:", "post:", "put:", "patch:", "delete:", "head:", "options:",
        ]
        .iter()
        .any(|method| trimmed.starts_with(method))
    })
}

fn has_success_response(block: &str) -> bool {
    let markers = [
        "\"200\"", "'200'", "\"201\"", "'201'", "\"202\"", "'202'", "\"204\"", "'204'", " 200:",
        " 201:", " 204:",
    ];
    markers.iter().any(|marker| block.contains(marker))
}

fn check_path(report: &mut Report, path: &str, block: &str, found: &mut Vec<String>) {
    if !has_method(block) {
        report.err(format!("openapi: путь `{path}` без HTTP-метода"));
    }
    if !block.contains("responses:") {
        report.err(format!("openapi: путь `{path}` без `responses:`"));
    } else if !has_success_response(block) {
        report.err(format!("openapi: путь `{path}` без успешного ответа 2xx"));
    }
    if path.starts_with("/vault") && !block.contains("VaultToken") {
        report.err(format!(
            "openapi: Vault-путь `{path}` обязан требовать `VaultToken` (X-Vault-Token)"
        ));
    }
    found.push(path.to_string());
}

pub fn run(root: &Path) -> i32 {
    let mut report = Report::new();
    let text = read_rel(root, "backend/api/openapi.yaml");
    if text.trim().is_empty() {
        report.err("backend/api/openapi.yaml не найден или пуст");
        return report.finish("openapi");
    }

    let first = text
        .lines()
        .map(str::trim)
        .find(|line| !line.is_empty() && !line.starts_with('#'));
    match first {
        Some(line) if line.starts_with("openapi: 3.1") => {}
        Some(line) => report.err(format!("ожидается `openapi: 3.1.x`, найдено `{line}`")),
        None => report.err("файл пуст"),
    }

    for (snippet, human) in REQUIRED_SNIPPETS {
        if !text.contains(snippet) {
            report.err(format!("openapi: отсутствует {human} (`{snippet}`)"));
        }
    }
    if !text
        .lines()
        .any(|line| line.trim_start().starts_with("security:") && !line.starts_with(' '))
    {
        report.err("openapi: нет глобальной секции `security:`");
    }

    let mut in_paths = false;
    let mut current: Option<(String, String)> = None;
    let mut found: Vec<String> = Vec::new();

    for line in text.lines() {
        if !in_paths {
            if !line.starts_with(' ') && line.trim_end() == "paths:" {
                in_paths = true;
            }
            continue;
        }
        let non_indented = !line.starts_with(' ')
            && !line.trim().is_empty()
            && !line.trim_start().starts_with('#');
        if non_indented {
            if let Some((path, block)) = current.take() {
                check_path(&mut report, &path, &block, &mut found);
            }
            in_paths = false;
            continue;
        }
        if line.starts_with("  /") && !line.starts_with("   ") && line.trim_end().ends_with(':') {
            if let Some((path, block)) = current.take() {
                check_path(&mut report, &path, &block, &mut found);
            }
            let path = line.trim().trim_end_matches(':').to_string();
            current = Some((path, String::new()));
            continue;
        }
        if let Some((_, block)) = current.as_mut() {
            block.push_str(line);
            block.push('\n');
        }
    }
    if let Some((path, block)) = current.take() {
        check_path(&mut report, &path, &block, &mut found);
    }

    if !in_paths && found.is_empty() {
        report.err("openapi: секция `paths:` не найдена или пуста");
    }

    for required in REQUIRED_PATHS {
        if !found.iter().any(|path| path == required) {
            report.err(format!("openapi: нет обязательного пути `{required}`"));
        }
    }
    for path in &found {
        if !REQUIRED_PATHS.contains(&path.as_str()) {
            report.note(format!(
                "openapi: дополнительный путь `{path}` (убедись, что он покрыт тестами)"
            ));
        }
    }
    let mut unique = found.clone();
    unique.sort();
    unique.dedup();
    if unique.len() != found.len() {
        report.err("openapi: обнаружены дублирующиеся пути");
    }

    report.note(format!(
        "путей в контракте: {} (обязательных: {})",
        found.len(),
        REQUIRED_PATHS.len()
    ));
    report.finish("openapi")
}
