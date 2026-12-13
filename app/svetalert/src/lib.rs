//! svetalert.dll — воздушные тревоги для программы «Свет». API версии 1.
//!
//! Без ключа опрашивает открытый JSON https://ubilling.net.ua/aerialalerts/
//! (поля states / alertnow / changed). Если задан ключ alerts.in.ua — сначала
//! https://api.alerts.in.ua/v1/iot/active_air_raid_alerts_by_oblast.json ,
//! а при ошибке возвращается к открытому источнику.
//!
//! Журнал сегодняшнего дня пишется в <папка>\alert_history.json
//! (программа передаёт %LOCALAPPDATA%\Svet).
//!
//! svetalert_shutdown не возвращается, пока фоновый поток не вышел:
//! сразу после этого библиотеку можно выгрузить (FreeLibrary).

mod history;
mod seal;
mod jsonutil;
mod parse;
mod region;

#[cfg(windows)]
mod platform;

use history::Hist;
use parse::Oblast;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Mutex, OnceLock};
use std::thread::JoinHandle;
use std::time::Duration;

pub const FILE_VER: &str = "1.1.0";
pub const API: u32 = 1;
/// Пустой по умолчанию. Можно вписать ключ alerts.in.ua при сборке.
const BUILTIN_TOKEN: &str = "";

const UBILLING: &str = "https://ubilling.net.ua/aerialalerts/";
const ALERTS_IN_UA: &str = "https://api.alerts.in.ua/v1/iot/active_air_raid_alerts_by_oblast.json";

pub fn effective_token(set: &str) -> String {
    let s = set.trim();
    if s.is_empty() { BUILTIN_TOKEN.to_string() } else { s.to_string() }
}

/// Какой ответ брать: ключ и разбор alerts.in.ua, иначе открытый ubilling.
pub fn pick_feed(token: &str, aiu: Option<&str>, ubi: Option<&str>) -> Result<(Vec<Oblast>, &'static str), String> {
    if !token.is_empty() {
        if let Some(body) = aiu {
            if let Ok(feed) = parse::parse_feed(body) {
                return Ok((feed, "alerts.in.ua"));
            }
        }
    }
    match ubi {
        Some(body) => parse::parse_feed(body).map(|f| (f, "ubilling")).map_err(|_| "ubilling".into()),
        None => Err("network".into()),
    }
}

struct Live {
    region: String,
    token: String,
    dir: String,
    snap: String,
    hist: Hist,
    midnight: i64,
    today: String,
}

fn live() -> &'static Mutex<Live> {
    static L: OnceLock<Mutex<Live>> = OnceLock::new();
    L.get_or_init(|| {
        Mutex::new(Live {
            region: "uzh".into(),
            token: String::new(),
            dir: String::new(),
            snap: empty_snap("uzh"),
            hist: Hist::default(),
            midnight: 0,
            today: String::new(),
        })
    })
}

fn lock_live() -> std::sync::MutexGuard<'static, Live> {
    live().lock().unwrap_or_else(|e| e.into_inner())
}

struct Gate {
    stop: AtomicBool,
    join: Mutex<Option<JoinHandle<()>>>,
    gen: AtomicU32,
}

fn gate() -> &'static Gate {
    static G: OnceLock<Gate> = OnceLock::new();
    G.get_or_init(|| Gate { stop: AtomicBool::new(false), join: Mutex::new(None), gen: AtomicU32::new(0) })
}

fn empty_snap(region: &str) -> String {
    format!(
        r#"{{"ok":false,"stale":false,"source":"","region":"{}","oblast":"{}","active":false,"elapsed_sec":0,"error":"","version":"{FILE_VER}","api":{API},"today":{{"count":0,"total_sec":0,"items":[]}}}}"#,
        jsonutil::json_escape(region),
        jsonutil::json_escape(&region::label_of(region)),
    )
}

