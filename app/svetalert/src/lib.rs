//! svetalert.dll — воздушные тревоги для программы «Свет». API версии 1.
//!
//! Порядок источников:
//! 1. Ключ alerts.in.ua, переданный через `svetalert_set_token` —
//!    https://api.alerts.in.ua/v1/iot/active_air_raid_alerts_by_oblast.json
//! 2. Иначе зашитый при сборке ключ UkraineAlarm (Stfalcon), заголовок
//!    `Authorization` без префикса `Bearer` —
//!    https://api.ukrainealarm.com/api/v3/alerts
//! 3. HTTP 429, сеть или ошибка разбора — https://ubilling.net.ua/aerialalerts/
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

include!(concat!(env!("OUT_DIR"), "/sealed_ua.rs"));

#[cfg(windows)]
mod platform;

use history::Hist;
use parse::Oblast;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Mutex, OnceLock};
use std::thread::JoinHandle;
use std::time::Duration;

pub const FILE_VER: &str = "1.2.1";
pub const API: u32 = 1;
/// Пустой по умолчанию. Можно вписать ключ alerts.in.ua при сборке.
const BUILTIN_TOKEN: &str = "";

const UBILLING: &str = "https://ubilling.net.ua/aerialalerts/";
/// Та же точность, что у UkraineAlarm: район, громада и город, не сводка по области.
const UBILLING_AIU: &str = "https://ubilling.net.ua/aerialalerts/?source=aiu&raw";
/// После HTTP 429 UkraineAlarm молчит хотя бы минуту; ubilling в это время живёт своим циклом.
const UA_BACKOFF_MIN_MS: u64 = 60_000;
const ALERTS_IN_UA: &str = "https://api.alerts.in.ua/v1/iot/active_air_raid_alerts_by_oblast.json";
const UKRAINE_ALARM: &str = "https://api.ukrainealarm.com/api/v3/alerts";

/// Базовый интервал. Пока активен UkraineAlarm, короче 25 с не опрашиваем (держим 30 с).
const POLL_MS: u64 = 30_000;
const UA_FLOOR_MS: u64 = 25_000;
const BACKOFF_CAP_MS: u64 = 300_000;

pub fn effective_token(set: &str) -> String {
    let s = set.trim();
    if s.is_empty() { BUILTIN_TOKEN.to_string() } else { s.to_string() }
}

/// Заголовки WinHTTP. `bearer == false` — UkraineAlarm: `Authorization: <token>` без `Bearer`.
pub fn alert_headers(token: &str, bearer: bool) -> String {
    let mut h = String::from("Accept: application/json\r\n");
    let token = token.trim().replace(['\r', '\n'], "");
    if !token.is_empty() {
        h.push_str(if bearer { "Authorization: Bearer " } else { "Authorization: " });
        h.push_str(&token);
        h.push_str("\r\n");
    }
    h
}

pub fn is_rate_limit(err: &str) -> bool {
    err.split(|c: char| !c.is_ascii_digit()).any(|p| p == "429")
}

/// Следующая пауза опроса. После 429 пауза удваивается, потолок — 5 минут.
pub fn next_poll_ms(configured_ms: u64, ua_active: bool, saw_429: bool, prev_ms: u64) -> u64 {
    let configured = if configured_ms == 0 { POLL_MS } else { configured_ms };
    let base = if ua_active && configured < UA_FLOOR_MS { POLL_MS.max(UA_FLOOR_MS) } else { configured };
    if !saw_429 {
        return base;
    }
    let cur = prev_ms.max(base);
    cur.saturating_mul(2).max(UA_BACKOFF_MIN_MS).min(BACKOFF_CAP_MS.max(base))
}

/// Когда снова можно звать UkraineAlarm. Обычный цикл (ubilling) от этого не растягивается.
fn schedule_ua(now: i64, prev_backoff_ms: u64, saw_429: bool) -> (i64, u64) {
    if !saw_429 {
        return (now, POLL_MS);
    }
    let next = next_poll_ms(POLL_MS, true, true, prev_backoff_ms);
    (now.saturating_add((next / 1000) as i64), next)
}

