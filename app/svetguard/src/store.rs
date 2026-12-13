//! Известные и скрытые MAC, плюс сегодняшний журнал камеры и микрофона.
//! Первый осмотр сети становится базой: уже видимые устройства не считаются «новыми».

use crate::consent::friendly;
use crate::lan::norm_mac;
use crate::oui::vendor_name;
use std::fs;
use std::path::Path;

#[derive(Clone, Debug, PartialEq)]
pub struct Device {
    pub ip: String,
    pub mac: String,
    pub vendor: String,
    pub status: String, // known | new
}

#[derive(Clone, Debug, PartialEq)]
pub struct Access {
    pub app: String,
    pub kind: String, // cam | mic
    pub start: i64,
    pub end: i64,
}

#[derive(Clone, Debug, Default)]
pub struct Store {
    pub baseline: bool,
    pub known: Vec<String>,
    pub hidden: Vec<String>,
    pub date: String,
    pub access: Vec<Access>,
}

#[derive(Clone, Debug)]
pub struct LiveUse {
    pub app: String,
    pub kind: String,
}

pub fn normalize(store: &mut Store) {
    canon_macs(&mut store.known);
    canon_macs(&mut store.hidden);
    store.known.retain(|m| !store.hidden.iter().any(|h| h == m));
}

fn canon_macs(list: &mut Vec<String>) {
    let mut out = Vec::new();
    for s in list.drain(..) {
        let m = norm_mac(&s);
        if m.is_empty() || out.iter().any(|e| e == &m) {
            continue;
        }
        out.push(m);
    }
    *list = out;
}

pub fn classify(store: &mut Store, seen: &[(String, String)]) -> Vec<Device> {
    if !store.baseline {
        for (mac, _) in seen {
            let m = norm_mac(mac);
            if m.is_empty() || store.hidden.iter().any(|h| h == &m) {
                continue;
            }
            if !store.known.iter().any(|k| k == &m) {
                store.known.push(m);
            }
        }
        store.baseline = true;
    }
    let mut out: Vec<Device> = Vec::new();
    for (mac, ip) in seen {
        let m = norm_mac(mac);
        if m.is_empty() || store.hidden.iter().any(|h| h == &m) {
            continue;
        }
        if out.iter().any(|d| d.mac == m) {
            continue;
        }
        let status = if store.known.iter().any(|k| k == &m) { "known" } else { "new" };
        out.push(Device { ip: ip.clone(), mac: m.clone(), vendor: vendor_name(&m).to_string(), status: status.into() });
    }
    out.sort_by(|a, b| a.mac.cmp(&b.mac));
    out
}

pub fn mark_known(store: &mut Store, mac: &str) {
    let m = norm_mac(mac);
    if m.is_empty() {
        return;
    }
    store.hidden.retain(|h| h != &m);
    if !store.known.iter().any(|k| k == &m) {
        store.known.push(m);
    }
    store.baseline = true;
}

pub fn hide_device(store: &mut Store, mac: &str) {
    let m = norm_mac(mac);
    if m.is_empty() {
        return;
    }
    store.known.retain(|k| k != &m);
    if !store.hidden.iter().any(|h| h == &m) {
        store.hidden.push(m);
    }
    store.baseline = true;
}

pub fn observe_access(store: &mut Store, today: &str, live: &[LiveUse], now: i64) {
    if store.date != today {
        store.date = today.to_string();
        store.access.clear();
    }
    for a in &mut store.access {
        if a.end == 0 && !live.iter().any(|l| l.app == a.app && l.kind == a.kind) {
            a.end = now.max(a.start);
        }
    }
    for l in live {
        if l.app.is_empty() {
            continue;
        }
        let open = store.access.iter().any(|a| a.end == 0 && a.app == l.app && a.kind == l.kind);
        if !open {
            store.access.push(Access { app: l.app.clone(), kind: l.kind.clone(), start: now, end: 0 });
        }
    }
    if store.access.len() > 80 {
        let n = store.access.len() - 80;
        store.access.drain(0..n);
    }
}

pub fn live_from_keys(kind: &str, keys: &[(String, u64, u64)]) -> Vec<LiveUse> {
    let mut out = Vec::new();
    for (key, start, stop) in keys {
        if crate::consent::is_active(*start, *stop) {
            let app = friendly(key);
            if !app.is_empty() && !out.iter().any(|l: &LiveUse| l.app == app && l.kind == kind) {
                out.push(LiveUse { app, kind: kind.into() });
            }
        }
    }
    out
}

pub fn json_escape(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '"' => o.push_str("\\\""),
            '\\' => o.push_str("\\\\"),
            '\n' => o.push_str("\\n"),
            '\r' => o.push_str("\\r"),
            '\t' => o.push_str("\\t"),
            c if (c as u32) < 0x20 => o.push_str(&format!("\\u{:04x}", c as u32)),
            c => o.push(c),
        }
    }
    o
}

