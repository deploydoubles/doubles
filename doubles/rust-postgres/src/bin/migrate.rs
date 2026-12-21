use rust_postgres::database;
use sqlx::Connection;
#[tokio::main]
async fn main() {
    let result = tokio::time::timeout(std::time::Duration::from_secs(60), async {
        let mut conn = database::connect()
            .await
            .map_err(|_| "migration database connection failed")?;
        database::migrate(&mut conn)
            .await
            .map_err(|_| "schema migration failed")?;
        let _ = conn.close().await;
        Ok::<_, &str>(())
    })
    .await;
    match result {
        Ok(Ok(())) => eprintln!("schema migrations applied"),
        _ => {
            eprintln!("schema migration failed");
            std::process::exit(1);
        }
    }
}
