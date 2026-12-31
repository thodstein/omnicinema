//! APK signing-scheme guard.
//!
//! Verifies that an APK is signed with all three Android signature schemes:
//! * v1 (JAR signing: `META-INF/MANIFEST.MF` + `*.SF` + `*.RSA|DSA|EC`) —
//!   required by Huawei/HarmonyOS package analyzers;
//! * v2 (`APK Signature Scheme v2` block id `0x7109871a`);
//! * v3 (`APK Signature Scheme v3` block id `0xf05368c0`, or v3.1 `0x1b93ad61`).
//!
//! The parser reads the ZIP end-of-central-directory record, the central
//! directory and the APK Signing Block directly, without external tools.

use std::fs;
use std::path::Path;

const EOCD_SIG: u32 = 0x0605_4b50;
const CENTRAL_SIG: u32 = 0x0201_4b50;
const APK_SIG_BLOCK_MAGIC: &[u8; 16] = b"APK Sig Block 42";
const SCHEME_V2_ID: u32 = 0x7109_871a;
const SCHEME_V3_ID: u32 = 0xf053_68c0;
const SCHEME_V3_1_ID: u32 = 0x1b93_ad61;
const EOCD_MIN_SIZE: usize = 22;
const EOCD_MAX_COMMENT: usize = 0xffff;

/// Result of inspecting one APK.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ApkSigningReport {
    pub v1_jar: bool,
    pub v2: bool,
    pub v3: bool,
}

impl ApkSigningReport {
    pub fn all_ok(&self) -> bool {
        self.v1_jar && self.v2 && self.v3
    }

    pub fn summary(&self) -> String {
        format!("v1(JAR)={} v2={} v3={}", self.v1_jar, self.v2, self.v3)
    }

    pub fn missing(&self) -> Vec<&'static str> {
        let mut out = Vec::new();
        if !self.v1_jar {
            out.push("v1(JAR)");
        }
        if !self.v2 {
            out.push("v2");
        }
        if !self.v3 {
            out.push("v3");
        }
        out
    }
}

fn read_u16(data: &[u8], off: usize) -> Result<u16, String> {
    let slice = data
        .get(
            off..off
                .checked_add(2)
                .ok_or_else(|| "смещение вне файла".to_string())?,
        )
        .ok_or_else(|| "APK обрезан".to_string())?;
    Ok(u16::from_le_bytes([slice[0], slice[1]]))
}

fn read_u32(data: &[u8], off: usize) -> Result<u32, String> {
    let slice = data
        .get(
            off..off
                .checked_add(4)
                .ok_or_else(|| "смещение вне файла".to_string())?,
        )
        .ok_or_else(|| "APK обрезан".to_string())?;
    Ok(u32::from_le_bytes([slice[0], slice[1], slice[2], slice[3]]))
}

fn read_u64(data: &[u8], off: usize) -> Result<u64, String> {
    let slice = data
        .get(
            off..off
                .checked_add(8)
                .ok_or_else(|| "смещение вне файла".to_string())?,
        )
        .ok_or_else(|| "APK обрезан".to_string())?;
    Ok(u64::from_le_bytes([
        slice[0], slice[1], slice[2], slice[3], slice[4], slice[5], slice[6], slice[7],
    ]))
}

/// Finds the ZIP end-of-central-directory offset (handles archive comments).
fn find_eocd(data: &[u8]) -> Option<usize> {
    if data.len() < EOCD_MIN_SIZE {
        return None;
    }
    let min = data.len().saturating_sub(EOCD_MIN_SIZE + EOCD_MAX_COMMENT);
    let mut pos = data.len() - EOCD_MIN_SIZE;
    loop {
        if read_u32(data, pos).ok()? == EOCD_SIG {
            let comment_len = read_u16(data, pos + 20).ok()? as usize;
            if pos + EOCD_MIN_SIZE + comment_len == data.len() {
                return Some(pos);
            }
        }
        if pos == min {
            return None;
        }
        pos -= 1;
    }
}

