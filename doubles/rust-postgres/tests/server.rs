mod common;
use axum::{
    body::{Body, to_bytes},
    http::{Request, StatusCode},
};
use common::*;
use rust_postgres::server::{Server, respond};
use std::time::{Duration, Instant};
fn request(path: &str, token: &str) -> Request<Body> {
    let mut r = Request::builder()
        .uri(path)
        .header("Deploy-Run-Id", "private-run");
    if !token.is_empty() {
        r = r.header("Authorization", format!("Bearer {token}"));
    }
    r.body(Body::empty()).unwrap()
}
async fn body(r: axum::response::Response) -> String {
    String::from_utf8(to_bytes(r.into_body(), 1024 * 1024).await.unwrap().to_vec()).unwrap()
}
#[tokio::test]
async fn http_and_public_security() {
    let (_temp, mut c, _, _) = setup();
    c.token = "t".repeat(32);
    c.run_id = "private-run".into();
    let state = Server {
        config: c.clone(),
        commit: COMMIT.into(),
        started: Instant::now(),
    };
    let res = respond(
        &state,
        request(&format!("/.well-known/deploy-report?token={}", c.token), ""),
        "",
    )
    .await;
    assert_eq!(res.status(), 200);
    assert_eq!(res.headers()["Content-Type"], "application/health+json");
    assert_eq!(res.headers()["Cache-Control"], "no-store");
    let value: serde_json::Value = serde_json::from_str(&body(res).await).unwrap();
    assert!(value["deploy"].get("release").is_none());
    let res = respond(&state, request("/.well-known/deploy-report", &c.token), "").await;
    let text = body(res).await;
    assert!(text.contains("\"run_id_match\":true"));
    assert!(!text.contains(&c.run_id));
    let files: Vec<_> = std::fs::read_dir(c.store_path()).unwrap().collect();
    assert_eq!(files.len(), 1);
    assert!(
        files[0]
            .as_ref()
            .unwrap()
            .file_name()
            .to_str()
            .unwrap()
            .starts_with("boot-")
    );
    for (path, want) in [("/up", 200), ("/", 200), ("/missing", 404)] {
        assert_eq!(respond(&state, request(path, ""), "").await.status(), want);
    }
    std::fs::remove_dir_all(c.store_path()).unwrap();
    write(c.store_path(), "file");
    assert_eq!(
        respond(&state, request("/.well-known/deploy-report", &c.token), "")
            .await
            .status(),
        503
    );
    assert_eq!(respond(&state, request("/up", ""), "").await.status(), 200);
}
#[tokio::test]
async fn failure_modes() {
    let (_temp, c, _, _) = setup();
    for mode in ["boot", "500", "slow-boot"] {
        let state = Server {
            config: c.clone(),
            commit: COMMIT.into(),
            started: Instant::now() - Duration::from_secs(21),
        };
        for path in ["/", "/up", "/.well-known/deploy-report"] {
            let res = respond(&state, request(path, ""), &format!("{mode}@{COMMIT}")).await;
            let want = if mode == "boot" {
                503
            } else if mode == "500" && path == "/" {
                500
            } else {
                200
            };
            assert_eq!(res.status(), want, "{mode} {path}");
            assert_eq!(
                respond(&state, request(path, ""), &format!("{mode}@{OTHER}"))
                    .await
                    .status(),
                200
            );
        }
    }
}
#[tokio::test]
async fn head_and_method_rules() {
    let (_temp, c, _, _) = setup();
    let state = Server {
        config: c,
        commit: COMMIT.into(),
        started: Instant::now(),
    };
    for path in ["/", "/up", "/.well-known/deploy-report", "/missing"] {
        let req = Request::builder()
            .method("HEAD")
            .uri(path)
            .body(Body::empty())
            .unwrap();
        assert!(body(respond(&state, req, "").await).await.is_empty());
        let req = Request::builder()
            .method("POST")
            .uri(path)
            .body(Body::empty())
            .unwrap();
        assert_eq!(
            respond(&state, req, "").await.status(),
            StatusCode::METHOD_NOT_ALLOWED
        );
    }
}
