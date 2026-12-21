mod common;
use common::*;
use rust_postgres::{
    checks,
    report::{apply_tier, read, tier},
    store::Boot,
};
use serde_json::Value;

#[tokio::test]
async fn grace_staleness_and_evidence() {
    let (_temp, c, s, r) = setup();
    let initial = read(&c, COMMIT, 600);
    assert_eq!(initial.status, "warn");
    assert!(!initial.deploy.settled);
    assert_eq!(initial.deploy.checks.len(), 5);
    assert_eq!(read(&c, COMMIT, 720).status, "warn");
    let dead = read(&c, COMMIT, 721);
    assert_eq!(dead.deploy.checks.len(), 1);
    assert_eq!(
        dead.deploy.checks["scheduler"].code,
        "scheduler_not_running"
    );
    run(&r, 780, true).await;
    let full = read(&c, COMMIT, 800);
    assert_eq!(full.status, "pass");
    assert!(full.deploy.settled);
    assert_eq!(
        full.deploy.checks["database"].checked_at,
        checks::stamp(780)
    );
    assert_eq!(
        read(&c, COMMIT, 901).deploy.checks["scheduler"].code,
        "scheduler_not_running"
    );
    let stale = read(&c, COMMIT, 961);
    assert_eq!(stale.deploy.checks.len(), 1);
    assert_eq!(
        stale.deploy.checks["scheduler"].code,
        "scheduler_results_stale"
    );
    assert_eq!(s.read::<Boot>(&format!("boot-{COMMIT}")).unwrap().at, 600);
}
#[test]
fn unwritable_store_fails() {
    let (_temp, c, _, _) = setup();
    write(c.root.join("storage"), "file");
    let r = read(&c, COMMIT, 600);
    assert_eq!(r.deploy.checks.len(), 1);
    assert_eq!(r.deploy.checks["scheduler"].code, "report_store_unwritable");
}
#[tokio::test]
async fn tiers_encoding_and_run_id() {
    let (_temp, mut c, _, r) = setup();
    run(&r, 600, true).await;
    let full = read(&c, COMMIT, 601);
    c.token = "t".repeat(32);
    for (header, expected) in [
        ("".into(), "public"),
        ("Bearer wrong".into(), "public"),
        (format!("Basic {}", c.token), "public"),
        (format!("bEaReR {}", c.token), "full"),
    ] {
        assert_eq!(tier(&c, &header), expected);
    }
    c.token = "short".into();
    assert_eq!(tier(&c, "Bearer short"), "public");
    c.tier = "full".into();
    assert_eq!(tier(&c, ""), "full");
    let public = serde_json::to_value(apply_tier(
        full.clone(),
        "public",
        "secret-run",
        "secret-run",
    ))
    .unwrap();
    let deploy = public["deploy"].as_object().unwrap();
    assert_eq!(deploy.len(), 4);
    assert!(deploy.get("app").is_none());
    assert!(deploy.get("release").is_none());
    for value in deploy["checks"].as_object().unwrap().values() {
        assert_eq!(value.as_object().unwrap().len(), 1);
    }
    for (want, got) in [("", "x"), ("x", ""), ("x", "x"), ("x", "y")] {
        let out = apply_tier(full.clone(), "full", want, got);
        assert_eq!(
            out.deploy.release.unwrap().run_id_match,
            if want.is_empty() || got.is_empty() {
                None
            } else {
                Some(want == got)
            }
        );
    }
    let b = serde_json::to_string(&apply_tier(
        full.clone(),
        "full",
        "secret-run",
        "secret-run",
    ))
    .unwrap();
    assert!(!b.contains("secret-run"));
    assert!(full.deploy.release.unwrap().run_id_match.is_none());
    assert!(full.deploy.app.is_some());
}
#[test]
fn unknown_commit_and_untrusted_app_labels() {
    let (_temp, mut c, _, _) = setup();
    c.name = "unsafe/path".into();
    c.double = "unsafe/path".into();
    let value: Value = serde_json::to_value(read(&c, "", 600)).unwrap();
    assert!(value["deploy"]["release"]["commit"].is_null());
    assert!(value["deploy"]["app"].get("name").is_none());
    assert!(value["deploy"]["app"].get("double").is_none());
    assert_eq!(value["deploy"]["app"]["runtime"], "rust");
}