fn parse_central_directory_names(
    data: &[u8],
    cd_offset: usize,
    entries_total: usize,
) -> Result<Vec<String>, String> {
    let mut names = Vec::with_capacity(entries_total.min(4096));
    let mut pos = cd_offset;
    for _ in 0..entries_total {
        if read_u32(data, pos)? != CENTRAL_SIG {
            return Err("повреждён central directory APK".to_string());
        }
        let name_len = read_u16(data, pos + 28)? as usize;
        let extra_len = read_u16(data, pos + 30)? as usize;
        let comment_len = read_u16(data, pos + 32)? as usize;
        let name_start = pos + 46;
        let name_end = name_start
            .checked_add(name_len)
            .ok_or_else(|| "APK обрезан".to_string())?;
        let name_bytes = data
            .get(name_start..name_end)
            .ok_or_else(|| "APK обрезан".to_string())?;
        names.push(String::from_utf8_lossy(name_bytes).into_owned());
        pos = name_end
            .checked_add(extra_len)
            .and_then(|v| v.checked_add(comment_len))
            .ok_or_else(|| "APK обрезан".to_string())?;
    }
    Ok(names)
}

/// JAR (v1) signing requires MANIFEST.MF, a `.SF` signature file and the
/// matching `.RSA`/`.DSA`/`.EC` signature block in `META-INF/`.
fn has_jar_signature(names: &[String]) -> bool {
    let mut has_manifest = false;
    let mut sf_bases: Vec<String> = Vec::new();
    let mut block_bases: Vec<String> = Vec::new();
    for name in names {
        let upper = name.replace('\\', "/").to_ascii_uppercase();
        if upper == "META-INF/MANIFEST.MF" {
            has_manifest = true;
            continue;
        }
        let Some(rest) = upper.strip_prefix("META-INF/") else {
            continue;
        };
        if rest.contains('/') {
            continue;
        }
        if let Some(base) = rest.strip_suffix(".SF") {
            sf_bases.push(base.to_string());
        } else if let Some(base) = rest
            .strip_suffix(".RSA")
            .or_else(|| rest.strip_suffix(".DSA"))
            .or_else(|| rest.strip_suffix(".EC"))
        {
            block_bases.push(base.to_string());
        }
    }
    has_manifest && sf_bases.iter().any(|base| block_bases.contains(base))
}

/// Reads scheme ids from the APK Signing Block located right before the
/// central directory. Returns `(v2, v3)`.
fn signing_block_schemes(data: &[u8], cd_offset: usize) -> Result<(bool, bool), String> {
    if cd_offset < 32 {
        return Ok((false, false));
    }
    if data.get(cd_offset - 16..cd_offset) != Some(&APK_SIG_BLOCK_MAGIC[..]) {
        return Ok((false, false));
    }
    let footer_size = read_u64(data, cd_offset - 24)?;
    if footer_size < 24 {
        return Err("некорректный размер APK Signing Block".to_string());
    }
    let total = footer_size
        .checked_add(8)
        .ok_or_else(|| "некорректный размер APK Signing Block".to_string())?;
    let total_usize =
        usize::try_from(total).map_err(|_| "некорректный размер APK Signing Block".to_string())?;
    if total_usize > cd_offset {
        return Err("APK Signing Block выходит за границы файла".to_string());
    }
    let block_start = cd_offset - total_usize;
    let header_size = read_u64(data, block_start)?;
    if header_size != footer_size {
        return Err("размеры APK Signing Block не совпадают".to_string());
    }
    let pairs_end = cd_offset - 24;
    let mut pos = block_start + 8;
    let mut v2 = false;
    let mut v3 = false;
    while pos < pairs_end {
        let pair_len = read_u64(data, pos)?;
        if pair_len < 4 {
            return Err("некорректная длина пары APK Signing Block".to_string());
        }
        let pair_len_usize = usize::try_from(pair_len)
            .map_err(|_| "некорректная длина пары APK Signing Block".to_string())?;
        let pair_end = pos
            .checked_add(8)
            .and_then(|v| v.checked_add(pair_len_usize))
            .ok_or_else(|| "APK Signing Block выходит за границы файла".to_string())?;
        if pair_end > pairs_end {
            return Err("APK Signing Block выходит за границы файла".to_string());
        }
        let id = read_u32(data, pos + 8)?;
        match id {
            SCHEME_V2_ID => v2 = true,
            SCHEME_V3_ID | SCHEME_V3_1_ID => v3 = true,
            _ => {}
        }
        pos = pair_end;
    }
    Ok((v2, v3))
}

/// Inspects APK bytes and reports which signature schemes are present.
pub fn inspect_apk_bytes(data: &[u8]) -> Result<ApkSigningReport, String> {
    let eocd =
        find_eocd(data).ok_or_else(|| "не найден EOCD ZIP (файл не является APK)".to_string())?;
    let entries_total = read_u16(data, eocd + 10)? as usize;
    let cd_size = read_u32(data, eocd + 12)? as usize;
    let cd_offset = read_u32(data, eocd + 16)? as usize;
    let cd_end = cd_offset
        .checked_add(cd_size)
        .ok_or_else(|| "повреждён central directory APK".to_string())?;
    if cd_end > data.len() || cd_offset > eocd {
        return Err("повреждён central directory APK".to_string());
    }
    let names = parse_central_directory_names(data, cd_offset, entries_total)?;
    let v1_jar = has_jar_signature(&names);
    let (v2, v3) = signing_block_schemes(data, cd_offset)?;
    Ok(ApkSigningReport { v1_jar, v2, v3 })
}

