#![allow(dead_code)]
use rust_postgres::{checks, config::Config, schedule::Runner, store::Store};
use std::{
    path::{Path, PathBuf},
    sync::atomic::{AtomicU64, Ordering},
};
pub const COMMIT: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
pub const OTHER: &str = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
pub struct Temp(pub PathBuf);
impl Temp {
    pub fn new() -> Self {
        static NEXT: AtomicU64 = AtomicU64::new(0);
        loop {
            let p = std::env::temp_dir().join(format!(
                "dd-rust-{}-{}",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::Relaxed)
            ));
            match std::fs::create_dir(&p) {
                Ok(()) => return Self(p),
                Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => continue,
                Err(e) => panic!("temporary directory failed: {e}"),
            }
        }
    }
}
impl Drop for Temp {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}
pub fn write(path: impl AsRef<Path>, value: &str) {
    let path = path.as_ref();
    std::fs::create_dir_all(path.parent().unwrap()).unwrap();
    std::fs::write(path, value).unwrap();
}
pub fn config(root: &Path) -> Config {
    Config::load_with(root, |_| String::new())
}
pub fn setup() -> (Temp, Config, Store, Runner) {
    let temp = Temp::new();
    let mut c = config(&temp.0);
    c.name = "rust-postgres".into();
    c.double = "rust-postgres".into();
    let s = Store::new(c.store_path());
    let r = Runner {
        config: c.clone(),
        commit: COMMIT.into(),
    };
    (temp, c, s, r)
}
pub async fn run(r: &Runner, now: i64, boot: bool) {
    r.once_with(now, boot, || async {
        ["database", "env", "storage"]
            .into_iter()
            .map(|n| (n.into(), checks::pass("ok")))
            .collect()
    })
    .await
    .unwrap();
}
