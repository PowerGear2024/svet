//! Разбор лент воздушных тревог.
//! ubilling.net.ua: states → {alertnow, changed}.
//! alerts.in.ua: массив alerts или карта states (строка / объект / bool).

use crate::jsonutil::{parse_json, Val};
use crate::region::{norm, region_of};

#[derive(Clone, Debug, PartialEq)]
pub struct Oblast {
    pub name: String,
    pub active: bool,
    pub changed: String,
}

#[derive(Clone, Debug)]
pub struct Hit {
    pub active: bool,
    pub changed: String,
    pub oblast: String,
}

fn push_pair(out: &mut Vec<Oblast>, name: String, active: bool, changed: String) {
    if let Some(e) = out.iter_mut().find(|e| norm(&e.name) == norm(&name)) {
        if active {
            e.active = true;
            if e.changed.is_empty() {
                e.changed = changed;
            }
        } else if e.changed.is_empty() {
            e.changed = changed;
        }
        return;
    }
    out.push(Oblast { name, active, changed });
}

fn status_active(s: &str) -> Option<bool> {
    match norm(s).as_str() {
        "active" | "a" | "alert" | "true" | "1" | "yes" => Some(true),
        "noalert" | "no_alert" | "no-alert" | "no alert" | "n" | "inactive" | "false" | "0" | "none" | "clear" => Some(false),
        _ => None,
    }
}

fn from_state_value(name: &str, v: &Val, out: &mut Vec<Oblast>) {
    match v {
        Val::Bool(b) => push_pair(out, name.into(), *b, String::new()),
        Val::Str(s) => {
            if let Some(a) = status_active(s) {
                push_pair(out, name.into(), a, String::new());
            }
        }
        Val::Obj(_) => {
            let active = v.get("alertnow").and_then(|x| x.as_bool())
                .or_else(|| v.get("active").and_then(|x| x.as_bool()))
                .or_else(|| v.get("status").and_then(|x| x.as_str()).and_then(status_active))
                .unwrap_or(false);
            let changed = v.get("changed").and_then(|x| x.as_str())
                .or_else(|| v.get("started_at").and_then(|x| x.as_str()))
                .unwrap_or("")
                .to_string();
            push_pair(out, name.into(), active, changed);
        }
        _ => {}
    }
}

fn from_alert_obj(v: &Val, out: &mut Vec<Oblast>) {
    let kind = v.get("alert_type").and_then(|x| x.as_str()).unwrap_or("air_raid");
    if !kind.is_empty() && kind != "air_raid" {
        return;
    }
    let finished = v.get("finished_at");
    let done = match finished {
        None | Some(Val::Null) => false,
        Some(Val::Str(s)) if s.is_empty() => false,
        Some(_) => true,
    };
    let name = v.get("location_oblast").and_then(|x| x.as_str())
        .or_else(|| v.get("location_title").and_then(|x| x.as_str()))
        .or_else(|| v.get("name").and_then(|x| x.as_str()))
        .or_else(|| v.get("oblast").and_then(|x| x.as_str()))
        .unwrap_or("");
    if name.is_empty() {
        return;
    }
    let changed = v.get("started_at").and_then(|x| x.as_str()).unwrap_or("").to_string();
    push_pair(out, name.into(), !done, changed);
}

pub fn parse_feed(body: &str) -> Result<Vec<Oblast>, String> {
    let v = parse_json(body).map_err(|_| "json".to_string())?;
    let mut out = Vec::new();
    if let Some(alerts) = v.get("alerts").and_then(|a| a.as_arr()) {
        for a in alerts {
            from_alert_obj(a, &mut out);
        }
        if !out.is_empty() {
            return Ok(out);
        }
    }
    if let Some(states) = v.get("states").and_then(|s| s.as_obj()) {
        for (name, st) in states {
            from_state_value(name, st, &mut out);
        }
        if !out.is_empty() {
            return Ok(out);
        }
    }
    if let Some(arr) = v.as_arr() {
        for a in arr {
            let name = a.get("name").and_then(|x| x.as_str())
                .or_else(|| a.get("location_title").and_then(|x| x.as_str()))
                .unwrap_or("");
            if !name.is_empty() {
                from_state_value(name, a, &mut out);
            } else {
                from_alert_obj(a, &mut out);
            }
        }
        if !out.is_empty() {
            return Ok(out);
        }
    }
    if let Some(obj) = v.as_obj() {
        let mut any = false;
        for (name, st) in obj {
            if matches!(st, Val::Str(_) | Val::Bool(_) | Val::Obj(_)) && region_of(name).is_some() {
                from_state_value(name, st, &mut out);
                any = true;
            }
        }
        if any {
            return Ok(out);
        }
    }
    Err("feed".into())
}

/// Состояние выбранного города. Киев активен, если активен город или область.
pub fn hit_region(feed: &[Oblast], city: &str) -> Option<Hit> {
    let region = region_of(city)?;
    let mut active = false;
    let mut changed = String::new();
    let mut found = false;
    for o in feed {
        let ok = region.names.iter().any(|n| norm(n) == norm(&o.name)) || norm(&o.name) == norm(region.id);
        if !ok {
            continue;
        }
        found = true;
        if o.active {
            active = true;
            if changed.is_empty() || (!o.changed.is_empty() && o.changed < changed) {
                changed = o.changed.clone();
            }
        }
    }
    if !found {
        return None;
    }
    Some(Hit { active, changed, oblast: region.names[0].to_string() })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ubilling_shape() {
        let body = r#"{"source":"x","cachedat":"2026-12-13 14:24:10","states":{
            "Закарпатська область":{"alertnow":false,"changed":"2026-12-13 14:24:10"},
            "Харківська область":{"alertnow":true,"changed":"2026-12-13 12:22:15"},
            "м. Київ":{"alertnow":false,"changed":"2026-12-13 14:24:10"},
            "Київська область":{"alertnow":true,"changed":"2026-12-13 13:01:00"}
        }}"#;
        let feed = parse_feed(body).unwrap();
        let uzh = hit_region(&feed, "uzh").unwrap();
        assert!(!uzh.active);
        let kh = hit_region(&feed, "kharkiv").unwrap();
        assert!(kh.active);
        assert_eq!(kh.changed, "2026-12-13 12:22:15");
        let ky = hit_region(&feed, "kyiv").unwrap();
        assert!(ky.active);
        assert_eq!(ky.oblast, "м. Київ");
    }

    #[test]
    fn alerts_in_ua_array_and_map() {
        let body = r#"{"alerts":[
            {"location_title":"Харківська область","location_oblast":"Харківська область","alert_type":"air_raid","started_at":"2026-12-13T10:00:00Z","finished_at":null},
            {"location_oblast":"Львівська область","alert_type":"air_raid","started_at":"2026-12-13T08:00:00Z","finished_at":"2026-12-13T09:00:00Z"}
        ]}"#;
        let feed = parse_feed(body).unwrap();
        assert!(hit_region(&feed, "kharkiv").unwrap().active);
        assert!(!hit_region(&feed, "lviv").unwrap().active);

        let map = r#"{"states":{"Сумська область":"active","Полтавська область":"no_alert"}}"#;
        let feed = parse_feed(map).unwrap();
        assert!(hit_region(&feed, "sumy").unwrap().active);
        assert!(!hit_region(&feed, "poltava").unwrap().active);
    }

    #[test]
    fn bad_json_errors() {
        assert!(parse_feed("[]").is_err() || parse_feed("not json").is_err());
        assert!(parse_feed("{").is_err());
    }
}
