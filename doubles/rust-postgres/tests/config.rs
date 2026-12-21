mod common;
use common::*;
use rust_postgres::config::Config;
#[test]
fn only_committed_config_enables_full_tier() {
    let temp = Temp::new();
    let getenv = |name: &str| match name {
        "DEPLOY_REPORT_TIER" => "full".into(),
        "APP_NAME" => "untrusted".into(),
        _ => String::new(),
    };
    let c = Config::load_with(&temp.0, getenv);
    assert_ne!(c.tier, "full");
    assert!(c.name.is_empty());
    write(
        temp.0.join("deploy-report.config.json"),
        r#"{"tier":"full","name":"rust-postgres","checks":{"env":{"required":["APP_ENV","invalid name"]}},"store_path":"storage/results"}"#,
    );
    let c = Config::load_with(&temp.0, getenv);
    assert_eq!(c.tier, "full");
    assert_eq!(c.name, "rust-postgres");
    assert_eq!(c.store_path(), temp.0.join("storage/results"));
    assert_eq!(c.checks["env"].required, ["APP_ENV"]);
}