pub fn save(path: &Path, store: &Store) {
    if let Some(dir) = path.parent() {
        if fs::create_dir_all(dir).is_err() {
            return;
        }
    }
    let mut clean = store.clone();
    normalize(&mut clean);
    let body = render_store(&clean);
    let _ = crate::seal::write_store(path, body.as_bytes());
}

fn render_store(store: &Store) -> String {
    let known = store.known.iter().map(|s| format!("\"{}\"", json_escape(s))).collect::<Vec<_>>().join(",");
    let hidden = store.hidden.iter().map(|s| format!("\"{}\"", json_escape(s))).collect::<Vec<_>>().join(",");
    let mut access = String::new();
    for (i, a) in store.access.iter().enumerate() {
        if i > 0 {
            access.push(',');
        }
        access.push_str(&format!(
            r#"{{"app":"{}","kind":"{}","start":{},"end":{}}}"#,
            json_escape(&a.app),
            json_escape(&a.kind),
            a.start,
            a.end
        ));
    }
    format!(
        "{{\"baseline\":{},\"known\":[{known}],\"hidden\":[{hidden}],\"date\":\"{}\",\"access\":[{access}]}}\n",
        if store.baseline { "true" } else { "false" },
        json_escape(&store.date)
    )
}

pub fn load(path: &Path) -> Store {
    let text = match crate::seal::read_store(path, crate::seal::Kind::Json) {
        crate::seal::Read::Data { bytes, .. } => String::from_utf8_lossy(&bytes).into_owned(),
        _ => return Store::default(),
    };
    let Ok(v) = parse_obj(&text) else { return Store::default() };
    v
}

/// JSON-строка с позиции открывающей кавычки. Возвращает текст и сколько байт съедено.
fn parse_json_str(s: &str) -> Option<(String, usize)> {
    let b = s.as_bytes();
    if b.first() != Some(&b'"') {
        return None;
    }
    let mut o = String::new();
    let mut i = 1usize;
    while i < b.len() {
        match b[i] {
            b'"' => return Some((o, i + 1)),
            b'\\' => {
                i += 1;
                if i >= b.len() {
                    return None;
                }
                match b[i] {
                    b'"' => o.push('"'),
                    b'\\' => o.push('\\'),
                    b'/' => o.push('/'),
                    b'n' => o.push('\n'),
                    b'r' => o.push('\r'),
                    b't' => o.push('\t'),
                    b'b' => o.push('\u{0008}'),
                    b'f' => o.push('\u{000c}'),
                    b'u' => {
                        if i + 4 >= b.len() {
                            return None;
                        }
                        let hex = std::str::from_utf8(&b[i + 1..i + 5]).ok()?;
                        let v = u32::from_str_radix(hex, 16).ok()?;
                        o.push(char::from_u32(v)?);
                        i += 4;
                    }
                    _ => return None,
                }
                i += 1;
            }
            _ => {
                let ch = s[i..].chars().next()?;
                o.push(ch);
                i += ch.len_utf8();
            }
        }
    }
    None
}

fn find_str_array(text: &str, key: &str) -> Vec<String> {
    let pat = format!("\"{key}\"");
    let Some(i) = text.find(&pat) else { return Vec::new() };
    let rest = &text[i + pat.len()..];
    let Some(b) = rest.find('[') else { return Vec::new() };
    let mut inner = &rest[b + 1..];
    let mut out = Vec::new();
    loop {
        inner = inner.trim_start();
        if inner.is_empty() || inner.starts_with(']') {
            break;
        }
        if inner.starts_with(',') {
            inner = &inner[1..];
            continue;
        }
        let Some((s, n)) = parse_json_str(inner) else { break };
        out.push(s);
        inner = &inner[n..];
    }
    out
}

fn parse_obj(text: &str) -> Result<Store, ()> {
    let baseline = text.contains("\"baseline\":true") || text.contains("\"baseline\": true");
    let date = {
        let key = "\"date\"";
        text.find(key)
            .and_then(|i| {
                let rest = &text[i + key.len()..];
                let q = rest.find('"')?;
                parse_json_str(&rest[q..]).map(|(s, _)| s)
            })
            .unwrap_or_default()
    };
    let mut access = Vec::new();
    if let Some(i) = text.find("\"access\"") {
        let rest = &text[i..];
        if let Some(b) = rest.find('[') {
            let arr = &rest[b + 1..];
            for part in arr.split("{").skip(1) {
                let end = part.find('}').unwrap_or(part.len());
                let obj = &part[..end];
                let app = grab(obj, "app");
                let kind = grab(obj, "kind");
                let start = grab_num(obj, "start");
                let endn = grab_num(obj, "end");
                if !app.is_empty() {
                    access.push(Access { app, kind, start, end: endn });
                }
            }
        }
    }
    let mut store = Store { baseline, known: find_str_array(text, "known"), hidden: find_str_array(text, "hidden"), date, access };
    normalize(&mut store);
    Ok(store)
}

