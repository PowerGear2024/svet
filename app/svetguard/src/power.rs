#![cfg_attr(not(windows), allow(dead_code))]
//! Питание: разбор `SYSTEM_POWER_STATUS` и журнал переходов сеть ↔ батарея.
//! Сам вызов Win32 живёт в `platform`; здесь только числа, чтобы тесты шли везде.

use crate::store::json_escape;

#[derive(Clone, Debug, PartialEq)]
pub struct Power {
    pub ac: String,
    pub percent: i32,
    pub life_sec: i32,
    pub charging: bool,
    pub saver: bool,
    pub present: bool,
}

#[derive(Clone, Debug, PartialEq)]
pub struct Event {
    pub ts: i64,
    pub kind: String,
}

#[derive(Clone, Debug)]
pub struct Track {
    pub cur: Power,
    pub events: Vec<Event>,
    pub seen: bool,
}

impl Default for Track {
    fn default() -> Self {
        Self {
            cur: unknown(),
            events: Vec::new(),
            seen: false,
        }
    }
}

pub fn unknown() -> Power {
    Power {
        ac: "unknown".into(),
        percent: -1,
        life_sec: -1,
        charging: false,
        saver: false,
        present: false,
    }
}

/// `ac`: 0 батарея, 1 сеть, иначе неизвестно.
/// `flag`: бит 8 — зарядка, бит 128 — батареи нет.
/// `percent`: 0..100 либо 255, если Windows не знает.
/// `life`: секунды либо `0xFFFFFFFF`.
pub fn decode(ac: u8, flag: u8, percent: u8, sys: u8, life: u32) -> Power {
    let acs = match ac {
        0 => "battery",
        1 => "online",
        _ => "unknown",
    };
    let no_bat = flag & 128 != 0;
    let pct = if no_bat || percent > 100 {
        -1
    } else {
        percent as i32
    };
    let life_sec = if life == u32::MAX { -1 } else { life as i32 };
    let present = if no_bat {
        false
    } else if percent <= 100 {
        true
    } else {
        ac == 0
    };
    Power {
        ac: acs.into(),
        percent: pct,
        life_sec,
        charging: flag & 8 != 0,
        saver: sys & 1 != 0,
        present,
    }
}

/// Запоминает только смену «сеть» ↔ «батарея». Первый замер — база, без события.
pub fn observe(track: &mut Track, now: Power, ts: i64) {
    if track.seen {
        let from = track.cur.ac.as_str();
        let to = now.ac.as_str();
        if from != to && matches!(from, "online" | "battery") && matches!(to, "online" | "battery")
        {
            track.events.push(Event {
                ts,
                kind: to.to_string(),
            });
            if track.events.len() > 16 {
                let n = track.events.len() - 16;
                track.events.drain(0..n);
            }
        }
    }
    track.cur = now;
    track.seen = true;
}

pub fn to_json(track: &Track) -> (String, String) {
    let p = &track.cur;
    let power = format!(
        r#"{{"ac":"{}","percent":{},"life_sec":{},"charging":{},"saver":{},"present":{}}}"#,
        json_escape(&p.ac),
        p.percent,
        p.life_sec,
        bool_json(p.charging),
        bool_json(p.saver),
        bool_json(p.present),
    );
    let mut log = String::from("[");
    for (i, e) in track.events.iter().enumerate() {
        if i > 0 {
            log.push(',');
        }
        log.push_str(&format!(
            r#"{{"ts":{},"kind":"{}"}}"#,
            e.ts,
            json_escape(&e.kind)
        ));
    }
    log.push(']');
    (power, log)
}

fn bool_json(v: bool) -> &'static str {
    if v {
        "true"
    } else {
        "false"
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn desktop_and_laptop() {
        let desk = decode(1, 128, 255, 0, u32::MAX);
        assert_eq!(desk.ac, "online");
        assert_eq!(desk.percent, -1);
        assert_eq!(desk.life_sec, -1);
        assert!(!desk.present);
        assert!(!desk.charging);
        let lap = decode(0, 8 | 2, 40, 1, 3600);
        assert_eq!(lap.ac, "battery");
        assert_eq!(lap.percent, 40);
        assert_eq!(lap.life_sec, 3600);
        assert!(lap.charging);
        assert!(lap.saver);
        assert!(lap.present);
        let odd = decode(255, 255, 255, 0, u32::MAX);
        assert_eq!(odd.ac, "unknown");
        assert!(!odd.present);
    }

    #[test]
    fn transitions_skip_unknown_and_repeat() {
        let mut t = Track::default();
        observe(&mut t, decode(1, 1, 80, 0, u32::MAX), 10);
        assert!(t.events.is_empty(), "первый замер не событие");
        observe(&mut t, decode(1, 1, 70, 0, u32::MAX), 20);
        assert!(t.events.is_empty());
        observe(&mut t, decode(0, 2, 69, 0, 100), 30);
        assert_eq!(t.events.len(), 1);
        assert_eq!(t.events[0].kind, "battery");
        assert_eq!(t.events[0].ts, 30);
        observe(&mut t, decode(255, 255, 255, 0, u32::MAX), 40);
        assert_eq!(t.events.len(), 1, "unknown не считается переходом");
        observe(&mut t, decode(1, 8, 71, 0, u32::MAX), 50);
        assert_eq!(t.events.len(), 1, "из unknown обратно не пишем");
        let mut t = Track::default();
        observe(&mut t, decode(1, 1, 90, 0, u32::MAX), 1);
        observe(&mut t, decode(0, 2, 80, 0, 10), 2);
        observe(&mut t, decode(1, 8, 81, 0, u32::MAX), 3);
        assert_eq!(
            t.events.iter().map(|e| e.kind.as_str()).collect::<Vec<_>>(),
            vec!["battery", "online"]
        );
        let (p, log) = to_json(&t);
        assert!(p.contains(r#""ac":"online""#));
        assert!(p.contains(r#""present":true"#));
        assert!(log.contains(r#""kind":"battery""#));
        assert!(log.contains(r#""ts":2"#));
    }
}
