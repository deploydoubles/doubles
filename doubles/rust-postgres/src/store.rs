use serde::{Serialize, de::DeserializeOwned};
use std::{
    fs::{self, File, OpenOptions},
    io::{self, Write},
    path::{Path, PathBuf},
    sync::atomic::{AtomicU64, Ordering},
};

#[derive(Clone, Debug)]
pub struct Store {
    pub directory: PathBuf,
}

pub fn key(commit: &str) -> &str {
    if commit.is_empty() { "unknown" } else { commit }
}

#[derive(Serialize, serde::Deserialize)]
pub struct Boot {
    pub at: i64,
}

// Every temporary file is removed on success and on error.
struct Temporary(PathBuf);
impl Drop for Temporary {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.0);
    }
}

impl Store {
    pub fn new(directory: impl AsRef<Path>) -> Self {
        Self {
            directory: directory.as_ref().into(),
        }
    }
    fn path(&self, name: &str) -> PathBuf {
        assert!(valid_name(name), "invalid report store name");
        self.directory.join(format!("{name}.json"))
    }
    pub fn read<T: DeserializeOwned>(&self, name: &str) -> Option<T> {
        fs::read(self.path(name))
            .ok()
            .and_then(|b| serde_json::from_slice(&b).ok())
    }
    fn temporary(&self, value: &impl Serialize) -> io::Result<Temporary> {
        static NEXT: AtomicU64 = AtomicU64::new(0);
        fs::create_dir_all(&self.directory)?;
        let bytes = serde_json::to_vec(value)?;
        loop {
            let path = self.directory.join(format!(
                ".report-{}-{}.tmp",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::Relaxed)
            ));
            match OpenOptions::new().write(true).create_new(true).open(&path) {
                Ok(mut file) => {
                    let temporary = Temporary(path);
                    file.write_all(&bytes)?;
                    file.flush()?;
                    return Ok(temporary);
                }
                Err(e) if e.kind() == io::ErrorKind::AlreadyExists => continue,
                Err(e) => return Err(e),
            }
        }
    }
    pub fn write(&self, name: &str, value: &impl Serialize) -> io::Result<()> {
        let temporary = self.temporary(value)?;
        fs::rename(&temporary.0, self.path(name))
    }
    pub fn boot(&self, name: &str, at: i64) -> io::Result<i64> {
        if let Some(marker) = self.read::<Boot>(name).filter(|b| b.at > 0) {
            return Ok(marker.at);
        }
        let temporary = self.temporary(&Boot { at })?;
        match fs::hard_link(&temporary.0, self.path(name)) {
            Ok(()) => {}
            Err(e) if e.kind() == io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e),
        }
        self.read::<Boot>(name)
            .filter(|b| b.at > 0)
            .map(|b| b.at)
            .ok_or_else(|| io::Error::other("report store unavailable"))
    }
    pub fn delete(&self, name: &str) {
        let _ = fs::remove_file(self.path(name));
    }
    pub fn names(&self, prefix: &str) -> Vec<String> {
        let mut names: Vec<_> = fs::read_dir(&self.directory)
            .into_iter()
            .flatten()
            .filter_map(Result::ok)
            .filter_map(|entry| {
                entry
                    .file_name()
                    .to_str()
                    .and_then(|s| s.strip_suffix(".json"))
                    .map(String::from)
            })
            .filter(|s| s.starts_with(prefix) && valid_name(s))
            .collect();
        names.sort();
        names
    }
    // File::lock is an OS advisory lock, shared by daemons and separate cron processes.
    // Dropping the handle (including process exit) releases it.
    pub fn lock(&self) -> io::Result<File> {
        fs::create_dir_all(&self.directory)?;
        let file = OpenOptions::new()
            .create(true)
            .truncate(false)
            .read(true)
            .write(true)
            .open(self.directory.join(".runner.lock"))?;
        file.lock()?;
        Ok(file)
    }
}

fn valid_name(name: &str) -> bool {
    let mut b = name.bytes();
    b.next()
        .is_some_and(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
        && b.all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b"._-".contains(&b))
}
