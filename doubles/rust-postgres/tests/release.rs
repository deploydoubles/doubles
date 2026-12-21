mod common;
use common::*;
use rust_postgres::release::{failure, resolve_with};
#[test]
fn commit_sources() {
    let temp = Temp::new();
    let root = &temp.0;
    let resolve = || resolve_with(root, |_| String::new());
    let a = COMMIT;
    let b = "b".repeat(64);
    assert_eq!(resolve(), "");
    write(root.join(".git/HEAD"), a);
    assert_eq!(resolve(), a);
    write(root.join(".git/HEAD"), "ref: refs/heads/main");
    write(root.join(".git/refs/heads/main"), a);
    assert_eq!(resolve(), a);
    std::fs::remove_file(root.join(".git/refs/heads/main")).unwrap();
    write(
        root.join(".git/packed-refs"),
        &format!("# packed\n{b} refs/heads/main\n"),
    );
    assert_eq!(resolve(), b);
    write(root.join("REVISION"), &format!("{}\n", a.to_uppercase()));
    assert_eq!(resolve(), a);
    assert_eq!(
        resolve_with(root, |n| match n {
            "DEPLOY_COMMIT" => b.clone(),
            "RAILWAY_GIT_COMMIT_SHA" => "malformed".into(),
            _ => String::new(),
        }),
        b
    );
    assert_eq!(
        resolve_with(root, |n| match n {
            "DEPLOY_COMMIT" => b.clone(),
            "RAILWAY_GIT_COMMIT_SHA" => a.into(),
            _ => String::new(),
        }),
        a
    );
}
#[test]
fn linked_worktree_and_unsafe_ref() {
    let temp = Temp::new();
    let root = &temp.0;
    let commit = "c".repeat(40);
    write(root.join(".git"), "gitdir: meta/worktrees/app");
    write(root.join("meta/worktrees/app/commondir"), "../..");
    write(root.join("meta/worktrees/app/HEAD"), "ref: refs/heads/main");
    write(
        root.join("meta/packed-refs"),
        &format!("{commit} refs/heads/main\n"),
    );
    assert_eq!(resolve_with(root, |_| String::new()), commit);
    write(
        root.join("meta/worktrees/app/HEAD"),
        "ref: refs/../../outside",
    );
    assert_eq!(resolve_with(root, |_| String::new()), "");
}
#[test]
fn failure_is_exact_and_commit_scoped() {
    for value in [
        "".into(),
        "boot".into(),
        "boot@".into(),
        format!("@{COMMIT}"),
        format!("unknown@{COMMIT}"),
        format!("boot@{OTHER}"),
        format!("boot@{COMMIT}@x"),
        format!("boot@{}", COMMIT.to_uppercase()),
    ] {
        assert!(!failure(&value, "boot", COMMIT), "{value}");
    }
    for mode in ["boot", "500", "slow-boot"] {
        assert!(failure(&format!("{mode}@{COMMIT}"), mode, COMMIT));
        assert!(!failure(&format!("{mode}@{COMMIT}"), mode, ""));
    }
}