/// Inspects a single APK file.
pub fn inspect_apk(path: &Path) -> Result<ApkSigningReport, String> {
    let data =
        fs::read(path).map_err(|e| format!("не удалось прочитать {}: {e}", path.display()))?;
    inspect_apk_bytes(&data)
}

/// CLI entry point: `oc-guard apk-signing <apk>...`.
pub fn run(paths: &[String]) -> i32 {
    if paths.is_empty() {
        eprintln!("usage: oc-guard apk-signing <apk>... [--root <dir>]");
        return 2;
    }
    let mut failed = 0usize;
    for raw in paths {
        let path = Path::new(raw);
        match inspect_apk(path) {
            Ok(report) if report.all_ok() => {
                println!(
                    "[oc-guard] apk-signing: OK {} ({})",
                    path.display(),
                    report.summary()
                );
            }
            Ok(report) => {
                failed += 1;
                eprintln!(
                    "[oc-guard] apk-signing: FAIL {} ({}) — отсутствуют схемы: {}",
                    path.display(),
                    report.summary(),
                    report.missing().join(", ")
                );
            }
            Err(err) => {
                failed += 1;
                eprintln!("[oc-guard] apk-signing: FAIL {} — {err}", path.display());
            }
        }
    }
    if failed == 0 {
        println!(
            "[oc-guard] apk-signing: OK ({}/{})",
            paths.len(),
            paths.len()
        );
        0
    } else {
        eprintln!(
            "[oc-guard] apk-signing: FAIL ({failed} из {} файлов)",
            paths.len()
        );
        1
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Builds a minimal synthetic APK: local-file placeholder, optional APK
    /// Signing Block with the given scheme ids, central directory and EOCD.
    fn build_apk(entries: &[&str], schemes: &[u32]) -> Vec<u8> {
        let mut out: Vec<u8> = vec![0u8; 16];
        if !schemes.is_empty() {
            let mut pairs: Vec<u8> = Vec::new();
            for id in schemes {
                let pair_len: u64 = 4 + 4;
                pairs.extend_from_slice(&pair_len.to_le_bytes());
                pairs.extend_from_slice(&id.to_le_bytes());
                pairs.extend_from_slice(&[0xAAu8; 4]);
            }
            let block_size: u64 = (pairs.len() + 8 + 16) as u64;
            out.extend_from_slice(&block_size.to_le_bytes());
            out.extend_from_slice(&pairs);
            out.extend_from_slice(&block_size.to_le_bytes());
            out.extend_from_slice(APK_SIG_BLOCK_MAGIC);
        }
        let cd_offset = out.len();
        let mut cd: Vec<u8> = Vec::new();
        for name in entries {
            let name_bytes = name.as_bytes();
            let mut header = vec![0u8; 46];
            header[0..4].copy_from_slice(&CENTRAL_SIG.to_le_bytes());
            header[28..30].copy_from_slice(&(name_bytes.len() as u16).to_le_bytes());
            cd.extend_from_slice(&header);
            cd.extend_from_slice(name_bytes);
        }
        let cd_size = cd.len();
        out.extend_from_slice(&cd);
        let mut eocd = vec![0u8; EOCD_MIN_SIZE];
        eocd[0..4].copy_from_slice(&EOCD_SIG.to_le_bytes());
        eocd[8..10].copy_from_slice(&(entries.len() as u16).to_le_bytes());
        eocd[10..12].copy_from_slice(&(entries.len() as u16).to_le_bytes());
        eocd[12..16].copy_from_slice(&(cd_size as u32).to_le_bytes());
        eocd[16..20].copy_from_slice(&(cd_offset as u32).to_le_bytes());
        out.extend_from_slice(&eocd);
        out
    }

    #[test]
    fn accepts_apk_with_v1_v2_and_v3() {
        let apk = build_apk(
            &[
                "AndroidManifest.xml",
                "META-INF/MANIFEST.MF",
                "META-INF/CERT.SF",
                "META-INF/CERT.RSA",
            ],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        let report = inspect_apk_bytes(&apk).unwrap();
        assert!(report.v1_jar);
        assert!(report.v2);
        assert!(report.v3);
        assert!(report.all_ok());
        assert!(report.missing().is_empty());
    }

    #[test]
    fn rejects_v2_v3_only_apk_without_jar_signature() {
        // Mirrors the broken Huawei/HarmonyOS build: v2+v3 but no META-INF.
        let apk = build_apk(
            &["AndroidManifest.xml", "classes.dex"],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        let report = inspect_apk_bytes(&apk).unwrap();
        assert!(!report.v1_jar);
        assert!(report.v2 && report.v3);
        assert!(!report.all_ok());
        assert_eq!(report.missing(), vec!["v1(JAR)"]);
        assert!(report.summary().contains("v1(JAR)=false"));
    }

    #[test]
    fn rejects_v1_only_apk_without_signing_block() {
        let apk = build_apk(
            &[
                "AndroidManifest.xml",
                "META-INF/MANIFEST.MF",
                "META-INF/CERT.SF",
                "META-INF/CERT.RSA",
            ],
            &[],
        );
        let report = inspect_apk_bytes(&apk).unwrap();
        assert!(report.v1_jar);
        assert!(!report.v2 && !report.v3);
        assert_eq!(report.missing(), vec!["v2", "v3"]);
    }

    #[test]
    fn rejects_when_v3_scheme_is_missing() {
        let apk = build_apk(
            &[
                "META-INF/MANIFEST.MF",
                "META-INF/CERT.SF",
                "META-INF/CERT.RSA",
            ],
            &[SCHEME_V2_ID],
        );
        let report = inspect_apk_bytes(&apk).unwrap();
        assert!(!report.v3);
        assert_eq!(report.missing(), vec!["v3"]);
    }

    #[test]
    fn accepts_ec_and_dsa_jar_signature_blocks_and_case_insensitive_names() {
        for block in ["META-INF/cert.ec", "META-INF/CERT.DSA"] {
            let apk = build_apk(
                &["META-INF/manifest.mf", "META-INF/Cert.sf", block],
                &[SCHEME_V2_ID, SCHEME_V3_1_ID],
            );
            let report = inspect_apk_bytes(&apk).unwrap();
            assert!(report.v1_jar, "expected v1 for {block}");
            assert!(report.v2 && report.v3, "expected v2/v3 for {block}");
        }
    }

    #[test]
    fn rejects_jar_signature_without_matching_block_or_manifest() {
        let sf_only = build_apk(
            &["META-INF/MANIFEST.MF", "META-INF/CERT.SF"],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        assert!(!inspect_apk_bytes(&sf_only).unwrap().v1_jar);
        let no_manifest = build_apk(
            &["META-INF/CERT.SF", "META-INF/CERT.RSA"],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        assert!(!inspect_apk_bytes(&no_manifest).unwrap().v1_jar);
        let mismatched = build_apk(
            &["META-INF/MANIFEST.MF", "META-INF/A.SF", "META-INF/B.RSA"],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        assert!(!inspect_apk_bytes(&mismatched).unwrap().v1_jar);
    }

    #[test]
    fn handles_eocd_comment_and_rejects_garbage() {
        let mut apk = build_apk(
            &[
                "META-INF/MANIFEST.MF",
                "META-INF/CERT.SF",
                "META-INF/CERT.RSA",
            ],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        let comment = b"release build";
        let mut eocd_comment = Vec::new();
        let len = apk.len();
        // Patch EOCD comment length and append comment bytes.
        apk[len - 2] = comment.len() as u8;
        apk[len - 1] = 0;
        eocd_comment.extend_from_slice(comment);
        apk.extend_from_slice(&eocd_comment);
        let report = inspect_apk_bytes(&apk).unwrap();
        assert!(report.all_ok());
        assert!(inspect_apk_bytes(b"not an apk").is_err());
    }

    #[test]
    fn rejects_corrupted_signing_block_sizes() {
        let mut apk = build_apk(
            &[
                "META-INF/MANIFEST.MF",
                "META-INF/CERT.SF",
                "META-INF/CERT.RSA",
            ],
            &[SCHEME_V2_ID, SCHEME_V3_ID],
        );
        // Corrupt the first pair length inside the signing block (right after the
        // 16-byte dummy prefix and the 8-byte block-size header).
        let pair_len_offset = 16 + 8;
        apk[pair_len_offset] = 0;
        apk[pair_len_offset + 1] = 0;
        apk[pair_len_offset + 2] = 0;
        apk[pair_len_offset + 3] = 0;
        assert!(inspect_apk_bytes(&apk).is_err());
    }
}
