use crate::{
    checks,
    config::Config,
    schedule::{self, Results, SCHEDULER_GRACE, STALE_AFTER},
    store::{self, Boot, Store},
};
use serde::Serialize;
use subtle::ConstantTimeEq;

#[derive(Clone, Debug, Serialize)]
pub struct Report {
    pub status: String,
    pub deploy: Deploy,
}
#[derive(Clone, Debug, Serialize)]
pub struct Deploy {
    pub spec_version: String,
    pub tier: String,
    pub settled: bool,
    pub checks: checks::Results,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub app: Option<App>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub release: Option<Release>,
}
#[derive(Clone, Debug, Serialize)]
pub struct App {
    #[serde(skip_serializing_if = "String::is_empty")]
    pub name: String,
    pub framework: String,
    pub runtime: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub double: String,
}
#[derive(Clone, Debug, Serialize)]
pub struct Release {
    pub commit: Option<String>,
    pub booted_at: Option<String>,
    pub run_id_match: Option<bool>,
}

pub fn read(c: &Config, commit: &str, now: i64) -> Report {
    let s = Store::new(c.store_path());
    let key = store::key(commit);
    let mut boot = s.read::<Boot>(&format!("boot-{key}")).map_or(0, |b| b.at);
    let mut out = checks::Results::new();
    match s.read::<Results>(&format!("results-{key}")) {
        None => match s.boot(&format!("boot-{key}"), now) {
            Err(_) => {
                out.insert(
                    "scheduler".into(),
                    checks::at(checks::fail("report_store_unwritable"), now),
                );
                boot = 0;
            }
            Ok(at) => {
                boot = at;
                if now - at > SCHEDULER_GRACE {
                    out.insert(
                        "scheduler".into(),
                        checks::at(checks::fail("scheduler_not_running"), at),
                    );
                } else {
                    for name in c.checks.keys() {
                        out.insert(name.clone(), checks::at(checks::pending(), now));
                    }
                }
            }
        },
        Some(results) if now - results.ran_at > STALE_AFTER => {
            out.insert(
                "scheduler".into(),
                checks::at(checks::fail("scheduler_results_stale"), results.ran_at),
            );
        }
        Some(results) => {
            for name in c.checks.keys() {
                let result = match name.as_str() {
                    "scheduler" => schedule::scheduler(&s, key, now, results.ran_at),
                    "scheduler.release" => schedule::scheduler_release(&s, key, now),
                    _ => results
                        .checks
                        .get(name)
                        .cloned()
                        .unwrap_or_else(|| checks::at(checks::pending(), now)),
                };
                out.insert(name.clone(), result);
            }
        }
    }
    let settled = out.values().all(|r| r.status != "pending");
    let status = if out.values().any(|r| r.status == "fail") {
        "fail"
    } else if out
        .values()
        .any(|r| matches!(r.status.as_str(), "warn" | "pending"))
    {
        "warn"
    } else {
        "pass"
    };
    let name = if (1..=64).contains(&c.name.len())
        && c.name
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b" ._-".contains(&b))
    {
        c.name.clone()
    } else {
        String::new()
    };
    let double = if !c.double.is_empty()
        && c.double.split('-').all(|p| {
            !p.is_empty()
                && p.bytes()
                    .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit())
        }) {
        c.double.clone()
    } else {
        String::new()
    };
    Report {
        status: status.into(),
        deploy: Deploy {
            spec_version: "0.1".into(),
            tier: "full".into(),
            settled,
            checks: out,
            // Rust does not expose the compiler version to the program. The spec
            // permits an engine-only runtime, avoiding a guessed toolchain value.
            app: Some(App {
                name,
                double,
                framework: "axum 0.8".into(),
                runtime: "rust".into(),
            }),
            release: Some(Release {
                commit: if commit.is_empty() {
                    None
                } else {
                    Some(commit.into())
                },
                booted_at: if boot > 0 {
                    Some(checks::stamp(boot))
                } else {
                    None
                },
                run_id_match: None,
            }),
        },
    }
}

pub fn safe_equal(a: &str, b: &str) -> bool {
    bool::from(a.as_bytes().ct_eq(b.as_bytes()))
}
pub fn tier(c: &Config, authorization: &str) -> &'static str {
    if c.tier == "full" {
        return "full";
    }
    let parts: Vec<_> = authorization.split_whitespace().collect();
    if c.token.len() >= 32
        && parts.len() == 2
        && parts[0].eq_ignore_ascii_case("Bearer")
        && safe_equal(&c.token, parts[1])
    {
        "full"
    } else {
        "public"
    }
}
pub fn apply_tier(mut full: Report, tier: &str, configured_id: &str, presented_id: &str) -> Report {
    if tier == "full" {
        let want = configured_id.trim();
        let got = presented_id.trim();
        if !want.is_empty()
            && !got.is_empty()
            && let Some(release) = full.deploy.release.as_mut()
        {
            release.run_id_match = Some(safe_equal(want, got));
        }
        return full;
    }
    full.deploy.tier = "public".into();
    full.deploy.app = None;
    full.deploy.release = None;
    for result in full.deploy.checks.values_mut() {
        *result = checks::Result {
            status: result.status.clone(),
            ..checks::Result::default()
        };
    }
    full
}