/// Снимок для окна: журнал + текущее состояние области.
pub fn render_snap(region: &str, feed: Option<&[Oblast]>, hist: &Hist, now: i64, midnight: i64, source: &str, err: &str, stale: bool) -> String {
    let hit = feed.and_then(|f| parse::hit_region(f, region));
    let (active, changed, oblast) = match &hit {
        Some(h) => (h.active, h.changed.as_str(), h.oblast.clone()),
        None => (false, "", region::label_of(region)),
    };
    let elapsed = if active { history::elapsed(hist, now) } else { 0 };
    let (count, total) = history::summary(hist, now);
    let mut items = String::new();
    for (i, s) in hist.items.iter().enumerate() {
        if i > 0 {
            items.push(',');
        }
        let end = if s.end == 0 { String::new() } else { history::hhmm(s.end, midnight) };
        let sec = if s.end == 0 { (now - s.start).max(0) } else { (s.end - s.start).max(0) };
        items.push_str(&format!(
            r#"{{"start":"{}","end":"{}","sec":{}}}"#,
            history::hhmm(s.start, midnight),
            jsonutil::json_escape(&end),
            sec
        ));
    }
    let ok = feed.is_some() || err.is_empty();
    format!(
        r#"{{"ok":{ok},"stale":{stale},"source":"{}","region":"{}","oblast":"{}","active":{active},"elapsed_sec":{elapsed},"changed":"{}","error":"{}","version":"{FILE_VER}","api":{API},"today":{{"count":{count},"total_sec":{total},"items":[{items}]}}}}"#,
        jsonutil::json_escape(source),
        jsonutil::json_escape(region),
        jsonutil::json_escape(&oblast),
        jsonutil::json_escape(changed),
        jsonutil::json_escape(err),
        ok = if ok { "true" } else { "false" },
        stale = if stale { "true" } else { "false" },
        active = if active { "true" } else { "false" },
    )
}

fn apply_feed(feed: Option<&[Oblast]>, source: &str, err: &str, stale: bool, now: i64) {
    let mut g = lock_live();
    let today = if g.today.is_empty() { history_today(now, g.midnight) } else { g.today.clone() };
    let region = g.region.clone();
    let hint = match feed.and_then(|f| parse::hit_region(f, &region)) {
        Some(h) => history::hint_from_stamp(&h.changed, &today, g.midnight, h.active),
        None => 0,
    };
    let active = feed.and_then(|f| parse::hit_region(f, &region)).map(|h| h.active).unwrap_or(false);
    if feed.is_some() {
        history::observe(&mut g.hist, &today, &region, active, now, hint);
        let path = std::path::PathBuf::from(&g.dir).join("alert_history.json");
        if !g.dir.is_empty() {
            history::save(&path, &g.hist);
        }
    }
    g.snap = render_snap(&region, feed, &g.hist, now, g.midnight, source, err, stale);
}

fn history_today(_now: i64, midnight: i64) -> String {
    if midnight <= 0 {
        return String::new();
    }
    let days = midnight.div_euclid(86400);
    // civil date from unix days — Howard Hinnant
    let z = days + 719468;
    let era = if z >= 0 { z } else { z - 146096 } / 146097;
    let doe = (z - era * 146097) as u64;
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    let y = yoe as i64 + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let y = if m <= 2 { y + 1 } else { y };
    format!("{y:04}-{:02}-{d:02}", m)
}

/// Поток опроса. stop поднимается до join, и функция не возвращается раньше выхода потока.
pub fn join_worker(stop: &AtomicBool, handle: &mut Option<JoinHandle<()>>) {
    stop.store(true, Ordering::SeqCst);
    if let Some(h) = handle.take() {
        let _ = h.join();
    }
}

fn spawn_worker() {
    let g = gate();
    g.stop.store(false, Ordering::SeqCst);
    let gen = g.gen.fetch_add(1, Ordering::SeqCst) + 1;
    let handle = std::thread::spawn(move || worker(gen));
    *g.join.lock().unwrap_or_else(|e| e.into_inner()) = Some(handle);
}

