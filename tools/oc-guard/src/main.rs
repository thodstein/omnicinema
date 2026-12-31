mod apk;
mod hygiene;
mod manifest;
mod openapi;
mod skills;
mod structure;
mod util;

use std::path::PathBuf;

fn usage() -> ! {
    eprintln!(
        "usage: oc-guard <all|structure|manifest|openapi|no-python|stubs|secrets|skills|apk-signing <apk>...> [--root <dir>]"
    );
    std::process::exit(2);
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mut cmd: Option<String> = None;
    let mut root: Option<String> = None;
    let mut extra: Vec<String> = Vec::new();
    let mut i = 0;
    while i < args.len() {
        let arg = args[i].as_str();
        if arg == "--root" {
            i += 1;
            if i >= args.len() {
                usage();
            }
            root = Some(args[i].clone());
        } else if let Some(rest) = arg.strip_prefix("--root=") {
            root = Some(rest.to_string());
        } else if arg == "-h" || arg == "--help" {
            usage();
        } else if cmd.is_none() {
            cmd = Some(arg.to_string());
        } else {
            extra.push(arg.to_string());
        }
        i += 1;
    }

    let base = match root {
        Some(value) => PathBuf::from(value),
        None => std::env::current_dir().unwrap_or_else(|_| PathBuf::from(".")),
    };
    let base = base.canonicalize().unwrap_or(base);
    let Some(cmd) = cmd else { usage() };
    if cmd != "apk-signing" && !extra.is_empty() {
        usage();
    }

    let code = match cmd.as_str() {
        "all" => {
            let checks: [(&str, fn(&std::path::Path) -> i32); 7] = [
                ("structure", structure::run),
                ("manifest", manifest::run),
                ("openapi", openapi::run),
                ("no-python", hygiene::run_no_python),
                ("stubs", hygiene::run_stubs),
                ("secrets", hygiene::run_secrets),
                ("skills", skills::run),
            ];
            let mut failed = 0usize;
            for (_, check) in checks {
                let result = check(&base);
                if result != 0 {
                    failed += 1;
                }
            }
            if failed == 0 {
                println!("[oc-guard] ALL: OK (7/7 проверок пройдено)");
                0
            } else {
                println!(
                    "[oc-guard] ALL: FAIL ({failed} из {} проверок с ошибками)",
                    checks.len()
                );
                1
            }
        }
        "structure" => structure::run(&base),
        "manifest" => manifest::run(&base),
        "openapi" => openapi::run(&base),
        "no-python" => hygiene::run_no_python(&base),
        "stubs" => hygiene::run_stubs(&base),
        "secrets" => hygiene::run_secrets(&base),
        "skills" => skills::run(&base),
        "apk-signing" => apk::run(&extra),
        _ => usage(),
    };
    std::process::exit(code);
}