fn grab(obj: &str, key: &str) -> String {
    let pat = format!("\"{key}\"");
    let Some(i) = obj.find(&pat) else { return String::new() };
    let rest = &obj[i + pat.len()..];
    let Some(q) = rest.find('"') else { return String::new() };
    parse_json_str(&rest[q..]).map(|(s, _)| s).unwrap_or_default()
}

fn grab_num(obj: &str, key: &str) -> i64 {
    let pat = format!("\"{key}\"");
    let Some(i) = obj.find(&pat) else { return 0 };
    let rest = obj[i + pat.len()..].trim_start_matches(|c: char| c == ':' || c.is_whitespace());
    let n: String = rest.chars().take_while(|c| c.is_ascii_digit() || *c == '-').collect();
    n.parse().unwrap_or(0)
}

pub fn hhmm(unix: i64, midnight: i64) -> String {
    let sec = (unix - midnight).rem_euclid(86400);
    format!("{:02}:{:02}", sec / 3600, (sec % 3600) / 60)
}

pub struct WatchJSON {
    pub power: String,
    pub log: String,
    pub net: String,
    pub startup: String,
    pub startup_new: i32,
}

impl Default for WatchJSON {
    fn default() -> Self {
        Self {
            power: r#"{"ac":"unknown","percent":-1,"life_sec":-1,"charging":false,"saver":false,"present":false}"#.into(),
            log: "[]".into(),
            net: "[]".into(),
            startup: "[]".into(),
            startup_new: 0,
        }
    }
}

