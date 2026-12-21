mod common;
use common::*;
use rust_postgres::store::Store;
use std::sync::Arc;
#[test]
fn boot_first_writer_wins_and_json_is_atomic() {
    let temp = Temp::new();
    let s = Arc::new(Store::new(&temp.0));
    let threads: Vec<_> = (1..=8)
        .map(|n| {
            let s = s.clone();
            std::thread::spawn(move || s.boot("boot-test", n).unwrap())
        })
        .collect();
    let times: Vec<_> = threads.into_iter().map(|t| t.join().unwrap()).collect();
    assert!(times.iter().all(|t| *t == times[0]));
    assert_eq!(s.boot("boot-test", 999).unwrap(), times[0]);
    assert!(
        std::fs::read_dir(&temp.0).unwrap().all(|e| !e
            .unwrap()
            .file_name()
            .to_str()
            .unwrap()
            .ends_with(".tmp"))
    );
}
