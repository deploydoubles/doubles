use std::path::Path;

pub const VARIABLES: [&str; 5] = [
    "RAILWAY_GIT_COMMIT_SHA",
    "RENDER_GIT_COMMIT",
    "VERCEL_GIT_COMMIT_SHA",
    "SOURCE_VERSION",
    "DEPLOY_COMMIT",
];

fn normalize(value: &str) -> String {
    let value = value.trim().to_ascii_lowercase();
    if matches!(value.len(), 40 | 64) && value.bytes().all(|b| b.is_ascii_hexdigit()) {
        value
    } else {
        String::new()
    }
}

fn read(path: impl AsRef<Path>) -> String {
    std::fs::read(path)
        .ok()
        .filter(|b| b.len() <= 1024 * 1024)
        .and_then(|b| String::from_utf8(b).ok())
        .unwrap_or_default()
        .trim()
        .into()
}

pub fn resolve(root: &Path) -> String {
    resolve_with(root, |name| std::env::var(name).unwrap_or_default())
}

pub fn resolve_with(root: &Path, getenv: impl Fn(&str) -> String) -> String {
    for name in VARIABLES {
        let value = normalize(&getenv(name));
        if !value.is_empty() {
            return value;
        }
    }
    let value = normalize(&read(root.join("REVISION")));
    if !value.is_empty() {
        return value;
    }
    let mut dir = root.join(".git");
    if dir.is_file() {
        let pointer = read(&dir);
        let Some(pointer) = pointer.strip_prefix("gitdir:") else {
            return String::new();
        };
        dir = root.join(pointer.trim());
    }
    let head = read(dir.join("HEAD"));
    let Some(reference) = head.strip_prefix("ref:") else {
        return normalize(&head);
    };
    let reference = reference.trim();
    if !reference.starts_with("refs/") || reference.contains("..") {
        return String::new();
    }
    let common = read(dir.join("commondir"));
    if !common.is_empty() {
        dir = dir.join(common);
    }
    let value = normalize(&read(dir.join(reference)));
    if !value.is_empty() {
        return value;
    }
    for line in read(dir.join("packed-refs")).lines() {
        let fields: Vec<_> = line.split_whitespace().collect();
        if fields.len() == 2 && fields[1] == reference {
            return normalize(fields[0]);
        }
    }
    String::new()
}

pub fn failure(value: &str, mode: &str, commit: &str) -> bool {
    matches!(mode, "boot" | "500" | "slow-boot")
        && !commit.is_empty()
        && value
            .split_once('@')
            .is_some_and(|(m, c)| m == mode && c == commit && !c.contains('@'))
}
