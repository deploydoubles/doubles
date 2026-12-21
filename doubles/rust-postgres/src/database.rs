use sqlx::{Connection, Executor, PgConnection, postgres::PgConnectOptions};
use std::{str::FromStr, time::Duration};

pub const VERSIONS: [&str; 1] = ["001_initial.sql"];
const INITIAL: &str = include_str!("../migrations/001_initial.sql");

pub fn options() -> Result<PgConnectOptions, sqlx::Error> {
    options_with(|name| std::env::var(name).ok())
}

pub fn options_with(
    getenv: impl Fn(&str) -> Option<String>,
) -> Result<PgConnectOptions, sqlx::Error> {
    if let Some(url) = getenv("DATABASE_URL").filter(|s| !s.is_empty()) {
        return PgConnectOptions::from_str(&url);
    }
    let mut options = PgConnectOptions::new();
    for (db, pg, field) in [
        ("DB_HOST", "PGHOST", 0),
        ("DB_DATABASE", "PGDATABASE", 1),
        ("DB_USERNAME", "PGUSER", 2),
        ("DB_PASSWORD", "PGPASSWORD", 3),
    ] {
        if let Some(value) = getenv(db).or_else(|| getenv(pg)) {
            options = match field {
                0 => options.host(&value),
                1 => options.database(&value),
                2 => options.username(&value),
                _ => options.password(&value),
            };
        }
    }
    if let Some(port) = getenv("DB_PORT")
        .filter(|s| !s.is_empty())
        .or_else(|| getenv("PGPORT"))
    {
        options = options.port(
            port.parse::<u16>()
                .map_err(|_| sqlx::Error::Protocol("invalid database port".into()))?,
        );
    }
    Ok(options)
}

pub async fn connect() -> Result<PgConnection, sqlx::Error> {
    tokio::time::timeout(
        Duration::from_secs(5),
        PgConnection::connect_with(&options()?),
    )
    .await
    .map_err(|_| sqlx::Error::PoolTimedOut)?
}

pub async fn pending(conn: &mut PgConnection) -> Result<bool, sqlx::Error> {
    let exists: bool =
        sqlx::query_scalar("SELECT to_regclass('public.deploy_double_migrations') IS NOT NULL")
            .fetch_one(&mut *conn)
            .await?;
    if !exists {
        return Ok(true);
    }
    for version in VERSIONS {
        let applied: bool = sqlx::query_scalar(
            "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = $1)",
        )
        .bind(version)
        .fetch_one(&mut *conn)
        .await?;
        if !applied {
            return Ok(true);
        }
    }
    Ok(false)
}

pub async fn migrate(conn: &mut PgConnection) -> Result<(), sqlx::Error> {
    let mut tx = conn.begin().await?;
    tx.execute("SELECT pg_advisory_xact_lock(174021221)")
        .await?;
    tx.execute("CREATE TABLE IF NOT EXISTS deploy_double_migrations (version TEXT PRIMARY KEY)")
        .await?;
    for version in VERSIONS {
        let applied: bool = sqlx::query_scalar(
            "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = $1)",
        )
        .bind(version)
        .fetch_one(&mut *tx)
        .await?;
        if !applied {
            tx.execute(INITIAL).await?;
            sqlx::query("INSERT INTO deploy_double_migrations (version) VALUES ($1)")
                .bind(version)
                .execute(&mut *tx)
                .await?;
        }
    }
    tx.commit().await
}