fn worker(gen: u32) {
    // первый замер сразу, дальше примерно раз в 30 с, но выход — за доли секунды
    loop {
        if gate().stop.load(Ordering::SeqCst) || gate().gen.load(Ordering::SeqCst) != gen {
            break;
        }
        poll_once();
        for _ in 0..120 {
            if gate().stop.load(Ordering::SeqCst) || gate().gen.load(Ordering::SeqCst) != gen {
                return;
            }
            std::thread::sleep(Duration::from_millis(250));
        }
    }
}

fn poll_once() {
    let (token, region_dir_ok) = {
        let g = lock_live();
        (effective_token(&g.token), !g.dir.is_empty() || true)
    };
    let _ = region_dir_ok;
    let now = unix_now();
    refresh_clock(now);
    match fetch_both(&token) {
        Ok((feed, source)) => apply_feed(Some(&feed), source, "", false, now),
        Err(e) => {
            // Сеть пропала: журнал не трогаем и не объявляем отбой, если тревога ещё открыта.
            let mut g = lock_live();
            let active = g.hist.items.last().map(|s| s.end == 0).unwrap_or(false);
            let region = g.region.clone();
            let hist = g.hist.clone();
            let midnight = g.midnight;
            let had = g.snap.contains("\"ok\":true");
            let mut snap = render_snap(&region, None, &hist, now, midnight, "", &e, true);
            if had {
                snap = snap.replacen("\"ok\":false", "\"ok\":true", 1);
            }
            if active {
                snap = snap.replacen("\"active\":false", "\"active\":true", 1);
                snap = replace_elapsed(&snap, history::elapsed(&hist, now));
            }
            g.snap = snap;
        }
    }
}

fn replace_elapsed(snap: &str, el: i64) -> String {
    if let Some(i) = snap.find("\"elapsed_sec\":") {
        let rest = &snap[i + "\"elapsed_sec\":".len()..];
        if let Some(end) = rest.find(',') {
            let mut s = String::new();
            s.push_str(&snap[..i]);
            s.push_str(&format!("\"elapsed_sec\":{el}"));
            s.push_str(&rest[end..]);
            return s;
        }
    }
    snap.to_string()
}

fn fetch_both(token: &str) -> Result<(Vec<Oblast>, &'static str), String> {
    let aiu = if token.is_empty() {
        None
    } else {
        http_get(ALERTS_IN_UA, token).ok()
    };
    let ubi = http_get(UBILLING, "").ok();
    pick_feed(token, aiu.as_deref(), ubi.as_deref())
}

#[cfg(windows)]
fn http_get(url: &str, token: &str) -> Result<String, String> {
    platform::http_get(url, token)
}

#[cfg(not(windows))]
fn http_get(_url: &str, _token: &str) -> Result<String, String> {
    Err("no-winhttp".into())
}

fn unix_now() -> i64 {
    #[cfg(windows)]
    {
        platform::unix_now()
    }
    #[cfg(not(windows))]
    {
        std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_secs() as i64).unwrap_or(0)
    }
}

fn refresh_clock(now: i64) {
    let (today, midnight) = clock(now);
    let mut g = lock_live();
    if !today.is_empty() {
        g.today = today;
        g.midnight = midnight;
    }
}

fn clock(now: i64) -> (String, i64) {
    #[cfg(windows)]
    {
        let _ = now;
        platform::local_today()
    }
    #[cfg(not(windows))]
    {
        let midnight = now.div_euclid(86400) * 86400;
        (history_today(now, midnight), midnight)
    }
}

fn wide_to_string(p: *const u16) -> String {
    if p.is_null() {
        return String::new();
    }
    unsafe {
        let mut n = 0;
        while *p.add(n) != 0 && n < 4096 {
            n += 1;
        }
        String::from_utf16_lossy(std::slice::from_raw_parts(p, n))
    }
}

#[no_mangle]
pub extern "system" fn svetalert_version() -> u32 {
    API
}

