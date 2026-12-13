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

pub fn classify(store: &mut Store, seen: &[(String, String)]) -> Vec<Device> {
    if !store.baseline {
        for (mac, _) in seen {
            let m = norm_mac(mac);
            if store.hidden.iter().any(|h| h == &m) {
                continue;
            }
            if !store.known.iter().any(|k| k == &m) {
                store.known.push(m);
            }
        }
        store.baseline = true;
    }
    let mut out = Vec::new();
    for (mac, ip) in seen {
        let m = norm_mac(mac);
        if store.hidden.iter().any(|h| h == &m) {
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
    store.hidden.retain(|h| h != &m);
    if !store.known.iter().any(|k| k == &m) {
        store.known.push(m);
    }
    store.baseline = true;
}

pub fn hide_device(store: &mut Store, mac: &str) {
    let m = norm_mac(mac);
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

fn esc(s: &str) -> String {
    let mut o = String::new();
    for c in s.chars() {
        match c {
            '"' => o.push_str("\\\""),
            '\\' => o.push_str("\\\\"),
            c if c < ' ' => o.push(' '),
            c => o.push(c),
        }
    }
    o
}

pub fn save(path: &Path, store: &Store) {
    if let Some(dir) = path.parent() {
        let _ = fs::create_dir_all(dir);
    }
    let known = store.known.iter().map(|s| format!("\"{}\"", esc(s))).collect::<Vec<_>>().join(",");
    let hidden = store.hidden.iter().map(|s| format!("\"{}\"", esc(s))).collect::<Vec<_>>().join(",");
    let mut access = String::new();
    for (i, a) in store.access.iter().enumerate() {
        if i > 0 {
            access.push(',');
        }
        access.push_str(&format!(
            r#"{{"app":"{}","kind":"{}","start":{},"end":{}}}"#,
            esc(&a.app), esc(&a.kind), a.start, a.end
        ));
    }
    let body = format!(
        "{{\"baseline\":{},\"known\":[{known}],\"hidden\":[{hidden}],\"date\":\"{}\",\"access\":[{access}]}}\n",
        if store.baseline { "true" } else { "false" },
        esc(&store.date)
    );
    let tmp = path.with_extension("json.new");
    if fs::write(&tmp, body).is_ok() && fs::rename(&tmp, path).is_err() {
        let _ = fs::remove_file(tmp);
    }
}

pub fn load(path: &Path) -> Store {
    let text = fs::read_to_string(path).unwrap_or_default();
    let Ok(v) = parse_obj(&text) else { return Store::default() };
    v
}

fn parse_obj(text: &str) -> Result<Store, ()> {
    // свой маленький разбор, чтобы не тащить парсер из другой библиотеки
    fn find_str_array(text: &str, key: &str) -> Vec<String> {
        let pat = format!("\"{key}\"");
        let Some(i) = text.find(&pat) else { return Vec::new() };
        let rest = &text[i + pat.len()..];
        let Some(b) = rest.find('[') else { return Vec::new() };
        let Some(e) = rest[b..].find(']') else { return Vec::new() };
        let inner = &rest[b + 1..b + e];
        let mut out = Vec::new();
        let mut cur = String::new();
        let mut in_s = false;
        let mut esc = false;
        for c in inner.chars() {
            if in_s {
                if esc {
                    cur.push(c);
                    esc = false;
                } else if c == '\\' {
                    esc = true;
                } else if c == '"' {
                    out.push(std::mem::take(&mut cur));
                    in_s = false;
                } else {
                    cur.push(c);
                }
            } else if c == '"' {
                in_s = true;
            }
        }
        out
    }
    let baseline = text.contains("\"baseline\":true") || text.contains("\"baseline\": true");
    let date = {
        let key = "\"date\"";
        text.find(key).and_then(|i| {
            let rest = &text[i + key.len()..];
            let q1 = rest.find('"')?;
            let rest = &rest[q1 + 1..];
            let q2 = rest.find('"')?;
            Some(rest[..q2].to_string())
        }).unwrap_or_default()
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
    Ok(Store { baseline, known: find_str_array(text, "known"), hidden: find_str_array(text, "hidden"), date, access })
}

fn grab(obj: &str, key: &str) -> String {
    let pat = format!("\"{key}\"");
    let Some(i) = obj.find(&pat) else { return String::new() };
    let rest = &obj[i + pat.len()..];
    let Some(q1) = rest.find('"') else { return String::new() };
    let rest = &rest[q1 + 1..];
    let Some(q2) = rest.find('"') else { return String::new() };
    rest[..q2].to_string()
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

pub fn snapshot_json(store: &Store, devices: &[Device], now: i64, midnight: i64, cam: bool, mic: bool, err: &str) -> String {
    let mut access = String::new();
    for (i, a) in store.access.iter().enumerate() {
        if i > 0 {
            access.push(',');
        }
        let end = if a.end == 0 { String::new() } else { hhmm(a.end, midnight) };
        let sec = if a.end == 0 { (now - a.start).max(0) } else { (a.end - a.start).max(0) };
        access.push_str(&format!(
            r#"{{"app":"{}","kind":"{}","start":"{}","end":"{}","sec":{sec}}}"#,
            esc(&a.app), esc(&a.kind), hhmm(a.start, midnight), esc(&end)
        ));
    }
    let mut devs = String::new();
    for (i, d) in devices.iter().enumerate() {
        if i > 0 {
            devs.push(',');
        }
        devs.push_str(&format!(
            r#"{{"ip":"{}","mac":"{}","vendor":"{}","status":"{}"}}"#,
            esc(&d.ip), esc(&d.mac), esc(&d.vendor), esc(&d.status)
        ));
    }
    format!(
        r#"{{"ok":{ok},"version":"1.0.0","api":1,"cam":{cam},"mic":{mic},"error":"{}","access":[{access}],"devices":[{devs}]}}"#,
        esc(err),
        ok = if err.is_empty() { "true" } else { "false" },
        cam = if cam { "true" } else { "false" },
        mic = if mic { "true" } else { "false" },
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
        let snap = snapshot_json(&loaded, &[], 1_400, 0, false, false, "");
        assert!(snap.contains("Zoom"));
        assert!(snap.contains("\"ok\":true"));
        let _ = fs::remove_dir_all(dir);
    }
}
