use rust_postgres::{config::Config, release, schedule::Runner};
#[tokio::main]
async fn main() {
    let args: Vec<_> = std::env::args().skip(1).collect();
    if args.len() > 1 || args.first().is_some_and(|a| a != "once") {
        eprintln!("usage: worker [once]");
        std::process::exit(1);
    }
    let Ok(root) = std::env::current_dir() else {
        eprintln!("application directory unavailable");
        std::process::exit(1);
    };
    let runner = Runner {
        config: Config::load(&root),
        commit: release::resolve(&root),
    };
    if !args.is_empty() {
        if runner.once(rust_postgres::now(), false).await.is_err() {
            eprintln!("scheduled run could not store results");
            std::process::exit(1);
        }
    } else {
        tokio::select! { _ = runner.run_loop() => {}, _ = rust_postgres::shutdown() => {} }
    }
}
