use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use serde_json::{Map, Value};

use crate::util::{is_placeholder, read_rel, Report};

const CATEGORIES: &[&str] = &[
    "movies", "series", "doramas", "kids", "anime", "adult", "concerts", "clips",
];

const KIDS_CERTS: &[&str] = &["0+", "6+", "G", "PG", "TV-Y", "TV-Y7", "TV-G"];

const TYPED_PROVIDERS: &[&str] = &[
    "yts",
    "anilibria",
    "kitsu",
    "anilist",
    "dailymotion",
    "internetarchive",
];

fn as_obj<'a>(value: &'a Value) -> Option<&'a Map<String, Value>> {
    value.as_object()
}

fn str_field<'a>(obj: &'a Map<String, Value>, key: &str) -> Option<&'a str> {
    obj.get(key).and_then(Value::as_str)
}

fn is_semver(text: &str) -> bool {
    let parts: Vec<&str> = text.split('.').collect();
    parts.len() == 3
        && parts
            .iter()
            .all(|part| !part.is_empty() && part.chars().all(|c| c.is_ascii_digit()))
}

fn check_categories(report: &mut Report, who: &str, item: &Map<String, Value>) {
    let Some(categories) = item.get("categories").and_then(Value::as_array) else {
        report.err(format!("{who}: отсутствует массив `categories`"));
        return;
    };
    if categories.is_empty() {
        report.err(format!("{who}: пустой `categories`"));
    }
    for category in categories {
        let Some(name) = category.as_str() else {
            report.err(format!("{who}: категория должна быть строкой"));
            continue;
        };
        if !CATEGORIES.contains(&name) {
            report.err(format!("{who}: неизвестная категория `{name}`"));
        }
    }
}

fn check_unique_id(
    report: &mut Report,
    seen: &mut BTreeSet<String>,
    section: &str,
    item: &Map<String, Value>,
) -> Option<String> {
    let Some(id) = str_field(item, "id") else {
        report.err(format!("{section}: элемент без строкового `id`"));
        return None;
    };
    if id.trim().is_empty() {
        report.err(format!("{section}: пустой `id`"));
        return None;
    }
    if !seen.insert(id.to_string()) {
        report.err(format!("{section}: дублирующийся id `{id}`"));
    }
    Some(id.to_string())
}