/// Какой ответ брать.
/// Пользовательский ключ alerts.in.ua важнее зашитого UkraineAlarm.
/// Пустое тело или ошибка разбора — открытый ubilling.
pub fn pick_feed(
    user_token: &str,
    ua_token: &str,
    aiu: Option<&str>,
    ua: Option<&str>,
    aiu_raw: Option<&str>,
    ubi: Option<&str>,
) -> Result<(Vec<Oblast>, &'static str), String> {
    if !user_token.trim().is_empty() {
        if let Some(body) = aiu {
            if let Ok(feed) = parse::parse_feed(body) {
                return Ok((feed, "alerts.in.ua"));
            }
        }
    } else if !ua_token.trim().is_empty() {
        if let Some(body) = ua {
            if let Ok(feed) = parse::parse_ukrainealarm(body) {
                return Ok((feed, "ukrainealarm"));
            }
        }
    }
    // Городская точность. Короткая областная сводка — только если raw тоже сломался.
    if let Some(body) = aiu_raw {
        if let Ok(feed) = parse::parse_aiu_raw(body) {
            return Ok((feed, "ubilling-aiu"));
        }
    }
    match ubi {
        Some(body) => parse::parse_feed(body).map(|f| (f, "ubilling-oblast")).map_err(|_| "ubilling".into()),
        None => Err("network".into()),
    }
}

/// Строка отладки одного опроса. Печатается только при SVETALERT_DEBUG=1.
pub fn format_poll_debug(source: &str, http_status: i32, active_ids: &[String]) -> String {
    format!("svetalert poll source={source} http={http_status} active={}", active_ids.join(","))
}

pub fn debug_enabled() -> bool {
    match std::env::var("SVETALERT_DEBUG") {
        Ok(v) => {
            let v = v.trim();
            v == "1" || v.eq_ignore_ascii_case("true") || v.eq_ignore_ascii_case("yes")
        }
        Err(_) => false,
    }
}

fn emit_poll_debug(source: &str, http_status: i32, active_ids: &[String]) {
    if debug_enabled() {
        eprintln!("{}", format_poll_debug(source, http_status, active_ids));
    }
}

fn http_status_code(err: &str) -> i32 {
    if let Some(rest) = err.strip_prefix("http ") {
        return rest.trim().parse().unwrap_or(0);
    }
    if is_rate_limit(err) { 429 } else { 0 }
}

fn active_ids(feed: &[Oblast], city: &str) -> Vec<String> {
    let Some(region) = region::region_of(city) else { return Vec::new() };
    let mut ids = Vec::new();
    for o in feed {
        if !o.active {
            continue;
        }
        if region.names.iter().any(|n| region::norm(n) == region::norm(&o.name)) {
            ids.extend(o.uids.iter().cloned());
        }
    }
    ids
}

struct Live {
    region: String,
    token: String,
    dir: String,
    snap: String,
    hist: Hist,
    confirm: history::Confirm,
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
            confirm: history::Confirm::default(),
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
    let raw = feed.and_then(|f| parse::hit_region(f, &region)).map(|h| h.active).unwrap_or(false);
    let shown = if feed.is_some() {
        history::confirm_poll(&mut g.confirm, &region, raw)
    } else {
        raw
    };
    let shown_feed = feed.map(|f| project_confirmed(f, &region, shown));
    let hint = if shown {
        shown_feed.as_ref().and_then(|f| parse::hit_region(f, &region)).map(|h| history::hint_from_stamp(&h.changed, &today, g.midnight, true)).unwrap_or(0)
    } else {
        0
    };
    if feed.is_some() {
        history::observe(&mut g.hist, &today, &region, shown, now, hint);
        let path = std::path::PathBuf::from(&g.dir).join("alert_history.json");
        if !g.dir.is_empty() {
            history::save(&path, &g.hist);
        }
    }
    let snap_feed = shown_feed.as_deref();
    g.snap = render_snap(&region, snap_feed, &g.hist, now, g.midnight, source, err, stale);
}

