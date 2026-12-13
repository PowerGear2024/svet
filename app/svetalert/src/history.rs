//! Сегодняшний журнал тревог. Хранится в alert_history.json и переживает перезапуск.

use std::fs;
use std::path::Path;

#[derive(Clone, Debug, PartialEq)]
pub struct Span {
    pub start: i64,
    pub end: i64, // 0 — ещё идёт
}

#[derive(Clone, Debug, PartialEq)]
pub struct Hist {
    pub date: String,
    pub region: String,
    pub items: Vec<Span>,
}

impl Default for Hist {
    fn default() -> Self {
        Self { date: String::new(), region: String::new(), items: Vec::new() }
    }
}

/// Короче двух опросов (30 с × 2) в журнал не пишем: такой отрезок — дребезг, не тревога.
pub const MIN_SPAN_SEC: i64 = 60;
pub const CONFIRM_POLLS: u8 = 2;

/// Два подряд одинаковых ответа включают или выключают тревогу.
/// Один чужой опрос или смена источника состояние не переворачивает.
#[derive(Clone, Debug, PartialEq)]
pub struct Confirm {
    pub region: String,
    pub on: bool,
    pub yes: u8,
    pub no: u8,
}

impl Default for Confirm {
    fn default() -> Self {
        Self { region: String::new(), on: false, yes: 0, no: 0 }
    }
}

pub fn confirm_poll(c: &mut Confirm, region: &str, raw: bool) -> bool {
    if c.region != region {
        *c = Confirm { region: region.to_string(), on: false, yes: 0, no: 0 };
    }
    if raw {
        c.no = 0;
        c.yes = c.yes.saturating_add(1);
        if c.yes >= CONFIRM_POLLS {
            c.on = true;
        }
    } else {
        c.yes = 0;
        c.no = c.no.saturating_add(1);
        if c.no >= CONFIRM_POLLS {
            c.on = false;
        }
    }
    c.on
}

/// observe обновляет журнал. В первый замер дня начало берётся из подсказки
/// (момент changed, если он сегодня, иначе полночь — тревога тянется со вчера).
/// Пока программа уже следит, смена тишина→тревога пишется как «сейчас».
/// Закрытый отрезок короче MIN_SPAN_SEC выбрасывается и в журнал не попадает.
pub fn observe(h: &mut Hist, today: &str, region: &str, active: bool, now: i64, hint: i64) {
    let fresh = h.date != today || h.region != region;
    if fresh {
        *h = Hist { date: today.to_string(), region: region.to_string(), items: Vec::new() };
    }
    let open = h.items.last().map(|s| s.end == 0).unwrap_or(false);
    if active && !open {
        let start = if fresh && hint > 0 && hint <= now { hint } else { now };
        h.items.push(Span { start, end: 0 });
        if h.items.len() > 64 {
            h.items.drain(0..h.items.len() - 64);
        }
    } else if !active && open {
        if let Some(s) = h.items.last_mut() {
            s.end = now.max(s.start);
            if s.end - s.start < MIN_SPAN_SEC {
                h.items.pop();
            }
        }
    }
}

pub fn summary(h: &Hist, now: i64) -> (usize, i64) {
    let mut total = 0i64;
    for s in &h.items {
        let end = if s.end == 0 { now } else { s.end };
        if end > s.start {
            total += end - s.start;
        }
    }
    (h.items.len(), total)
}

pub fn elapsed(h: &Hist, now: i64) -> i64 {
    match h.items.last() {
        Some(s) if s.end == 0 && now >= s.start => now - s.start,
        _ => 0,
    }
}