#[no_mangle]
pub extern "system" fn svetalert_init(dir: *const u16) -> i32 {
    let path = wide_to_string(dir);
    {
        let mut g = lock_live();
        if !path.is_empty() {
            g.dir = path.clone();
            g.hist = history::load(&std::path::PathBuf::from(&path).join("alert_history.json"));
        }
        g.snap = empty_snap(&g.region);
    }
    let g = gate();
    let slot = g.join.lock().unwrap_or_else(|e| e.into_inner());
    if slot.is_some() {
        return 1;
    }
    drop(slot);
    spawn_worker();
    let slot = g.join.lock().unwrap_or_else(|e| e.into_inner());
    if slot.is_some() { 1 } else { 0 }
}

#[no_mangle]
pub extern "system" fn svetalert_set_region(region: *const u16) {
    let s = wide_to_string(region);
    if s.trim().is_empty() {
        return;
    }
    lock_live().region = s;
}

#[no_mangle]
pub extern "system" fn svetalert_set_token(token: *const u16) {
    lock_live().token = wide_to_string(token);
}

#[no_mangle]
pub extern "system" fn svetalert_get_snapshot(buf: *mut u8, cap: i32) -> i32 {
    let snap = lock_live().snap.clone();
    let b = snap.into_bytes();
    let n = b.len() as i32;
    if buf.is_null() || cap < n {
        return n;
    }
    unsafe { std::ptr::copy_nonoverlapping(b.as_ptr(), buf, b.len()) };
    n
}

#[no_mangle]
pub extern "system" fn svetalert_shutdown() {
    let g = gate();
    let mut slot = g.join.lock().unwrap_or_else(|e| e.into_inner());
    join_worker(&g.stop, &mut slot);
    let live = lock_live();
    if !live.dir.is_empty() {
        history::save(&std::path::PathBuf::from(&live.dir).join("alert_history.json"), &live.hist);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::Arc;
    use std::time::Duration;

    #[test]
    fn feed_falls_back_when_token_source_breaks() {
        let ubi = r#"{"states":{"Закарпатська область":{"alertnow":true,"changed":"2026-12-13 08:00:00"}}}"#;
        let (feed, src) = pick_feed("token", Some("not-json"), Some(ubi)).unwrap();
        assert_eq!(src, "ubilling");
        assert!(parse::hit_region(&feed, "uzh").unwrap().active);
        let aiu = r#"{"states":{"Львівська область":"active"}}"#;
        let (feed, src) = pick_feed("token", Some(aiu), Some(ubi)).unwrap();
        assert_eq!(src, "alerts.in.ua");
        assert!(parse::hit_region(&feed, "lviv").unwrap().active);
        assert!(pick_feed("", None, None).is_err());
    }

    #[test]
    fn snapshot_has_history() {
        let mut h = Hist::default();
        let mid = 1_700_000_000i64;
        history::observe(&mut h, "2026-12-13", "uzh", true, mid, mid - 120);
        let body = r#"{"states":{"Закарпатська область":{"alertnow":true,"changed":"2026-12-13 08:00:00"}}}"#;
        let feed = parse::parse_feed(body).unwrap();
        let snap = render_snap("uzh", Some(&feed), &h, mid + 60, mid, "ubilling", "", false);
        assert!(snap.contains("\"active\":true"));
        assert!(snap.contains("\"source\":\"ubilling\""));
        assert!(snap.contains("Закарпатська область"));
        assert!(snap.contains("\"version\":\"1.1.0\""));
        assert!(!snap.contains("\"error\":\"x\""));
    }

    #[test]
    fn shutdown_joins_before_return() {
        let stop = Arc::new(AtomicBool::new(false));
        let done = Arc::new(AtomicBool::new(false));
        let s2 = stop.clone();
        let d2 = done.clone();
        let mut handle = Some(std::thread::spawn(move || {
            while !s2.load(Ordering::SeqCst) {
                std::thread::sleep(Duration::from_millis(5));
            }
            d2.store(true, Ordering::SeqCst);
        }));
        stop.store(true, Ordering::SeqCst);
        if let Some(h) = handle.take() {
            h.join().expect("поток");
        }
        assert!(done.load(Ordering::SeqCst), "поток должен завершиться до возврата");
        assert!(handle.is_none());
    }
}
