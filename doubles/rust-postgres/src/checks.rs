use crate::{
    config::{Config, valid_env_name},
    database,
    store::{self, Store},
};
use serde::{Deserialize, Serialize};
use std::{collections::BTreeMap, future::Future, path::Path, time::Duration};

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Result {
    pub status: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub expected: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub observed: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub code: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub detail: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub hint: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub retry_after: u32,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub checked_at: String,
}
fn is_zero(v: &u32) -> bool {
    *v == 0
}
pub type Results = BTreeMap<String, Result>;
pub fn pass(detail: &str) -> Result {
    Result {
        status: "pass".into(),
        detail: detail.into(),
        ..Result::default()
    }
}
pub fn fail(code: &str) -> Result {
    Result {
        status: "fail".into(),
        code: code.into(),
        hint: hint(code).into(),
        ..Result::default()
    }
}
pub fn pending() -> Result {
    Result {
        status: "pending".into(),
        retry_after: 30,
        detail: "waiting for the next scheduled run".into(),
        ..Result::default()
    }
}
pub fn stamp(now: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp(now)
        .expect("valid timestamp")
        .format(&time::format_description::well_known::Rfc3339)
        .expect("valid UTC timestamp")
}
pub fn at(mut result: Result, now: i64) -> Result {
    result.checked_at = stamp(now);
    result
}

pub fn hint(code: &str) -> &'static str {
    match code {
        "database_unreachable" => {
            "The database did not accept a connection. Check that it is running and that the app's connection settings point to it."
        }
        "database_auth_failed" => {
            "The database rejected the app's credentials. Check the database username and password the app is configured with."
        }
        "database_missing" => {
            "The configured database does not exist. Create it, or point the app at the right database name."
        }
        "database_migrations_pending" => {
            "Migrations have not been applied to this database. Run the app's migrations as part of the release."
        }
        "database_write_failed" => {
            "The app connected but could not write and read back a value. Check that its database user may create temporary tables and insert rows."
        }
        "database_write_unsupported" => {
            "The database server does not support temporary tables, so the write test was skipped. Nothing to do unless the app's own writes fail."
        }
        "database_engine_mismatch" => {
            "The app is connected to a different database engine than it declares. Check which database the platform attached and the app's connection settings."
        }
        "database_error" => {
            "The database check failed with an unexpected error. Check the app's own logs for the cause."
        }
        "scheduler_not_running" => {
            "The scheduled checks have not run for this release. Start the app's scheduler for this release."
        }
        "scheduler_results_stale" => {
            "The scheduled checks stopped running more than three minutes ago. Check that the app's scheduler is still running."
        }
        "scheduler_release_mismatch" => {
            "Schedulers from more than one release ran in the same minute, so scheduled jobs run twice. Stop the previous release's scheduler."
        }
        "report_store_unwritable" => {
            "The deploy report could not write to its result store, so no check can be timed. Check that the app's storage directory exists and is writable by the web process and the scheduler."
        }
        "storage_not_writable" => {
            "The app could not write to its persistent storage. Check that the storage directory exists, is writable and is shared between releases."
        }
        "env_missing" => {
            "Required environment variables are missing. Set them in the app's environment and redeploy."
        }
        _ => "",
    }
}

pub fn database_code(error: &sqlx::Error, connecting: bool) -> &'static str {
    if let sqlx::Error::Database(e) = error {
        return state_code(e.code().as_deref().unwrap_or_default());
    }
    if connecting || matches!(error, sqlx::Error::Io(_) | sqlx::Error::PoolTimedOut) {
        "database_unreachable"
    } else {
        "database_error"
    }
}
pub fn state_code(state: &str) -> &'static str {
    match state {
        "3D000" => "database_missing",
        "57P03" => "database_unreachable",
        "42P01" => "database_migrations_pending",
        s if s.starts_with("28") => "database_auth_failed",
        s if s.starts_with("08") => "database_unreachable",
        _ => "database_error",
    }
}

pub fn engine(banner: &str) -> String {
    let Some(prefix) = banner.get(..11) else {
        return "unknown".into();
    };
    if !prefix.eq_ignore_ascii_case("PostgreSQL ") {
        return "unknown".into();
    }
    let mut parts = banner[11..].splitn(2, '.');
    let major = parts.next().unwrap_or_default();
    let minor: String = parts
        .next()
        .unwrap_or_default()
        .chars()
        .take_while(char::is_ascii_digit)
        .collect();
    if major.is_empty() || !major.bytes().all(|b| b.is_ascii_digit()) || minor.is_empty() {
        return "unknown".into();
    }
    format!("postgres {major}.{minor}")
}