pub fn snapshot_json(store: &Store, devices: &[Device], now: i64, midnight: i64, cam: bool, mic: bool, err: &str, watch: &WatchJSON) -> String {
    let mut access = String::new();
    for (i, a) in store.access.iter().enumerate() {
        if i > 0 {
            access.push(',');
        }
        let end = if a.end == 0 { String::new() } else { hhmm(a.end, midnight) };
        let sec = if a.end == 0 { (now - a.start).max(0) } else { (a.end - a.start).max(0) };
        access.push_str(&format!(
            r#"{{"app":"{}","kind":"{}","start":"{}","end":"{}","sec":{sec}}}"#,
            json_escape(&a.app),
            json_escape(&a.kind),
            json_escape(&hhmm(a.start, midnight)),
            json_escape(&end)
        ));
    }
    let mut devs = String::new();
    for (i, d) in devices.iter().enumerate() {
        if i > 0 {
            devs.push(',');
        }
        devs.push_str(&format!(
            r#"{{"ip":"{}","mac":"{}","vendor":"{}","status":"{}"}}"#,
            json_escape(&d.ip),
            json_escape(&d.mac),
            json_escape(&d.vendor),
            json_escape(&d.status)
        ));
    }
    format!(
        r#"{{"ok":{ok},"version":"{ver}","api":1,"cam":{cam},"mic":{mic},"error":"{}","access":[{access}],"devices":[{devs}],"power":{power},"power_log":{log},"net":{net},"startup":{startup},"startup_new":{startup_new}}}"#,
        json_escape(err),
        ver = crate::FILE_VER,
        ok = if err.is_empty() { "true" } else { "false" },
        cam = if cam { "true" } else { "false" },
        mic = if mic { "true" } else { "false" },
        power = watch.power,
        log = watch.log,
        net = watch.net,
        startup = watch.startup,
        startup_new = watch.startup_new,
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    #[test]
    fn baseline_then_new_device() {
        let mut s = Store::default();
        let first = classify(&mut s, &[("aa:bb:cc:dd:ee:01".into(), "192.168.1.2".into())]);
        assert!(s.baseline);
        assert!(first.iter().all(|d| d.status == "known"));
        let second = classify(&mut s, &[
            ("aa:bb:cc:dd:ee:01".into(), "192.168.1.2".into()),
            ("3C:22:FB:00:00:09".into(), "192.168.1.9".into()),
        ]);
        let neu = second.iter().find(|d| d.mac == "3C:22:FB:00:00:09").unwrap();
        assert_eq!(neu.status, "new");
        assert_eq!(neu.vendor, "Apple");
        mark_known(&mut s, "3c:22:fb:00:00:09");
        let third = classify(&mut s, &[("3C:22:FB:00:00:09".into(), "192.168.1.9".into())]);
        assert_eq!(third[0].status, "known");
        hide_device(&mut s, "3C:22:FB:00:00:09");
        let fourth = classify(&mut s, &[("3C:22:FB:00:00:09".into(), "192.168.1.9".into())]);
        assert!(fourth.is_empty());
    }

    #[test]
    fn access_log_and_file() {
        let mut s = Store::default();
        let live = vec![LiveUse { app: "Zoom".into(), kind: "mic".into() }];
        observe_access(&mut s, "2026-12-13", &live, 1_000);
        observe_access(&mut s, "2026-12-13", &live, 1_100);
        assert_eq!(s.access.len(), 1);
        assert_eq!(s.access[0].end, 0);
        observe_access(&mut s, "2026-12-13", &[], 1_400);
        assert_eq!(s.access[0].end, 1_400);
        let keys = vec![("C:\\Zoom\\Zoom.exe".into(), 10u64, 0u64)];
        let live = live_from_keys("cam", &keys);
        assert_eq!(live[0].app, "Zoom");
        let dir = std::env::temp_dir().join(format!("svetguard-{}", SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos()));
        let path = dir.join("guard_devices.json");
        save(&path, &s);
        let loaded = load(&path);
        assert!(loaded.access.iter().any(|a| a.app == "Zoom" && a.kind == "mic"));
        let snap = snapshot_json(&loaded, &[], 1_400, 0, false, false, "", &WatchJSON::default());
        assert!(snap.contains("Zoom"));
        assert!(snap.contains("\"ok\":true"));
        assert!(snap.contains(&format!("\"version\":\"{}\"", crate::FILE_VER)));
        let _ = fs::remove_dir_all(dir);
    }

    #[test]
    fn json_escape_roundtrip_and_unique_macs() {
        assert_eq!(json_escape("a\"b\\c\n\r\t\u{0001}"), "a\\\"b\\\\c\\n\\r\\t\\u0001");
        assert_eq!(json_escape("Камера"), "Камера");
        let mut s = Store::default();
        s.baseline = true;
        s.date = "2026-12-13".into();
        s.known = vec!["aa:bb:cc:dd:ee:01".into(), "AA:BB:CC:DD:EE:01".into(), "not-a-mac".into()];
        s.hidden = vec!["3c:22:fb:00:00:09".into(), "3C:22:FB:00:00:09".into()];
        s.access.push(Access { app: "Zoom \"A\"\\x".into(), kind: "mic".into(), start: 5, end: 9 });
        s.access.push(Access { app: "Ім'я\nпроги".into(), kind: "cam".into(), start: 1, end: 2 });
        let dir = std::env::temp_dir().join(format!("svetguard-json-{}", SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos()));
        let path = dir.join("guard_devices.json");
        save(&path, &s);
        let raw = fs::read(&path).unwrap();
        assert!(raw.starts_with(b"SVETENC1"), "на диске зашифрованный конверт");
        assert!(!raw.windows(17).any(|w| w == b"AA:BB:CC:DD:EE:01"));
        assert!(!raw.windows(8).any(|w| w == b"\"known\""));
        let loaded = load(&path);
        assert_eq!(loaded.known.iter().filter(|m| m.as_str() == "AA:BB:CC:DD:EE:01").count(), 1);
        assert_eq!(loaded.known, vec!["AA:BB:CC:DD:EE:01".to_string()]);
        assert_eq!(loaded.hidden, vec!["3C:22:FB:00:00:09".to_string()]);
        assert_eq!(loaded.access[0].app, "Zoom \"A\"\\x");
        assert_eq!(loaded.access[1].app, "Ім'я\nпроги");
        let dev = Device { ip: "192.168.0.2".into(), mac: "02:00:00:00:00:01".into(), vendor: "Приватний MAC".into(), status: "new".into() };
        let snap = snapshot_json(&loaded, &[dev], 10, 0, false, false, "кавычка \" и \\", &WatchJSON::default());
        assert!(snap.contains("Приватний MAC"));
        assert!(snap.contains(r#"кавычка \" и \\"#));
        assert!(snap.contains(&format!("\"version\":\"{}\"", crate::FILE_VER)));
        assert!(snap.contains(r#""startup_new":0"#));
        let _ = fs::remove_dir_all(dir);
    }

    #[test]
    fn private_vendor_on_new_device() {
        let mut s = Store { baseline: true, ..Store::default() };
        let devs = classify(&mut s, &[("02:aa:bb:cc:dd:ee".into(), "192.168.1.15".into())]);
        assert_eq!(devs.len(), 1);
        assert_eq!(devs[0].mac, "02:AA:BB:CC:DD:EE");
        assert_eq!(devs[0].vendor, "Приватний MAC");
        assert_eq!(devs[0].status, "new");
        mark_known(&mut s, "not a mac");
        assert!(s.known.is_empty());
    }
}
