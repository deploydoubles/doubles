use rust_postgres::{
    config::Config,
    release,
    server::{self, Server},
};

#[tokio::main]
async fn main() {
    if run().await.is_err() {
        eprintln!("web process could not serve");
        std::process::exit(1);
    }
}
async fn run() -> std::io::Result<()> {
    let started = std::time::Instant::now();
    let root = std::env::current_dir()?;
    let config = Config::load(&root);
    if !config.token.is_empty() && config.token.len() < 32 {
        eprintln!("DEPLOY_REPORT_TOKEN is shorter than 32 characters and is ignored");
    }
    let commit = release::resolve(&root);
    if release::failure(
        &std::env::var("DOUBLE_FAIL").unwrap_or_default(),
        "boot",
        &commit,
    ) {
        eprintln!("Deliberate failure: DOUBLE_FAIL=boot");
    }
    let port = std::env::var("PORT")
        .ok()
        .filter(|v| !v.is_empty())
        .unwrap_or_else(|| "8080".into());
    let listener = tokio::net::TcpListener::bind(format!("0.0.0.0:{port}")).await?;
    axum::serve(
        listener,
        server::router(Server {
            config,
            commit,
            started,
        }),
    )
    .with_graceful_shutdown(rust_postgres::shutdown())
    .await
}