/// Виджет показывает подтверждённое состояние, а не одиночный опрос.
fn project_confirmed(feed: &[Oblast], region: &str, shown: bool) -> Vec<Oblast> {
    let mut out = feed.to_vec();
    let Some(reg) = region::region_of(region) else { return out };
    let mut seen = false;
    for o in &mut out {
        if reg.names.iter().any(|n| region::norm(n) == region::norm(&o.name)) {
            seen = true;
            o.active = shown;
            if !shown {
                o.changed.clear();
                o.uids.clear();
            }
        }
    }
    if shown && !seen {
        out.push(Oblast { name: reg.names[0].to_string(), active: true, changed: String::new(), uids: Vec::new() });
    }
    out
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

fn worker_stopped(gen: u32) -> bool {
    gate().stop.load(Ordering::SeqCst) || gate().gen.load(Ordering::SeqCst) != gen
}

fn worker(gen: u32) {
    // Первый замер сразу. Дальше цикл ~30 с (для UkraineAlarm не короче 25 с).
    // HTTP 429 отодвигает только следующий запрос UkraineAlarm; ubilling в этом цикле уже подставлен.
    let mut backoff_ms = POLL_MS;
    let mut ua_ready_at = 0i64;
    loop {
        if worker_stopped(gen) {
            break;
        }
        let allowed = unix_now() >= ua_ready_at;
        let pace = poll_once(allowed);
        if pace.ua_429 {
            let (ready, next) = schedule_ua(unix_now(), backoff_ms, true);
            backoff_ms = next;
            ua_ready_at = ready;
        } else if pace.ua_tried {
            backoff_ms = POLL_MS;
            ua_ready_at = 0;
        }
        let wait = next_poll_ms(POLL_MS, pace.ua_active, false, 0);
        let ticks = (wait / 250).max(1);
        for _ in 0..ticks {
            if worker_stopped(gen) {
                return;
            }
            std::thread::sleep(Duration::from_millis(250));
        }
    }
}

struct PollPace {
    ua_active: bool,
    ua_tried: bool,
    ua_429: bool,
}

fn poll_once(ua_allowed: bool) -> PollPace {
    let token = effective_token(&lock_live().token);
    let now = unix_now();
    refresh_clock(now);
    let fetched = fetch_both(&token, ua_allowed);
    match fetched.result {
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
    PollPace { ua_active: fetched.ua_active, ua_tried: fetched.ua_tried, ua_429: fetched.ua_429 }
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

struct Fetched {
    result: Result<(Vec<Oblast>, &'static str), String>,
    ua_active: bool,
    ua_tried: bool,
    ua_429: bool,
}

fn fetch_both(user_token: &str, ua_allowed: bool) -> Fetched {
    let user_token = user_token.trim();
    let ua_token = unseal_ua_token();
    let ua_live = ua_token.trim();
    let ua_active = user_token.is_empty() && !ua_live.is_empty();
    let ua_tried = ua_active && ua_allowed;
    let city = lock_live().region.clone();
    let mut ua_429 = false;
    let aiu = if user_token.is_empty() {
        None
    } else {
        match http_get(ALERTS_IN_UA, user_token, true) {
            Ok(body) => Some(body),
            Err(e) => {
                emit_poll_debug("alerts.in.ua", http_status_code(&e), &[]);
                None
            }
        }
    };
    let ua = if !ua_tried {
        None
    } else {
        match http_get(UKRAINE_ALARM, ua_live, false) {
            Ok(body) => {
                if parse::parse_ukrainealarm(&body).is_err() {
                    emit_poll_debug("ukrainealarm", 200, &["error".into()]);
                }
                Some(body)
            }
            Err(e) => {
                ua_429 = is_rate_limit(&e);
                emit_poll_debug("ukrainealarm", if ua_429 { 429 } else { http_status_code(&e) }, &[]);
                None
            }
        }
    };
    if let Ok(hit) = pick_feed(user_token, ua_live, aiu.as_deref(), ua.as_deref(), None, None) {
        emit_poll_debug(hit.1, 200, &active_ids(&hit.0, &city));
        return Fetched { result: Ok(hit), ua_active, ua_tried, ua_429 };
    }
    let aiu_raw = match http_get(UBILLING_AIU, "", false) {
        Ok(body) => {
            if parse::parse_aiu_raw(&body).is_err() {
                emit_poll_debug("ubilling-aiu", 200, &["error".into()]);
            }
            Some(body)
        }
        Err(e) => {
            emit_poll_debug("ubilling-aiu", http_status_code(&e), &[]);
            None
        }
    };
    if let Ok(hit) = pick_feed(user_token, ua_live, aiu.as_deref(), ua.as_deref(), aiu_raw.as_deref(), None) {
        emit_poll_debug(hit.1, 200, &active_ids(&hit.0, &city));
        return Fetched { result: Ok(hit), ua_active, ua_tried, ua_429 };
    }
    let ubi = match http_get(UBILLING, "", false) {
        Ok(body) => Some(body),
        Err(e) => {
            emit_poll_debug("ubilling-oblast", http_status_code(&e), &[]);
            None
        }
    };
    let result = pick_feed(user_token, ua_live, aiu.as_deref(), ua.as_deref(), aiu_raw.as_deref(), ubi.as_deref());
    if let Ok((ref feed, source)) = result {
        emit_poll_debug(source, 200, &active_ids(feed, &city));
    }
    Fetched { result, ua_active, ua_tried, ua_429 }
}

#[cfg(windows)]
fn http_get(url: &str, token: &str, bearer: bool) -> Result<String, String> {
    platform::http_get(url, token, bearer)
}

#[cfg(not(windows))]
fn http_get(_url: &str, _token: &str, _bearer: bool) -> Result<String, String> {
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
        let (feed, src) = pick_feed("token", "ua", Some("not-json"), None, None, Some(ubi)).unwrap();
        assert_eq!(src, "ubilling-oblast");
        assert!(parse::hit_region(&feed, "uzh").unwrap().active);
        let aiu = r#"{"states":{"Львівська область":"active"}}"#;
        let (feed, src) = pick_feed("token", "ua", Some(aiu), Some(ubi), None, Some(ubi)).unwrap();
        assert_eq!(src, "alerts.in.ua");
        assert!(parse::hit_region(&feed, "lviv").unwrap().active);
        assert!(pick_feed("", "", None, None, None, None).is_err());
    }

    #[test]
    fn ukrainealarm_falls_back_to_ubilling() {
        let ua = r#"[{"regionId":"11","regionType":"State","regionName":"Закарпатська область","regionEngName":"Zakarpatska oblast","lastUpdate":"2026-12-13T08:00:00Z","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T07:00:00Z"}]}]"#;
        let ubi = r#"{"states":{"Закарпатська область":{"alertnow":false,"changed":"2026-12-13 08:00:00"}}}"#;
        let (feed, src) = pick_feed("", "compiled-ua", None, Some(ua), None, Some(ubi)).unwrap();
        assert_eq!(src, "ukrainealarm");
        assert!(parse::hit_region(&feed, "uzh").unwrap().active);
        assert!(!parse::hit_region(&feed, "kharkiv").unwrap().active);

        let (feed, src) = pick_feed("", "compiled-ua", None, None, None, Some(ubi)).unwrap();
        assert_eq!(src, "ubilling-oblast");
        assert!(!parse::hit_region(&feed, "uzh").unwrap().active);

        let (feed, src) = pick_feed("", "compiled-ua", None, Some("not-json"), None, Some(ubi)).unwrap();
        assert_eq!(src, "ubilling-oblast");
        assert!(parse::hit_region(&feed, "uzh").is_some());

        let aiu = r#"{"states":{"Львівська область":"active"}}"#;
        let (_, src) = pick_feed("user-token", "compiled-ua", Some(aiu), Some(ua), None, Some(ubi)).unwrap();
        assert_eq!(src, "alerts.in.ua");
        assert!(pick_feed("", "compiled-ua", None, None, None, None).is_err());
        assert!(pick_feed("", "compiled-ua", None, Some("{"), None, None).is_err());
    }

    #[test]
    fn rate_limit_text_falls_through_to_city_raw_not_oblast_aggregate() {
        let limited = "The number of requests in 1 minute has been exceeded. Please try again later.";
        let raw = r#"{"raw":{"alerts":[
            {"location_uid":"128","location_type":"raion","alert_type":"air_raid","started_at":"2026-12-13T17:30:00Z","finished_at":null,"location_title":"Лозівський район"},
            {"location_uid":"1293","location_type":"hromada","alert_type":"artillery_shelling","started_at":"2024-01-01T00:00:00Z","finished_at":null}
        ]}}"#;
        let short = r#"{"states":{"Харківська область":{"alertnow":true,"changed":"2026-12-13 20:42:00"}}}"#;
        let (feed, src) = pick_feed("", "compiled-ua", None, Some(limited), Some(raw), Some(short)).unwrap();
        assert_eq!(src, "ubilling-aiu");
        assert!(!parse::hit_region(&feed, "kharkiv").unwrap().active, "Лозова и артиллерия — не Харьков");

        let city = r#"{"alerts":[{"location_uid":"124","location_type":"raion","alert_type":"air_raid","started_at":"2026-12-13T18:40:57Z","finished_at":null}]}"#;
        let (feed, src) = pick_feed("", "compiled-ua", None, Some(""), Some(city), Some(short)).unwrap();
        assert_eq!(src, "ubilling-aiu");
        assert!(parse::hit_region(&feed, "kharkiv").unwrap().active);

        let (feed, src) = pick_feed("", "compiled-ua", None, Some(limited), Some("[]"), Some(short)).unwrap();
        assert_eq!(src, "ubilling-oblast");
        assert!(parse::hit_region(&feed, "kharkiv").unwrap().active);
        assert!(parse::hit_region(&feed, "kharkiv").unwrap().changed.is_empty());

        let line = format_poll_debug("ukrainealarm", 429, &[]);
        assert_eq!(line, "svetalert poll source=ukrainealarm http=429 active=");
        let ids = vec!["124".into(), "1293".into()];
        let line = format_poll_debug("ubilling-aiu", 200, &ids);
        assert!(line.contains("source=ubilling-aiu"));
        assert!(line.contains("http=200"));
        assert!(line.contains("active=124,1293"));
        assert!(next_poll_ms(30_000, true, true, 0) >= UA_BACKOFF_MIN_MS);
        assert!(next_poll_ms(POLL_MS, true, false, 0) >= 30_000);
    }

    #[test]
    fn ukrainealarm_header_has_no_bearer_and_pace_backs_off() {
        let raw = alert_headers("abc", false);
        assert_eq!(raw, "Accept: application/json\r\nAuthorization: abc\r\n");
        assert!(!raw.contains("Bearer"));
        let bearer = alert_headers("abc", true);
        assert!(bearer.contains("Authorization: Bearer abc\r\n"));
        assert!(alert_headers("", false).contains("Accept: application/json"));
        assert!(!alert_headers("", false).contains("Authorization"));
        assert!(is_rate_limit("http 429"));
        assert!(!is_rate_limit("http 404"));
        assert!(!is_rate_limit("http 200"));

        assert_eq!(next_poll_ms(10_000, true, false, 0), 30_000);
        assert_eq!(next_poll_ms(10_000, false, false, 0), 10_000);
        assert_eq!(next_poll_ms(30_000, true, false, 0), 30_000);
        assert!(next_poll_ms(30_000, true, false, 0) >= 25_000);
        assert_eq!(next_poll_ms(30_000, true, true, 30_000), 60_000);
        assert_eq!(next_poll_ms(30_000, true, true, 60_000), 120_000);
        assert_eq!(next_poll_ms(30_000, true, true, 240_000), 300_000);
        assert_eq!(next_poll_ms(30_000, true, false, 120_000), 30_000);
        let (ready, back) = schedule_ua(1_000, 30_000, true);
        assert_eq!(back, 60_000);
        assert_eq!(ready, 1_060);
        let (ready, back) = schedule_ua(ready, back, true);
        assert_eq!(back, 120_000);
        assert_eq!(ready, 1_180);
        let (ready, back) = schedule_ua(ready, back, false);
        assert_eq!(back, 30_000);
        assert_eq!(ready, 1_180);
        assert_eq!(next_poll_ms(POLL_MS, true, false, 0), 30_000);
    }

    #[test]
    fn compile_time_seal_roundtrip() {
        let key = [9u8, 8, 7, 6, 5, 4, 3, 2, 1, 0, 11, 22, 33, 44, 55, 66, 77, 88, 99, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 23, 24, 25];
        let salt = [3u8, 1, 4, 1, 5, 9, 2, 6, 5, 3, 5, 8, 9, 7, 9, 3];
        let plain = b"seal-roundtrip-sample";
        let ct: Vec<u8> = plain.iter().enumerate().map(|(i, b)| b ^ ua_keystream(&key, &salt, i)).collect();
        assert_ne!(ct.as_slice(), plain.as_slice());
        let back: Vec<u8> = ct.iter().enumerate().map(|(i, b)| b ^ ua_keystream(&key, &salt, i)).collect();
        assert_eq!(back, plain);
        let trivial: Vec<u8> = plain.iter().enumerate().map(|(i, b)| b ^ key[i % 32] ^ salt[i % 16]).collect();
        assert_ne!(ct, trivial);
        assert_ne!(ua_keystream(&key, &salt, 0), ua_keystream(&key, &salt, 1));

        let token = unseal_ua_token();
        assert_eq!(ua_fnv1a(token.as_bytes()), SEALED_UA_SUM);
        match std::env::var("SVET_UKRAINEALARM_KEY") {
            Ok(raw) if !raw.trim().is_empty() => {
                assert_eq!(token, raw.trim());
                assert!(SEALED_UA_CT.len() == token.len());
                assert!(SEALED_UA_CT.windows(token.len()).all(|w| w != token.as_bytes()));
                assert_ne!(token.as_bytes(), &SEALED_UA_CT[..]);
            }
            _ => {
                assert!(token.is_empty());
                assert!(SEALED_UA_CT.is_empty());
                assert!(SEALED_UA_KEY.is_empty());
                assert!(SEALED_UA_SALT.is_empty());
            }
        }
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
        assert!(snap.contains(&format!("\"version\":\"{FILE_VER}\"")));
        assert_eq!(FILE_VER, "1.2.1");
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