/// Подсказка начала: штамп «YYYY-MM-DD HH:MM:SS» в тот же местный день, что и today.
/// midnight — unix местной полуночи этого дня.
pub fn hint_from_stamp(changed: &str, today: &str, midnight: i64, active: bool) -> i64 {
    let changed = changed.trim();
    if !active {
        return 0;
    }
    if let Some(rest) = changed.strip_prefix(today) {
        if let Some(sec) = hms_secs(rest.trim()) {
            return midnight + sec;
        }
    }
    // дата раньше сегодняшнего дня — считаем, что тревога идёт с полуночи
    if changed.len() >= 10 && &changed[..10] < today && changed.as_bytes().get(4) == Some(&b'-') {
        return midnight;
    }
    0
}

fn hms_secs(s: &str) -> Option<i64> {
    let mut p = s.split(':');
    let h: i64 = p.next()?.parse().ok()?;
    let m: i64 = p.next()?.parse().ok()?;
    let sec: i64 = p.next().unwrap_or("0").chars().take_while(|c| c.is_ascii_digit()).collect::<String>().parse().ok()?;
    if (0..24).contains(&h) && (0..60).contains(&m) && (0..60).contains(&sec) {
        Some(h * 3600 + m * 60 + sec)
    } else {
        None
    }
}

pub fn hhmm(unix: i64, midnight: i64) -> String {
    let mut sec = unix - midnight;
    if !(0..86400).contains(&sec) {
        sec = sec.rem_euclid(86400);
    }
    format!("{:02}:{:02}", sec / 3600, (sec % 3600) / 60)
}