// This narrow interface keeps the real runtime queries and the error-path tests together.
pub trait Connection {
    fn text(
        &mut self,
        sql: &'static str,
    ) -> impl Future<Output = std::result::Result<String, sqlx::Error>> + Send;
    fn exec(
        &mut self,
        sql: &'static str,
        value: Option<&str>,
    ) -> impl Future<Output = std::result::Result<(), sqlx::Error>> + Send;
    fn pending(&mut self) -> impl Future<Output = std::result::Result<bool, sqlx::Error>> + Send;
}
impl Connection for sqlx::PgConnection {
    async fn text(&mut self, sql: &'static str) -> std::result::Result<String, sqlx::Error> {
        sqlx::query_scalar(sql).fetch_one(self).await
    }
    async fn exec(
        &mut self,
        sql: &'static str,
        value: Option<&str>,
    ) -> std::result::Result<(), sqlx::Error> {
        let mut query = sqlx::query(sql);
        if let Some(value) = value {
            query = query.bind(value);
        }
        query.execute(self).await.map(|_| ())
    }
    async fn pending(&mut self) -> std::result::Result<bool, sqlx::Error> {
        database::pending(self).await
    }
}
pub async fn database_work(conn: &mut impl Connection) -> Result {
    let banner = match conn.text("SELECT version()").await {
        Ok(banner) => banner,
        Err(e) => {
            return Result {
                expected: "postgres".into(),
                ..fail(database_code(&e, false))
            };
        }
    };
    let observed = engine(&banner);
    let decorate = |mut r: Result| {
        r.expected = "postgres".into();
        r.observed = observed.clone();
        r
    };
    if observed == "unknown" {
        return decorate(fail("database_engine_mismatch"));
    }
    match conn.pending().await {
        Ok(true) => return decorate(fail("database_migrations_pending")),
        Err(e) => return decorate(fail(database_code(&e, false))),
        Ok(false) => {}
    }
    if let Err(e) = conn
        .exec(
            "CREATE TEMPORARY TABLE deploy_report_probe (v VARCHAR(32))",
            None,
        )
        .await
    {
        if e.as_database_error().and_then(|e| e.code()).as_deref() == Some("0A000") {
            return decorate(Result {
                status: "skip".into(),
                ..fail("database_write_unsupported")
            });
        }
        return decorate(fail("database_write_failed"));
    }
    let mut bytes = [0u8; 16];
    if getrandom::fill(&mut bytes).is_err() {
        return decorate(fail("database_write_failed"));
    }
    let value: String = bytes.iter().map(|b| format!("{b:02x}")).collect();
    if conn
        .exec(
            "INSERT INTO pg_temp.deploy_report_probe (v) VALUES ($1)",
            Some(&value),
        )
        .await
        .is_err()
        || conn
            .text("SELECT v FROM pg_temp.deploy_report_probe")
            .await
            .ok()
            .as_deref()
            != Some(&value)
    {
        return decorate(fail("database_write_failed"));
    }
    decorate(pass("connected; no migrations pending; write then read ok"))
}
pub async fn database() -> Result {
    tokio::time::timeout(Duration::from_secs(10), async {
        match database::connect().await {
            Ok(mut conn) => {
                let result = database_work(&mut conn).await;
                use sqlx::Connection;
                let _ = tokio::time::timeout(Duration::from_secs(2), conn.close()).await;
                result
            }
            Err(e) => Result {
                expected: "postgres".into(),
                ..fail(database_code(&e, true))
            },
        }
    })
    .await
    .unwrap_or_else(|_| Result {
        expected: "postgres".into(),
        ..fail("database_unreachable")
    })
}

pub fn env(names: &[String], getenv: impl Fn(&str) -> String) -> Result {
    let missing: Vec<_> = names
        .iter()
        .filter(|n| valid_env_name(n) && getenv(n).is_empty())
        .cloned()
        .collect();
    if !missing.is_empty() {
        return Result {
            detail: format!("missing: {}", missing.join(", ")),
            ..fail("env_missing")
        };
    }
    pass(&format!(
        "{} of {} required variables present",
        names.len(),
        names.len()
    ))
}

#[derive(Default, Deserialize, Serialize)]
struct Marker {
    releases: Vec<String>,
}
pub fn storage(directory: &Path, commit: &str) -> Result {
    let s = Store::new(directory);
    let mut marker: Marker = s.read("marker").unwrap_or_default();
    let key = store::key(commit);
    if !marker.releases.iter().any(|r| r == key) {
        marker.releases.push(key.into());
    }
    if marker.releases.len() > 20 {
        marker.releases.drain(..marker.releases.len() - 20);
    }
    if s.write("marker", &marker).is_err() {
        return fail("storage_not_writable");
    }
    if let Some(read) = s
        .read::<Marker>("marker")
        .filter(|m| m.releases.iter().any(|r| r == key))
    {
        return pass(&format!(
            "writable; markers from {} releases present",
            read.releases.len()
        ));
    }
    fail("storage_not_writable")
}
pub async fn run(c: &Config, commit: &str) -> Results {
    BTreeMap::from([
        ("database".into(), database().await),
        ("storage".into(), storage(&c.marker_path(), commit)),
        (
            "env".into(),
            env(&c.checks["env"].required, |name| {
                std::env::var(name).unwrap_or_default()
            }),
        ),
    ])
}
