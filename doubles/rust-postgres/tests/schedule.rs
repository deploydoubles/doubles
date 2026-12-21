mod common;
use common::*;
use rust_postgres::{checks, report::read, schedule::Heartbeat, store::Boot};
use std::sync::{
    Arc,
    atomic::{AtomicUsize, Ordering},
};

#[tokio::test(flavor = "multi_thread", worker_threads = 2)]
async fn concurrent_once_deduplicates_and_cron_is_not_takeover() {
    let (_temp, c, s, r) = setup();
    let calls = Arc::new(AtomicUsize::new(0));
    let mut tasks = Vec::new();
    for _ in 0..8 {
        let r = r.clone();
        let calls = calls.clone();
        tasks.push(tokio::spawn(async move {
            r.once_with(600, false, || async {
                calls.fetch_add(1, Ordering::SeqCst);
                [("database".into(), checks::pass("ok"))].into()
            })
            .await
            .unwrap();
        }));
    }
    for task in tasks {
        task.await.unwrap();
    }
    assert_eq!(calls.load(Ordering::SeqCst), 1);
    assert!(
        s.read::<Heartbeat>(&format!("heartbeat-{COMMIT}"))
            .unwrap()
            .started_minute
            .is_none()
    );
    r.once_with(660, false, || async {
        calls.fetch_add(1, Ordering::SeqCst);
        [("database".into(), checks::pass("ok"))].into()
    })
    .await
    .unwrap();
    assert_eq!(calls.load(Ordering::SeqCst), 2);
    assert_eq!(
        read(&c, COMMIT, 661).deploy.checks["scheduler"].status,
        "pass"
    );
}
#[tokio::test]
async fn overlap_takeover_and_restart_loop() {
    let (_temp, c, _, a) = setup();
    let mut b = a.clone();
    b.commit = OTHER.into();
    run(&a, 600, true).await;
    run(&b, 660, true).await;
    run(&a, 660, false).await;
    assert_eq!(
        read(&c, OTHER, 661).deploy.checks["scheduler.release"].status,
        "pass"
    );
    run(&a, 720, false).await;
    run(&b, 720, false).await;
    assert_eq!(
        read(&c, OTHER, 721).deploy.checks["scheduler.release"].code,
        "scheduler_release_mismatch"
    );
    let (_temp, c, _, a) = setup();
    let mut b = a.clone();
    b.commit = OTHER.into();
    run(&a, 600, true).await;
    run(&b, 600, true).await;
    run(&a, 660, true).await;
    run(&b, 660, true).await;
    assert_eq!(
        read(&c, COMMIT, 661).deploy.checks["scheduler.release"].status,
        "pending"
    );
    run(&a, 720, true).await;
    run(&b, 720, true).await;
    assert_eq!(
        read(&c, COMMIT, 721).deploy.checks["scheduler.release"].code,
        "scheduler_release_mismatch"
    );
}
#[tokio::test]
async fn returning_release_resets_earlier_life() {
    let (_temp, c, s, a) = setup();
    let mut b = a.clone();
    b.commit = OTHER.into();
    run(&a, 600, true).await;
    run(&b, 660, true).await;
    run(&a, 720, true).await;
    let boot = || s.read::<Boot>(&format!("boot-{COMMIT}")).unwrap().at;
    assert_eq!(boot(), 720);
    let beat = s.read::<Heartbeat>(&format!("heartbeat-{COMMIT}")).unwrap();
    assert_eq!(beat.first_minute, 12);
    assert_eq!(beat.minutes.len(), 1);
    assert_eq!(read(&c, COMMIT, 721).status, "pass");
    run(&a, 961, true).await;
    assert_eq!(boot(), 961);
    s.delete(&format!("results-{COMMIT}"));
    run(&a, 1020, true).await;
    assert_eq!(boot(), 1020);
}
#[tokio::test]
async fn same_minute_restart_updates_takeover_and_old_state_is_pruned() {
    let (_temp, _, s, r) = setup();
    run(&r, 600, false).await;
    run(&r, 601, true).await;
    assert_eq!(
        s.read::<Heartbeat>(&format!("heartbeat-{COMMIT}"))
            .unwrap()
            .started_minute,
        Some(10)
    );
    s.write("boot-old", &Boot { at: 1 }).unwrap();
    s.write("results-old", &serde_json::json!({"ran_at":1}))
        .unwrap();
    s.write("heartbeat-old", &serde_json::json!({"at":1}))
        .unwrap();
    run(&r, 4000, false).await;
    for prefix in ["boot-", "results-", "heartbeat-"] {
        assert!(!s.names(prefix).iter().any(|n| n.ends_with("old")));
    }
}
