use serde::Deserialize;
use std::{
    collections::BTreeMap,
    path::{Path, PathBuf},
};

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Declaration {
    pub expected: String,
    pub required: Vec<String>,
}

#[derive(Clone, Debug, Default, Deserialize)]
#[serde(default)]
pub struct Config {
    pub tier: String,
    pub name: String,
    pub double: String,
    pub checks: BTreeMap<String, Declaration>,
    pub store_path: String,
    pub storage_marker_path: String,
    #[serde(skip)]
    pub root: PathBuf,
    #[serde(skip)]
    pub token: String,
    #[serde(skip)]
    pub run_id: String,
}

impl Config {
    pub fn load(root: impl AsRef<Path>) -> Self {
        Self::load_with(root.as_ref(), |name| {
            std::env::var(name).unwrap_or_default()
        })
    }

    pub fn load_with(root: &Path, getenv: impl Fn(&str) -> String) -> Self {
        let mut c = Self::default();
        for name in [
            "database",
            "scheduler",
            "scheduler.release",
            "storage",
            "env",
        ] {
            c.checks.insert(name.into(), Declaration::default());
        }
        c.checks.get_mut("database").unwrap().expected = "postgres".into();
        if let Some(file) = std::fs::read(root.join("deploy-report.config.json"))
            .ok()
            .and_then(|b| serde_json::from_slice::<Self>(&b).ok())
        {
            c.tier = file.tier;
            c.name = file.name;
            c.double = file.double;
            c.store_path = file.store_path;
            c.storage_marker_path = file.storage_marker_path;
            for (name, mut declaration) in file.checks {
                if let std::collections::btree_map::Entry::Occupied(mut entry) =
                    c.checks.entry(name)
                {
                    if entry.key() == "env" {
                        declaration.required.retain(|name| valid_env_name(name));
                    }
                    entry.insert(declaration);
                }
            }
        }
        c.root = root.into();
        c.token = getenv("DEPLOY_REPORT_TOKEN");
        c.run_id = getenv("DEPLOY_RUN_ID");
        c
    }

    pub fn store_path(&self) -> PathBuf {
        self.path(&self.store_path, "storage/deploy-report")
    }

    pub fn marker_path(&self) -> PathBuf {
        self.path(&self.storage_marker_path, "storage/app/deploy-report")
    }

    fn path(&self, committed: &str, fallback: &str) -> PathBuf {
        self.root.join(if committed.is_empty() {
            fallback
        } else {
            committed
        })
    }
}

pub fn valid_env_name(name: &str) -> bool {
    let mut bytes = name.bytes();
    bytes.next().is_some_and(|b| b.is_ascii_uppercase())
        && bytes.all(|b| b.is_ascii_uppercase() || b.is_ascii_digit() || b == b'_')
}
