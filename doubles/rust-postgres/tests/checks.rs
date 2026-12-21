mod common;
use common::*;
use rust_postgres::{
    checks::{self, Connection},
    store::Store,
};
use sqlx::{
    Error,
    error::{DatabaseError, ErrorKind},
};
use std::{borrow::Cow, error::Error as StdError, fmt};

#[derive(Debug)]
struct StateError(&'static str);
impl fmt::Display for StateError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("secret connection details")
    }
}
impl StdError for StateError {}
impl DatabaseError for StateError {
    fn message(&self) -> &str {
        "secret connection details"
    }
    fn code(&self) -> Option<Cow<'_, str>> {
        Some(Cow::Borrowed(self.0))
    }
    fn as_error(&self) -> &(dyn StdError + Send + Sync + 'static) {
        self
    }
    fn as_error_mut(&mut self) -> &mut (dyn StdError + Send + Sync + 'static) {
        self
    }
    fn into_error(self: Box<Self>) -> Box<dyn StdError + Send + Sync + 'static> {
        self
    }
    fn kind(&self) -> ErrorKind {
        ErrorKind::Other
    }
}
fn error(state: &'static str) -> Error {
    Error::Database(Box::new(StateError(state)))
}
#[test]
fn database_codes_never_use_messages() {
    for (state, want) in [
        ("28P01", "database_auth_failed"),
        ("28000", "database_auth_failed"),
        ("3D000", "database_missing"),
        ("08006", "database_unreachable"),
        ("57P03", "database_unreachable"),
        ("42P01", "database_migrations_pending"),
        ("XX000", "database_error"),
    ] {
        assert_eq!(checks::database_code(&error(state), true), want);
        assert!(!checks::fail(want).hint.contains("secret"));
    }
    assert_eq!(
        checks::database_code(&Error::PoolTimedOut, false),
        "database_unreachable"
    );
    assert_eq!(
        checks::database_code(&Error::Protocol("secret".into()), false),
        "database_error"
    );
}
#[derive(Default)]
struct FakeConnection {
    banner: String,
    value: String,
    pending: bool,
    create_error: Option<Error>,
    wrong: bool,
    statements: Vec<String>,
    banner_error: Option<Error>,
    pending_error: Option<Error>,
    insert_error: bool,
    read_error: bool,
}
impl Connection for FakeConnection {
    async fn text(&mut self, sql: &'static str) -> Result<String, Error> {
        if sql == "SELECT version()" {
            if let Some(e) = self.banner_error.take() {
                return Err(e);
            }
            return Ok(self.banner.clone());
        }
        if self.read_error {
            return Err(Error::Protocol("secret".into()));
        }
        Ok(if self.wrong {
            "wrong".into()
        } else {
            self.value.clone()
        })
    }
    async fn exec(&mut self, sql: &'static str, value: Option<&str>) -> Result<(), Error> {
        self.statements.push(sql.into());
        if sql.starts_with("CREATE TEMPORARY")
            && let Some(e) = self.create_error.take()
        {
            return Err(e);
        }
        if let Some(value) = value {
            if self.insert_error {
                return Err(Error::Protocol("secret".into()));
            }
            self.value = value.into();
        }
        Ok(())
    }
    async fn pending(&mut self) -> Result<bool, Error> {
        if let Some(e) = self.pending_error.take() {
            return Err(e);
        }
        Ok(self.pending)
    }
}
#[tokio::test]
async fn database_check() {
    for (name, banner, pending, create_error, wrong, status, code) in [
        (
            "roundtrip",
            "PostgreSQL 17.6 on secret platform",
            false,
            None,
            false,
            "pass",
            "",
        ),
        (
            "migrations",
            "PostgreSQL 17.6",
            true,
            None,
            false,
            "fail",
            "database_migrations_pending",
        ),
        (
            "engine",
            "other-engine with secret",
            false,
            None,
            false,
            "fail",
            "database_engine_mismatch",
        ),
        (
            "unsupported",
            "PostgreSQL 17.6",
            false,
            Some(error("0A000")),
            false,
            "skip",
            "database_write_unsupported",
        ),
        (
            "readonly",
            "PostgreSQL 17.6",
            false,
            Some(Error::Protocol("secret".into())),
            false,
            "fail",
            "database_write_failed",
        ),
        (
            "wrong read",
            "PostgreSQL 17.6",
            false,
            None,
            true,
            "fail",
            "database_write_failed",
        ),
    ] {
        let mut conn = FakeConnection {
            banner: banner.into(),
            pending,
            create_error,
            wrong,
            ..Default::default()
        };
        let r = checks::database_work(&mut conn).await;
        assert_eq!(
            (r.status.as_str(), r.code.as_str()),
            (status, code),
            "{name}"
        );
        assert!(!format!("{}{}{}", r.observed, r.detail, r.hint).contains("secret"));
        if pending {
            assert!(conn.statements.is_empty());
        }
    }
}
#[tokio::test]
async fn database_query_errors() {
    for case in 0..4 {
        let mut conn = FakeConnection {
            banner: "PostgreSQL 17.6".into(),
            ..Default::default()
        };
        let want = match case {
            0 => {
                conn.banner_error = Some(error("08006"));
                "database_unreachable"
            }
            1 => {
                conn.pending_error = Some(error("42P01"));
                "database_migrations_pending"
            }
            2 => {
                conn.insert_error = true;
                "database_write_failed"
            }
            _ => {
                conn.read_error = true;
                "database_write_failed"
            }
        };
        assert_eq!(checks::database_work(&mut conn).await.code, want);
    }
}
#[test]
fn env_and_storage() {
    let names = ["APP_ENV".into()];
    let r = checks::env(&names, |_| String::new());
    assert_eq!(r.code, "env_missing");
    assert_eq!(r.detail, "missing: APP_ENV");
    let r = checks::env(&names, |_| "secret-value".into());
    assert_eq!(r.status, "pass");
    assert!(!r.detail.contains("secret"));
    let temp = Temp::new();
    for commit in ["a", "b", "a"] {
        assert_eq!(checks::storage(&temp.0, commit).status, "pass");
    }
    let marker: serde_json::Value = Store::new(&temp.0).read("marker").unwrap();
    assert_eq!(marker["releases"], serde_json::json!(["a", "b"]));
    let file = temp.0.join("file");
    write(&file, "x");
    assert_eq!(checks::storage(&file, "a").code, "storage_not_writable");
}
