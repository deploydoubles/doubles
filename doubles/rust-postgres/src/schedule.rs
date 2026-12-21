use crate::{
    checks,
    config::Config,
    store::{self, Boot, Store},
};
use serde::{Deserialize, Serialize};
use std::{future::Future, io, time::Duration};

pub const STALE_AFTER: i64 = 180;
pub const SCHEDULER_GRACE: i64 = 120;

#[derive(Default, Debug, Serialize, Deserialize)]
#[serde(default)]
pub struct Results {
    pub since: i64,
    pub ran_at: i64,
    pub checks: checks::Results,
}
#[derive(Default, Debug, Serialize, Deserialize)]
#[serde(default)]
pub struct Heartbeat {
    pub commit: String,
    pub at: i64,
    pub first_minute: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub started_minute: Option<i64>,
    pub minutes: Vec<i64>,
}
#[derive(Clone)]
pub struct Runner {
    pub config: Config,
    pub commit: String,
}
impl Runner {
    pub async fn once(&self, now: i64, process_start: bool) -> io::Result<()> {
        self.once_with(now, process_start, || {
            checks::run(&self.config, &self.commit)
        })
        .await
    }
    pub async fn once_with<F, Fut>(&self, now: i64, process_start: bool, work: F) -> io::Result<()>
    where
        F: FnOnce() -> Fut,
        Fut: Future<Output = checks::Results>,
    {
        let s = Store::new(self.config.store_path());
        // Never block a Tokio executor thread while waiting for another process.
        let lock_store = s.clone();
        let _lock = tokio::task::spawn_blocking(move || lock_store.lock())
            .await
            .map_err(io::Error::other)??;
        let key = store::key(&self.commit);
        let mut previous: Option<Results> = s.read(&format!("results-{key}"));
        if returning(&s, key, previous.as_ref(), now) {
            s.delete(&format!("heartbeat-{key}"));
            s.delete(&format!("boot-{key}"));
            previous = None;
        }
        s.boot(&format!("boot-{key}"), now)?;
        let mut beat: Heartbeat = s.read(&format!("heartbeat-{key}")).unwrap_or_default();
        let minute = now / 60;
        if previous.as_ref().is_some_and(|p| p.ran_at / 60 == minute) && beat.at / 60 == minute {
            if process_start {
                beat.started_minute = Some(minute);
                s.write(&format!("heartbeat-{key}"), &beat)?;
            }
            return Ok(());
        }
        let results = work()
            .await
            .into_iter()
            .map(|(name, result)| (name, checks::at(result, now)))
            .collect();
        let since = previous.map_or(now, |p| p.since);
        s.write(
            &format!("results-{key}"),
            &Results {
                since,
                ran_at: now,
                checks: results,
            },
        )?;
        if beat.at == 0 {
            beat.first_minute = minute;
        }
        beat.commit = key.into();
        beat.at = now;
        if process_start {
            beat.started_minute = Some(minute);
        }
        if !beat.minutes.contains(&minute) {
            beat.minutes.push(minute);
        }
        if beat.minutes.len() > 5 {
            beat.minutes.drain(..beat.minutes.len() - 5);
        }
        s.write(&format!("heartbeat-{key}"), &beat)?;
        prune(&s, key, now);
        Ok(())
    }
    pub async fn run_loop(&self) {
        let mut first = true;
        loop {
            if self.once(crate::now(), first).await.is_err() {
                eprintln!("scheduled run could not store results");
            }
            first = false;
            let now = time::OffsetDateTime::now_utc();
            let remaining = 60_000_000_000u64
                - (now.unix_timestamp().rem_euclid(60) as u64 * 1_000_000_000
                    + u64::from(now.nanosecond()));
            tokio::time::sleep(Duration::from_nanos(remaining)).await;
        }
    }
}

fn returning(s: &Store, key: &str, previous: Option<&Results>, now: i64) -> bool {
    if let Some(previous) = previous {
        if now - previous.ran_at > STALE_AFTER {
            return true;
        }
        return now - previous.ran_at > 90
            && s.names("results-").iter().any(|name| {
                name != &format!("results-{key}")
                    && s.read::<Results>(name)
                        .is_some_and(|other| other.since > previous.ran_at)
            });
    }
    s.read::<Heartbeat>(&format!("heartbeat-{key}")).is_some()
        || s.read::<Boot>(&format!("boot-{key}"))
            .is_some_and(|b| now - b.at > STALE_AFTER)
}
fn prune(s: &Store, key: &str, now: i64) {
    #[derive(Default, Deserialize)]
    #[serde(default)]
    struct Age {
        at: i64,
        ran_at: i64,
    }
    for prefix in ["results-", "heartbeat-", "boot-"] {
        for name in s.names(prefix) {
            if name == format!("{prefix}{key}") {
                continue;
            }
            let age = s
                .read::<Age>(&name)
                .map(|d| if prefix == "results-" { d.ran_at } else { d.at });
            if age.is_none_or(|at| now - at > 3600) {
                s.delete(&name);
            }
        }
    }
}

pub fn scheduler(s: &Store, key: &str, now: i64, ran_at: i64) -> checks::Result {
    let Some(beat) = s.read::<Heartbeat>(&format!("heartbeat-{key}")) else {
        return checks::at(checks::fail("scheduler_not_running"), ran_at);
    };
    if now - beat.at > SCHEDULER_GRACE {
        return checks::at(checks::fail("scheduler_not_running"), beat.at);
    }
    checks::at(
        checks::pass("a fresh heartbeat from this release is present"),
        beat.at,
    )
}
pub fn scheduler_release(s: &Store, key: &str, now: i64) -> checks::Result {
    let Some(own) = s.read::<Heartbeat>(&format!("heartbeat-{key}")) else {
        return checks::at(checks::pending(), now);
    };
    let mut undecided = false;
    for name in s.names("heartbeat-") {
        if name == format!("heartbeat-{key}") {
            continue;
        }
        let Some(other) = s.read::<Heartbeat>(&name) else {
            continue;
        };
        for &minute in &own.minutes {
            if minute == own.first_minute
                || minute == other.first_minute
                || !other.minutes.contains(&minute)
            {
                continue;
            }
            if own.started_minute != Some(minute) && other.started_minute != Some(minute) {
                return checks::at(checks::fail("scheduler_release_mismatch"), own.at);
            }
            if minute >= now / 60 {
                undecided = true;
            }
        }
    }
    checks::at(
        if undecided {
            checks::pending()
        } else {
            checks::pass("heartbeats in each minute come from one commit")
        },
        own.at,
    )
}