pub fn run(root: &Path) -> i32 {
    let mut report = Report::new();
    let text = read_rel(root, "backend/config/sources.manifest.json");
    if text.trim().is_empty() {
        report.err("backend/config/sources.manifest.json не найден или пуст");
        return report.finish("manifest");
    }
    let value: Value = match serde_json::from_str(&text) {
        Ok(value) => value,
        Err(error) => {
            report.err(format!("JSON не парсится: {error}"));
            return report.finish("manifest");
        }
    };
    let Some(root_obj) = as_obj(&value) else {
        report.err("корень манифеста должен быть объектом");
        return report.finish("manifest");
    };

    // --- version & auto-update ---
    match str_field(root_obj, "manifest_version") {
        Some(version) if is_semver(version) => {}
        Some(version) => report.err(format!("manifest_version `{version}` не в формате X.Y.Z")),
        None => report.err("нет строкового `manifest_version`"),
    }
    match root_obj
        .get("auto_update_interval_hours")
        .and_then(Value::as_f64)
    {
        Some(hours) if hours > 0.0 => {}
        _ => report.err("auto_update_interval_hours должен быть числом > 0"),
    }

    // --- failover_policy ---
    let Some(policy) = root_obj.get("failover_policy").and_then(as_obj) else {
        report.err("нет объекта `failover_policy`");
        return report.finish("manifest");
    };
    match policy
        .get("healthcheck_interval_minutes")
        .and_then(Value::as_f64)
    {
        Some(minutes) if minutes > 0.0 => {}
        _ => report.err("failover_policy.healthcheck_interval_minutes должен быть > 0"),
    }
    match policy.get("timeout_ms").and_then(Value::as_f64) {
        Some(ms) if ms > 0.0 => {
            if (ms - 4500.0).abs() > f64::EPSILON {
                report.warn(format!(
                    "failover_policy.timeout_ms = {ms}, в ТЗ жёсткий лимит 4500 мс"
                ));
            }
        }
        _ => report.err("failover_policy.timeout_ms должен быть > 0"),
    }
    match policy
        .get("max_consecutive_failures_before_demote")
        .and_then(Value::as_i64)
    {
        Some(value) if value >= 1 => {}
        _ => report.err("failover_policy.max_consecutive_failures_before_demote должен быть >= 1"),
    }
    if policy.get("use_proxy_for_parsers_only") != Some(&Value::Bool(true)) {
        report.err("failover_policy.use_proxy_for_parsers_only должен быть true (split-tunnel)");
    }
    if policy.get("direct_stream_bypass_proxy") != Some(&Value::Bool(true)) {
        report.err("failover_policy.direct_stream_bypass_proxy должен быть true (split-tunnel)");
    }

    // --- metadata_providers ---
    let Some(metadata) = root_obj.get("metadata_providers").and_then(as_obj) else {
        report.err("нет объекта `metadata_providers`");
        return report.finish("manifest");
    };
    for (section, required) in [
        ("movies_and_series", true),
        ("doramas", true),
        ("ai_series", true),
        ("kids", true),
        ("concerts", false),
        ("clips", false),
    ] {
        let Some(items) = metadata.get(section).and_then(Value::as_array) else {
            if required {
                report.err(format!("metadata_providers.{section}: нет массива"));
            }
            continue;
        };
        if items.is_empty() {
            if required {
                report.err(format!(
                    "metadata_providers.{section}: пустой список провайдеров"
                ));
            }
            continue;
        }
        let mut seen = BTreeSet::new();
        let mut priorities = BTreeSet::new();
        for item in items {
            let Some(obj) = as_obj(item) else {
                report.err(format!(
                    "metadata_providers.{section}: элемент должен быть объектом"
                ));
                continue;
            };
            let who = match check_unique_id(
                &mut report,
                &mut seen,
                &format!("metadata_providers.{section}"),
                obj,
            ) {
                Some(id) => format!("metadata_providers.{section}.{id}"),
                None => continue,
            };
            match obj.get("priority").and_then(Value::as_i64) {
                Some(priority) => {
                    if !priorities.insert(priority) {
                        report.warn(format!("{who}: приоритет {priority} повторяется в секции"));
                    }
                }
                None => report.warn(format!("{who}: нет числового `priority`")),
            }
            let enabled = obj.get("enabled").and_then(Value::as_bool).unwrap_or(false);
            if obj.get("enabled").and_then(Value::as_bool).is_none() {
                report.warn(format!("{who}: нет булева `enabled`"));
            }
            for key in ["base_url", "url", "player_base_url"] {
                if let Some(url) = str_field(obj, key) {
                    if is_placeholder(url) {
                        if enabled {
                            report.warn(format!("{who}: включён с заглушкой `{url}` (Q4) — загрузчик должен пропускать"));
                        }
                    } else if enabled
                        && !(url.starts_with("http://") || url.starts_with("https://"))
                    {
                        report.err(format!("{who}: `{key}` должен начинаться с http(s)://"));
                    }
                }
            }
            let kind = str_field(obj, "type").unwrap_or("");
            if !kind.is_empty() && !TYPED_PROVIDERS.contains(&kind) {
                if enabled {
                    report.warn(format!("{who}: неизвестный type `{kind}` будет пропущен"));
                }
            }
            if let Some(certs) = obj
                .get("certifications_allowlist")
                .and_then(Value::as_array)
            {
                for cert in certs {
                    match cert.as_str() {
                        Some(value)
                            if KIDS_CERTS
                                .iter()
                                .any(|allowed| allowed.eq_ignore_ascii_case(value)) => {}
                        _ => report.err(format!(
                            "{who}: сертификация вне детского white-list ТЗ (0+,6+,G,PG,TV-Y,TV-Y7,TV-G)"
                        )),
                    }
                }
            }
            if enabled && section == "kids" {
                let has_certs = obj
                    .get("certifications_allowlist")
                    .and_then(Value::as_array)
                    .map(|certs| !certs.is_empty())
                    .unwrap_or(false);
                if !has_certs {
                    report.err(format!(
                        "{who}: certifications_allowlist обязателен (fail-closed)"
                    ));
                }
            }
            if enabled && TYPED_PROVIDERS.contains(&kind) {
                if str_field(obj, "base_url").unwrap_or("").trim().is_empty() {
                    report.err(format!("{who}: base_url обязателен для типа `{kind}`"));
                }
                if kind == "dailymotion"
                    && str_field(obj, "player_base_url")
                        .map(|u| {
                            u.trim().is_empty()
                                || !(u.starts_with("http://") || u.starts_with("https://"))
                        })
                        .unwrap_or(true)
                {
                    report.err(format!("{who}: player_base_url обязателен для dailymotion"));
                }
            }
        }
    }

    // --- torrent_providers ---
    let mut indexers: BTreeMap<String, bool> = BTreeMap::new();
    let Some(torrents) = root_obj.get("torrent_providers").and_then(as_obj) else {
        report.err("нет объекта `torrent_providers`");
        return report.finish("manifest");
    };
    {
        if let Some(aggregators) = torrents.get("aggregators").and_then(Value::as_array) {
            if aggregators.is_empty() {
                report.err("torrent_providers.aggregators: пустой список");
            }
            let mut seen = BTreeSet::new();
            let mut enabled_types = BTreeSet::new();
            for item in aggregators {
                let Some(obj) = as_obj(item) else {
                    report.err("torrent_providers.aggregators: элемент должен быть объектом");
                    continue;
                };
                let who = match check_unique_id(
                    &mut report,
                    &mut seen,
                    "torrent_providers.aggregators",
                    obj,
                ) {
                    Some(id) => format!("torrent_providers.aggregators.{id}"),
                    None => continue,
                };
                if obj.get("priority").and_then(Value::as_i64).is_none() {
                    report.warn(format!("{who}: нет числового `priority`"));
                }
                check_categories(&mut report, &who, obj);
                let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
                if let Some(kind) = str_field(obj, "type") {
                    if enabled {
                        enabled_types.insert(kind.to_string());
                    }
                } else {
                    report.err(format!("{who}: нет строкового `type`"));
                }
            }
            for required in ["jacred", "prowlarr"] {
                if !enabled_types.contains(required) {
                    report.err(format!(
                        "torrent_providers.aggregators: нет включённого агрегатора типа `{required}`"
                    ));
                }
            }
        } else {
            report.err("torrent_providers.aggregators: нет массива");
        }
    }
    if let Some(indexers_values) = torrents
        .get("preconfigured_indexers")
        .and_then(Value::as_array)
    {
        if indexers_values.is_empty() {
            report.err("torrent_providers.preconfigured_indexers: пустой список");
        }
        let mut seen = BTreeSet::new();
        for item in indexers_values {
            let Some(obj) = as_obj(item) else {
                report
                    .err("torrent_providers.preconfigured_indexers: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(
                &mut report,
                &mut seen,
                "torrent_providers.preconfigured_indexers",
                obj,
            ) else {
                continue;
            };
            let who = format!("indexer.{id}");
            check_categories(&mut report, &who, obj);
            let isolated = obj.get("isolated_vault").and_then(Value::as_bool) == Some(true);
            let mentions_adult = obj
                .get("categories")
                .and_then(Value::as_array)
                .map(|cats| cats.iter().any(|c| c.as_str() == Some("adult")))
                .unwrap_or(false);
            if mentions_adult && !isolated {
                report.err(format!(
                    "{who}: индексер с категорией adult обязан иметь `isolated_vault: true`"
                ));
            }
            if obj.get("needs_auth").and_then(Value::as_bool).is_none() {
                report.warn(format!("{who}: нет булева `needs_auth`"));
            }
            indexers.insert(id, isolated);
        }
    } else {
        report.err("torrent_providers.preconfigured_indexers: нет массива");
    }
    let _ = torrents;

    // --- http_balancers ---
    if let Some(balancers) = root_obj.get("http_balancers").and_then(Value::as_array) {
        if balancers.is_empty() {
            report.err("http_balancers: пустой список");
        }
        let mut seen = BTreeSet::new();
        for item in balancers {
            let Some(obj) = as_obj(item) else {
                report.err("http_balancers: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(&mut report, &mut seen, "http_balancers", obj) else {
                continue;
            };
            let who = format!("http_balancers.{id}");
            check_categories(&mut report, &who, obj);
            if obj.get("priority").and_then(Value::as_i64).is_none() {
                report.warn(format!("{who}: нет числового `priority`"));
            }
        }
    } else {
        report.err("http_balancers: нет массива");
    }

    // --- ai_series_sources ---
    let Some(ai) = root_obj.get("ai_series_sources").and_then(as_obj) else {
        report.err("нет объекта `ai_series_sources`");
        return report.finish("manifest");
    };
    if str_field(ai, "adapter").map(str::is_empty).unwrap_or(true) {
        report.err("ai_series_sources.adapter должен быть непустой строкой");
    }
    if let Some(translation) = ai.get("ai_subtitle_translation").and_then(as_obj) {
        if translation
            .get("enabled")
            .and_then(Value::as_bool)
            .is_none()
        {
            report.warn("ai_series_sources.ai_subtitle_translation: нет булева `enabled`");
        }
        if str_field(translation, "target_language")
            .unwrap_or("")
            .is_empty()
        {
            report.err("ai_series_sources.ai_subtitle_translation.target_language обязателен");
        }
    } else {
        report.warn("ai_series_sources.ai_subtitle_translation отсутствует");
    }
    if let Some(feeds) = ai.get("feeds").and_then(Value::as_array) {
        if feeds.is_empty() {
            report.err("ai_series_sources.feeds: пустой список");
        }
        let mut seen = BTreeSet::new();
        for item in feeds {
            let Some(obj) = as_obj(item) else {
                report.err("ai_series_sources.feeds: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(&mut report, &mut seen, "ai_series_sources.feeds", obj)
            else {
                continue;
            };
            let who = format!("ai_series_sources.feeds.{id}");
            let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
            match str_field(obj, "url") {
                Some(url) if is_placeholder(url) => {
                    if enabled {
                        report.warn(format!(
                            "{who}: включён с заглушкой `{url}` (Q4) — не индексировать до замены"
                        ));
                    }
                }
                Some(url)
                    if enabled && !(url.starts_with("http://") || url.starts_with("https://")) =>
                {
                    report.err(format!("{who}: `url` должен начинаться с http(s)://"));
                }
                None => report.err(format!("{who}: нет строкового `url`")),
                _ => {}
            }
        }
    } else {
        report.err("ai_series_sources.feeds: нет массива");
    }

    // --- iptv_sources ---
    let Some(iptv) = root_obj.get("iptv_sources").and_then(as_obj) else {
        report.err("нет объекта `iptv_sources`");
        return report.finish("manifest");
    };
    match iptv.get("auto_refresh_hours").and_then(Value::as_f64) {
        Some(hours) if hours > 0.0 => {}
        _ => report.err("iptv_sources.auto_refresh_hours должен быть > 0"),
    }
    match iptv.get("epg_xmltv_urls").and_then(Value::as_array) {
        Some(urls) if !urls.is_empty() => {
            for url in urls {
                match url.as_str() {
                    Some(text) if text.starts_with("http://") || text.starts_with("https://") => {}
                    Some(text) if is_placeholder(text) => report.warn(format!(
                        "iptv_sources.epg_xmltv_urls: заглушка `{text}` (Q4)"
                    )),
                    _ => report.err("iptv_sources.epg_xmltv_urls: элемент должен быть http(s)-URL"),
                }
            }
        }
        _ => report.err("iptv_sources.epg_xmltv_urls должен быть непустым массивом"),
    }
    if let Some(playlists) = iptv.get("playlists").and_then(Value::as_array) {
        if playlists.is_empty() {
            report.err("iptv_sources.playlists: пустой список");
        }
        let mut seen = BTreeSet::new();
        for item in playlists {
            let Some(obj) = as_obj(item) else {
                report.err("iptv_sources.playlists: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(&mut report, &mut seen, "iptv_sources.playlists", obj)
            else {
                continue;
            };
            let who = format!("iptv_sources.playlists.{id}");
            let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
            match str_field(obj, "url") {
                Some(url) if is_placeholder(url) => {
                    if enabled {
                        report.warn(format!(
                            "{who}: включён с заглушкой `{url}` (Q4) — не тянуть по сети"
                        ));
                    }
                }
                Some(url)
                    if enabled && !(url.starts_with("http://") || url.starts_with("https://")) =>
                {
                    report.err(format!("{who}: `url` должен начинаться с http(s)://"));
                }
                None => report.err(format!("{who}: нет строкового `url`")),
                _ => {}
            }
        }
    } else {
        report.err("iptv_sources.playlists: нет массива");
    }

    // --- media_feeds ---
    if let Some(media_feeds) = root_obj.get("media_feeds").and_then(as_obj) {
        for section in ["concerts", "clips"] {
            let Some(feeds) = media_feeds.get(section).and_then(Value::as_array) else {
                continue;
            };
            let mut seen = BTreeSet::new();
            for item in feeds {
                let Some(obj) = as_obj(item) else {
                    report.err(format!(
                        "media_feeds.{section}: элемент должен быть объектом"
                    ));
                    continue;
                };
                let Some(id) = check_unique_id(
                    &mut report,
                    &mut seen,
                    &format!("media_feeds.{section}"),
                    obj,
                ) else {
                    continue;
                };
                let who = format!("media_feeds.{section}.{id}");
                let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
                for key in ["url", "oembed_url"] {
                    if let Some(url) = str_field(obj, key) {
                        if is_placeholder(url) {
                            if enabled {
                                report.warn(format!(
                                    "{who}: `{key}` содержит заглушку `{url}` — будет пропущено"
                                ));
                            }
                        } else if enabled
                            && !(url.starts_with("http://") || url.starts_with("https://"))
                        {
                            report.err(format!("{who}: `{key}` должен начинаться с http(s)://"));
                        }
                    }
                }
            }
        }
    }

    // --- subtitle_sources & localization (RU subtitles + voice) ---
    if let Some(sources) = root_obj.get("subtitle_sources").and_then(Value::as_array) {
        let mut seen = BTreeSet::new();
        for item in sources {
            let Some(obj) = as_obj(item) else {
                report.err("subtitle_sources: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(&mut report, &mut seen, "subtitle_sources", obj) else {
                continue;
            };
            let who = format!("subtitle_sources.{id}");
            let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
            if !enabled {
                continue;
            }
            match str_field(obj, "type") {
                Some("stremio_addons") | Some("opensubtitles_v3") | None => {}
                Some(other) => report.err(format!(
                    "{who}: неизвестный type `{other}` (ожидается stremio_addons)"
                )),
            }
            match str_field(obj, "base_url") {
                Some(url) if url.starts_with("http://") || url.starts_with("https://") => {}
                _ => report.err(format!("{who}: base_url должен начинаться с http(s)://")),
            }
        }
    }
    if let Some(localization) = root_obj.get("localization").and_then(as_obj) {
        let enabled = localization
            .get("enabled")
            .and_then(Value::as_bool)
            .unwrap_or(false);
        if enabled {
            let lang = str_field(localization, "target_language").unwrap_or("");
            if lang.len() < 2 || lang.len() > 3 {
                report.err("localization.target_language должен быть кодом языка (например ru)");
            }
            if let Some(translation) = localization.get("translation").and_then(as_obj) {
                let engine = str_field(translation, "engine").unwrap_or("");
                if !engine.is_empty() && engine != "bergamot" {
                    report.err(format!(
                        "localization.translation.engine: поддерживается только bergamot (получено `{engine}`)"
                    ));
                }
                match translation.get("models").and_then(Value::as_array) {
                    Some(models) if !models.is_empty() => {
                        for model in models {
                            let Some(m) = as_obj(model) else {
                                report.err(
                                    "localization.translation.models: элемент должен быть объектом",
                                );
                                continue;
                            };
                            let from = str_field(m, "from").unwrap_or("");
                            let to = str_field(m, "to").unwrap_or("");
                            if from.len() < 2
                                || from.len() > 3
                                || to.len() < 2
                                || to.len() > 3
                                || from == to
                            {
                                report.err(
                                    "localization.translation.models: некорректная пара языков",
                                );
                            }
                            for key in ["model_url", "lex_url", "vocab_url"] {
                                if let Some(url) = str_field(m, key) {
                                    if !url.is_empty()
                                        && !(url.starts_with("http://")
                                            || url.starts_with("https://"))
                                    {
                                        report.err(format!(
                                            "localization.translation.models: `{key}` должен быть http(s) URL"
                                        ));
                                    }
                                }
                            }
                        }
                    }
                    _ => report.err("localization.translation.models: нужна хотя бы одна модель"),
                }
            } else {
                report.err("localization.translation отсутствует");
            }
            if let Some(tts) = localization.get("tts").and_then(as_obj) {
                let engine = str_field(tts, "engine").unwrap_or("");
                if !engine.is_empty() && engine != "piper" {
                    report.err(format!(
                        "localization.tts.engine: поддерживается только piper (получено `{engine}`)"
                    ));
                }
                if str_field(tts, "default_voice")
                    .unwrap_or("")
                    .trim()
                    .is_empty()
                {
                    report.err("localization.tts.default_voice обязателен");
                }
                if let Some(voices) = tts.get("voices").and_then(Value::as_array) {
                    let mut seen = BTreeSet::new();
                    for item in voices {
                        let Some(obj) = as_obj(item) else {
                            report.err("localization.tts.voices: элемент должен быть объектом");
                            continue;
                        };
                        let Some(id) =
                            check_unique_id(&mut report, &mut seen, "localization.tts.voices", obj)
                        else {
                            continue;
                        };
                        let who = format!("localization.tts.voices.{id}");
                        match str_field(obj, "archive_url") {
                            Some(url)
                                if url.starts_with("http://") || url.starts_with("https://") => {}
                            _ => report.err(format!("{who}: archive_url должен быть http(s) URL")),
                        }
                    }
                }
            } else {
                report.err("localization.tts отсутствует");
            }
        }
    }

    // --- intro_markers (skip intro/credits provider) ---
    if let Some(intro) = root_obj.get("intro_markers").and_then(as_obj) {
        if intro
            .get("enabled")
            .and_then(Value::as_bool)
            .unwrap_or(false)
        {
            let provider = str_field(intro, "provider")
                .unwrap_or("theintrodb")
                .to_lowercase();
            if !provider.is_empty() && provider != "theintrodb" {
                report.err(format!(
                    "intro_markers.provider: поддерживается только theintrodb (получено `{provider}`)"
                ));
            }
            match str_field(intro, "base_url") {
                Some(url)
                    if (url.starts_with("http://") || url.starts_with("https://"))
                        && !url.contains("REPLACE_WITH_") => {}
                _ => report.err("intro_markers.base_url должен быть абсолютным http(s) URL"),
            }
            if let Some(timeout) = intro.get("timeout_ms").and_then(Value::as_i64) {
                if !(0..=30000).contains(&timeout) {
                    report.err("intro_markers.timeout_ms должен быть в диапазоне 0..30000");
                }
            }
            if let Some(ttl) = intro.get("cache_ttl_minutes").and_then(Value::as_i64) {
                if ttl < 0 {
                    report.err("intro_markers.cache_ttl_minutes не может быть отрицательным");
                }
            }
        }
    }

    // --- adult_vault_sources ---
    let Some(vault) = root_obj.get("adult_vault_sources").and_then(as_obj) else {
        report.err("нет объекта `adult_vault_sources`");
        return report.finish("manifest");
    };
    for flag in [
        "isolated",
        "require_vault_token",
        "disable_disk_thumbnail_cache",
        "disable_global_history",
    ] {
        if vault.get(flag) != Some(&Value::Bool(true)) {
            report.err(format!("adult_vault_sources.{flag} обязан быть true"));
        }
    }
    match vault.get("torrent_indexers").and_then(Value::as_array) {
        Some(list) if !list.is_empty() => {
            for item in list {
                let Some(id) = item.as_str() else {
                    report
                        .err("adult_vault_sources.torrent_indexers: элементы должны быть строками");
                    continue;
                };
                match indexers.get(id) {
                    None => report.err(format!(
                        "adult_vault_sources.torrent_indexers: `{id}` не описан в preconfigured_indexers"
                    )),
                    Some(false) => report.err(format!(
                        "adult_vault_sources.torrent_indexers: `{id}` не имеет isolated_vault: true"
                    )),
                    Some(true) => {}
                }
            }
        }
        _ => report.err("adult_vault_sources.torrent_indexers должен быть непустым массивом"),
    }
    let mut http_adapters: BTreeSet<String> = BTreeSet::new();
    match vault.get("http_adapters").and_then(Value::as_array) {
        Some(list) if !list.is_empty() => {
            for item in list {
                let Some(id) = item.as_str() else {
                    report.err("adult_vault_sources.http_adapters: элементы должны быть строками");
                    continue;
                };
                http_adapters.insert(id.to_string());
            }
        }
        _ => report.err("adult_vault_sources.http_adapters должен быть непустым массивом"),
    }
    let mut tube_enabled: BTreeSet<String> = BTreeSet::new();
    if let Some(tube) = vault.get("tube_adapters").and_then(Value::as_array) {
        let mut seen = BTreeSet::new();
        for item in tube {
            let Some(obj) = as_obj(item) else {
                report.err("adult_vault_sources.tube_adapters: элемент должен быть объектом");
                continue;
            };
            let Some(id) = check_unique_id(
                &mut report,
                &mut seen,
                "adult_vault_sources.tube_adapters",
                obj,
            ) else {
                continue;
            };
            let who = format!("adult_vault_sources.tube_adapters.{id}");
            let enabled = obj.get("enabled").and_then(Value::as_bool) == Some(true);
            if enabled {
                tube_enabled.insert(id);
                match str_field(obj, "base_url") {
                    Some(url) if url.starts_with("http://") || url.starts_with("https://") => {}
                    _ => report.err(format!(
                        "{who}: base_url обязателен и должен быть http(s) URL"
                    )),
                }
            }
        }
    }
    for id in &http_adapters {
        if !tube_enabled.contains(id) {
            report.err(format!(
                "adult_vault_sources.http_adapters: `{id}` не описан среди включённых tube_adapters"
            ));
        }
    }

    report.notes.push(
        "манифест проверен: версия, failover_policy, провайдеры, категории, изоляция Vault"
            .to_string(),
    );
    report.finish("manifest")
}
