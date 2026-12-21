use rust_postgres::database;
use sqlx::Connection;
#[test]
fn embedded_versions() {
    assert_eq!(database::VERSIONS, ["001_initial.sql"]);
}
#[test]
fn url_and_discrete_configuration() {
    let values = [
        ("PGHOST", "old"),
        ("PGPORT", "5433"),
        ("PGDATABASE", "pgdb"),
        ("PGUSER", "pguser"),
        ("PGPASSWORD", "pgsecret"),
        ("DB_HOST", "new"),
        ("DB_PORT", "5434"),
        ("DB_DATABASE", "db"),
        ("DB_USERNAME", "user"),
        ("DB_PASSWORD", "secret"),
    ];
    let options = database::options_with(|name| {
        values
            .iter()
            .find(|(n, _)| *n == name)
            .map(|(_, v)| (*v).into())
    })
    .unwrap();
    assert_eq!(options.get_host(), "new");
    assert_eq!(options.get_port(), 5434);
    assert_eq!(options.get_database(), Some("db"));
    assert_eq!(options.get_username(), "user");
    let options = database::options_with(|name| {
        if name == "DATABASE_URL" {
            Some("postgres://urluser:urlsecret@urlhost:5440/urldb?sslmode=disable".into())
        } else {
            Some("invalid".into())
        }
    })
    .unwrap();
    assert_eq!(options.get_host(), "urlhost");
    assert_eq!(options.get_port(), 5440);
    assert_eq!(options.get_database(), Some("urldb"));
    assert!(
        database::options_with(|name| if name == "DB_PORT" {
            Some("invalid".into())
        } else {
            None
        })
        .is_err()
    );
}
#[tokio::test]
async fn migrations_with_postgres() {
    if std::env::var("DEPLOY_DOUBLE_DATABASE_TEST").as_deref() != Ok("1") {
        eprintln!("requires disposable Postgres database; integration not enabled");
        return;
    }
    assert_eq!(
        database::options().unwrap().get_database(),
        Some("double_test"),
        "integration test requires double_test database"
    );
    tokio::time::timeout(std::time::Duration::from_secs(20), async {
        let mut conn = database::connect()
            .await
            .expect("test database connection failed");
        assert!(database::pending(&mut conn).await.unwrap());
        database::migrate(&mut conn)
            .await
            .expect("first migration failed");
        assert!(!database::pending(&mut conn).await.unwrap());
        database::migrate(&mut conn)
            .await
            .expect("repeated migration failed");
        let count: i64 = sqlx::query_scalar("SELECT count(*) FROM deploy_double_migrations")
            .fetch_one(&mut conn)
            .await
            .unwrap();
        assert_eq!(count as usize, database::VERSIONS.len());
        sqlx::query("INSERT INTO deploy_double_entries DEFAULT VALUES")
            .execute(&mut conn)
            .await
            .expect("embedded schema was not applied");
        conn.close().await.unwrap();
    })
    .await
    .expect("migration test timeout");
}
