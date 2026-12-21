use crate::{config::Config, release, report};
use axum::{
    Router,
    body::Body,
    extract::{Request, State},
    http::{Method, StatusCode},
    response::{IntoResponse, Response},
};
use std::time::{Duration, Instant};

#[derive(Clone)]
pub struct Server {
    pub config: Config,
    pub commit: String,
    pub started: Instant,
}
pub fn router(state: Server) -> Router {
    Router::new().fallback(handle).with_state(state)
}
async fn handle(State(state): State<Server>, request: Request) -> Response {
    let failure = std::env::var("DOUBLE_FAIL").unwrap_or_default();
    respond(&state, request, &failure).await
}
pub async fn respond(state: &Server, request: Request, failure: &str) -> Response {
    let mut response = if release::failure(failure, "boot", &state.commit) {
        text(StatusCode::SERVICE_UNAVAILABLE, "deliberate boot failure\n")
    } else {
        if release::failure(failure, "slow-boot", &state.commit) {
            tokio::time::sleep_until((state.started + Duration::from_secs(20)).into()).await;
        }
        if request.method() != Method::GET && request.method() != Method::HEAD {
            StatusCode::METHOD_NOT_ALLOWED.into_response()
        } else {
            route(state, &request, failure)
        }
    };
    response
        .headers_mut()
        .insert("Cache-Control", "no-store".parse().unwrap());
    if request.method() == Method::HEAD {
        *response.body_mut() = Body::empty();
    }
    response
}
fn text(code: StatusCode, body: &'static str) -> Response {
    (code, [("Content-Type", "text/plain; charset=utf-8")], body).into_response()
}
fn route(state: &Server, request: &Request, failure: &str) -> Response {
    match request.uri().path() {
        "/.well-known/deploy-report" => {
            let header = |name| request.headers().get(name).and_then(|v| v.to_str().ok()).unwrap_or_default();
            let full = report::read(&state.config, &state.commit, crate::now());
            let out = report::apply_tier(full, report::tier(&state.config, header("Authorization")), &state.config.run_id, header("Deploy-Run-Id"));
            let status = if out.status == "fail" { StatusCode::SERVICE_UNAVAILABLE } else { StatusCode::OK };
            let mut body = serde_json::to_string(&out).expect("report serialization");
            body.push('\n');
            (status, [("Content-Type", "application/health+json")], body).into_response()
        },
        "/up" => text(StatusCode::OK, "ok\n"),
        "/" if release::failure(failure, "500", &state.commit) => text(StatusCode::INTERNAL_SERVER_ERROR, "deliberate request failure\n"),
        "/" => ([("Content-Type", "text/html; charset=utf-8")], "<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>rust-postgres</title><h1>rust-postgres</h1><p>A deploy double in Rust with Postgres.</p><p><a href=\"/.well-known/deploy-report\">Deploy report</a></p></html>\n").into_response(),
        _ => text(StatusCode::NOT_FOUND, "404 page not found\n"),
    }
}