pub fn save(path: &Path, h: &Hist) {
    if let Some(dir) = path.parent() {
        let _ = fs::create_dir_all(dir);
    }
    let mut items = String::new();
    for (i, s) in h.items.iter().enumerate() {
        if i > 0 {
            items.push(',');
        }
        items.push_str(&format!(r#"{{"start":{},"end":{}}}"#, s.start, s.end));
    }
    let body = format!(
        "{{\"date\":\"{}\",\"region\":\"{}\",\"items\":[{}]}}\n",
        crate::jsonutil::json_escape(&h.date),
        crate::jsonutil::json_escape(&h.region),
        items
    );
    let _ = crate::seal::write_store(path, body.as_bytes());
}

pub fn load(path: &Path) -> Hist {
    let text = match crate::seal::read_store(path, crate::seal::Kind::Json) {
        crate::seal::Read::Data { bytes, .. } => String::from_utf8_lossy(&bytes).into_owned(),
        _ => return Hist::default(),
    };
    let v = match crate::jsonutil::parse_json(&text) {
        Ok(v) => v,
        Err(_) => return Hist::default(),
    };
    let mut h = Hist {
        date: v.get("date").and_then(|x| x.as_str()).unwrap_or("").to_string(),
        region: v.get("region").and_then(|x| x.as_str()).unwrap_or("").to_string(),
        items: Vec::new(),
    };
    if let Some(arr) = v.get("items").and_then(|x| x.as_arr()) {
        for it in arr {
            let start = it.get("start").and_then(|x| match x {
                crate::jsonutil::Val::Num(n) => Some(*n as i64),
                _ => None,
            });
            let end = it.get("end").and_then(|x| match x {
                crate::jsonutil::Val::Num(n) => Some(*n as i64),
                _ => None,
            });
            if let (Some(start), Some(end)) = (start, end) {
                h.items.push(Span { start, end });
            }
        }
    }
    h
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    #[test]
    fn transitions_and_summary() {
        let mut h = Hist::default();
        let mid = 1_700_000_000;
        observe(&mut h, "2026-12-13", "uzh", false, mid, 0);
        assert_eq!(summary(&h, mid), (0, 0));
        observe(&mut h, "2026-12-13", "uzh", true, mid + 60, 0);
        observe(&mut h, "2026-12-13", "uzh", true, mid + 120, 0); // всё ещё идёт
        assert_eq!(elapsed(&h, mid + 180), 120);
        observe(&mut h, "2026-12-13", "uzh", false, mid + 60 + 600, 0);
        let (n, total) = summary(&h, mid + 9999);
        assert_eq!(n, 1);
        assert_eq!(total, 600);
        // новый день сбрасывает
        observe(&mut h, "2026-12-14", "uzh", true, mid + 90_000, mid + 86_400);
        assert_eq!(h.items.len(), 1);
        assert_eq!(h.items[0].start, mid + 86_400);
    }

    #[test]
    fn hint_and_persist() {
        let mid = 1_700_000_000;
        assert_eq!(hint_from_stamp("2026-12-13 12:22:15", "2026-12-13", mid, true), mid + 12 * 3600 + 22 * 60 + 15);
        assert_eq!(hint_from_stamp("2026-12-12 01:00:00", "2026-12-13", mid, true), mid);
        assert_eq!(hint_from_stamp("2026-12-13 12:00:00", "2026-12-13", mid, false), 0);

        let mut h = Hist::default();
        observe(&mut h, "2026-12-13", "kharkiv", true, mid + 100, mid + 10);
        let dir = std::env::temp_dir().join(format!("svetalert-hist-{}", SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos()));
        let path = dir.join("alert_history.json");
        save(&path, &h);
        let sealed = fs::read(&path).unwrap();
        assert!(sealed.starts_with(b"SVETENC1"));
        assert!(!sealed.windows(7).any(|w| w == b"kharkiv"));
        let loaded = load(&path);
        assert_eq!(loaded.region, "kharkiv");
        assert_eq!(loaded.items.len(), 1);
        assert_eq!(loaded.items[0].end, 0);
        // перезапуск посреди тревоги не открывает вторую
        let mut again = loaded;
        observe(&mut again, "2026-12-13", "kharkiv", true, mid + 200, mid + 10);
        assert_eq!(again.items.len(), 1);
        let _ = fs::remove_dir_all(dir);
    }

    #[test]
    fn two_polls_to_start_and_end_and_short_spans_drop() {
        let mut c = Confirm::default();
        assert!(!confirm_poll(&mut c, "kharkiv", true));
        assert!(confirm_poll(&mut c, "kharkiv", true));
        assert!(confirm_poll(&mut c, "kharkiv", false), "один тихий опрос не гасит");
        assert!(!confirm_poll(&mut c, "kharkiv", false));
        assert!(!confirm_poll(&mut c, "uzh", true), "смена города начинает сначала");

        let mut flap = Confirm::default();
        for raw in [true, false, true, false, true] {
            assert!(!confirm_poll(&mut flap, "kharkiv", raw));
        }

        let t0 = 1_700_000_000;
        let mut h = Hist::default();
        let mut c = Confirm::default();
        let step = |h: &mut Hist, c: &mut Confirm, raw, at| {
            let on = confirm_poll(c, "kharkiv", raw);
            observe(h, "2026-12-13", "kharkiv", on, at, 0);
            on
        };
        assert!(!step(&mut h, &mut c, true, t0));
        assert!(h.items.is_empty());
        assert!(step(&mut h, &mut c, true, t0 + 10));
        assert_eq!(h.items.len(), 1);
        assert_eq!(h.items[0].start, t0 + 10);
        assert_eq!(h.items[0].end, 0);
        assert!(step(&mut h, &mut c, false, t0 + 20), "один тихий опрос не рвёт тревогу");
        assert_eq!(h.items.len(), 1);
        assert_eq!(h.items[0].end, 0);
        assert!(!step(&mut h, &mut c, false, t0 + 25));
        assert!(h.items.is_empty(), "короче минуты — записи нет");

        let mut h = Hist::default();
        let mut c = Confirm::default();
        step(&mut h, &mut c, true, t0);
        step(&mut h, &mut c, true, t0 + 30);
        step(&mut h, &mut c, true, t0 + 90);
        step(&mut h, &mut c, false, t0 + 120);
        step(&mut h, &mut c, false, t0 + 150);
        assert_eq!(h.items.len(), 1);
        assert_eq!(h.items[0].start, t0 + 30);
        assert_eq!(h.items[0].end, t0 + 150);
        assert!(h.items[0].end - h.items[0].start >= MIN_SPAN_SEC);
    }
}
