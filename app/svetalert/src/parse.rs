//! Разбор лент воздушных тревог.
//! ubilling.net.ua: states → {alertnow, changed}.
//! alerts.in.ua: массив alerts или карта states (строка / объект / bool).
//! UkraineAlarm v3: массив регионов только с активными тревогами. Нет записи — active: false.
//! В область попадает лишь activeAlerts.type == AIR.

use crate::jsonutil::{parse_json, parse_json_exact, Val};
use crate::region::{exact_uid, norm, region_by_uid, region_of};

#[derive(Clone, Debug, PartialEq)]
pub struct Oblast {
    pub name: String,
    pub active: bool,
    pub changed: String,
    /// Точные uid, из-за которых запись активна (для журнала и отладочной строки).
    pub uids: Vec<String>,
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
    out.push(Oblast { name, active, changed, uids: Vec::new() });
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
            // Короткая лента ubilling: только alertnow. Поле changed там обновляется
            // на каждом опросе и не является временем начала тревоги.
            if let Some(active) = v.get("alertnow").and_then(|x| x.as_bool()) {
                push_pair(out, name.into(), active, String::new());
                return;
            }
            let active = v.get("active").and_then(|x| x.as_bool())
                .or_else(|| v.get("status").and_then(|x| x.as_str()).and_then(status_active))
                .unwrap_or(false);
            let changed = v.get("started_at").and_then(|x| x.as_str()).unwrap_or("").to_string();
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

fn json_str<'a>(v: &'a Val, k: &str) -> &'a str {
    v.get(k).and_then(|x| x.as_str()).unwrap_or("")
}

fn json_id(v: &Val) -> String {
    match v.get("regionId") {
        Some(Val::Str(s)) => s.trim().to_string(),
        Some(Val::Num(n)) if n.is_finite() && *n >= 0.0 && *n < 1_000_000.0 && n.fract() == 0.0 => {
            format!("{}", *n as u64)
        }
        _ => String::new(),
    }
}

fn blank_oblasts() -> Vec<Oblast> {
    crate::region::REGIONS
        .iter()
        .map(|r| Oblast { name: r.names[0].to_string(), active: false, changed: String::new(), uids: Vec::new() })
        .collect()
}

fn mark_uid(out: &mut [Oblast], uid: &str, changed: &str) {
    let Some(region) = region_by_uid(uid) else { return };
    let Some(e) = out.iter_mut().find(|e| norm(&e.name) == norm(region.names[0])) else { return };
    e.active = true;
    if !e.uids.iter().any(|u| u == uid) {
        e.uids.push(uid.to_string());
    }
    if e.changed.is_empty() || (!changed.is_empty() && changed < e.changed.as_str()) {
        e.changed = changed.to_string();
    }
}

/// Самая ранняя метка AIR. Нет ни одного AIR — None (INFO/ARTILLERY/CUSTOM не считаются).
fn air_changed(region: &Val) -> Option<String> {
    let alerts = region.get("activeAlerts").and_then(|a| a.as_arr())?;
    let mut found = false;
    let mut best = String::new();
    for a in alerts {
        let ty = json_str(a, "type").trim();
        if !ty.eq_ignore_ascii_case("AIR") {
            continue;
        }
        found = true;
        let stamp = {
            let s = json_str(a, "lastUpdate").trim();
            if s.is_empty() { json_str(region, "lastUpdate").trim().to_string() } else { s.to_string() }
        };
        if best.is_empty() || (!stamp.is_empty() && stamp < best) {
            best = stamp;
        }
    }
    if found { Some(best) } else { None }
}

/// `/api/v3/alerts`: только регионы с активными тревогами. Пустое тело, не-JSON,
/// текст 429 и обрезанный JSON — ошибка, а не «тревог нет».
/// Город активен, если AIR есть у его области, района, громады или города.
/// Совпадение id только целиком; имя и regionType не включают чужой район.
pub fn parse_ukrainealarm(body: &str) -> Result<Vec<Oblast>, String> {
    let v = parse_json_exact(body).map_err(|_| "json".to_string())?;
    let arr = v.as_arr().ok_or_else(|| "feed".to_string())?;
    let mut out = blank_oblasts();
    for item in arr {
        let Some(changed) = air_changed(item) else { continue };
        let id_owned = json_id(item);
        let Some(id) = exact_uid(&id_owned) else { continue };
        mark_uid(&mut out, id, &changed);
    }
    Ok(out)
}

fn alert_finished(v: &Val) -> bool {
    match v.get("finished_at") {
        None | Some(Val::Null) => false,
        Some(Val::Str(s)) if s.is_empty() => false,
        Some(_) => true,
    }
}

fn aiu_alerts(v: &Val) -> Option<&[Val]> {
    v.get("raw")
        .and_then(|r| r.get("alerts"))
        .and_then(|a| a.as_arr())
        .or_else(|| v.get("alerts").and_then(|a| a.as_arr()))
}

/// Сырая лента alerts.in.ua через ubilling `?source=aiu&raw`.
/// Считается только `alert_type == air_raid`. Артиллерия и уличные бои,
/// в том числе тянущиеся с 2024 года, город не включают.
pub fn parse_aiu_raw(body: &str) -> Result<Vec<Oblast>, String> {
    let v = parse_json_exact(body).map_err(|_| "json".to_string())?;
    let alerts = aiu_alerts(&v).ok_or_else(|| "feed".to_string())?;
    let mut out = blank_oblasts();
    for a in alerts {
        let kind = json_str(a, "alert_type");
        if !kind.eq_ignore_ascii_case("air_raid") {
            continue;
        }
        if alert_finished(a) {
            continue;
        }
        let Some(id) = exact_uid(json_str(a, "location_uid")) else { continue };
        let changed = json_str(a, "started_at").to_string();
        mark_uid(&mut out, id, &changed);
    }
    Ok(out)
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
        assert!(kh.changed.is_empty(), "changed ubilling не время начала");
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

    fn entry<'a>(feed: &'a [Oblast], name: &str) -> &'a Oblast {
        feed.iter().find(|o| o.name == name).unwrap_or_else(|| panic!("нет {name}"))
    }

    #[test]
    fn ukrainealarm_air_changed_and_absent_inactive() {
        let body = r#"[{"regionId":"22","regionType":"State","regionName":"Харківська область","regionEngName":"Kharkivska oblast","lastUpdate":"2026-12-13T17:00:00Z","activeAlerts":[{"regionId":"22","regionType":"State","type":"AIR","lastUpdate":"2026-12-13T16:45:00Z"}]}]"#;
        let feed = parse_ukrainealarm(body).unwrap();
        assert_eq!(feed.len(), crate::region::REGIONS.len());
        let kh = entry(&feed, "Харківська область");
        assert!(kh.active);
        assert_eq!(kh.changed, "2026-12-13T16:45:00Z");
        assert!(!entry(&feed, "Закарпатська область").active);
        assert!(entry(&feed, "Закарпатська область").changed.is_empty());
        assert!(!entry(&feed, "м. Київ").active);
        let hit = hit_region(&feed, "kharkiv").unwrap();
        assert!(hit.active);
        assert_eq!(hit.changed, "2026-12-13T16:45:00Z");
        assert!(!hit_region(&feed, "uzh").unwrap().active);
    }

    #[test]
    fn ukrainealarm_ignores_non_air_and_districts() {
        let body = r#"[
            {"regionId":"22","regionType":"State","regionName":"Харківська область","regionEngName":"Kharkivska oblast","lastUpdate":"2026-12-13T17:00:00Z","activeAlerts":[{"type":"ARTILLERY","lastUpdate":"2026-12-13T16:45:00Z"},{"type":"INFO","lastUpdate":"2026-12-13T16:00:00Z"},{"type":"CUSTOM","lastUpdate":"2026-12-13T15:00:00Z"}]},
            {"regionId":"126","regionType":"District","regionName":"Богодухівський район","regionEngName":"Bohodukhivskyi raion","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T12:00:00Z"}]},
            {"regionId":"27","regionType":"State","regionName":"Львівська область","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T04:00:00Z"},{"type":"ARTILLERY","lastUpdate":"2026-12-13T01:00:00Z"}]}
        ]"#;
        let feed = parse_ukrainealarm(body).unwrap();
        let kh = entry(&feed, "Харківська область");
        assert!(!kh.active);
        assert!(kh.changed.is_empty());
        let lv = entry(&feed, "Львівська область");
        assert!(lv.active);
        assert_eq!(lv.changed, "2026-12-13T04:00:00Z");
    }

    #[test]
    fn ukrainealarm_kyiv_city_oblast_and_districts() {
        let city_only = r#"[{"regionId":"31","regionType":"State","regionName":"м. Київ","regionEngName":"Kyiv","lastUpdate":"2026-12-13T18:00:00Z","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T17:30:00Z"}]}]"#;
        let feed = parse_ukrainealarm(city_only).unwrap();
        assert!(entry(&feed, "м. Київ").active);
        assert_eq!(entry(&feed, "м. Київ").changed, "2026-12-13T17:30:00Z");
        assert_eq!(entry(&feed, "м. Київ").uids, vec!["31".to_string()]);
        let hit = hit_region(&feed, "kyiv").unwrap();
        assert!(hit.active);
        assert_eq!(hit.changed, "2026-12-13T17:30:00Z");
        assert_eq!(hit.oblast, "м. Київ");
        assert!(!hit_region(&feed, "kharkiv").unwrap().active);

        let oblast_only = r#"[{"regionId":14,"regionType":"State","regionName":"Київська область","regionEngName":"Kyivska oblast","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T09:00:00Z"},{"type":"AIR","lastUpdate":"2026-12-13T08:15:00Z"}]}]"#;
        let feed = parse_ukrainealarm(oblast_only).unwrap();
        assert!(entry(&feed, "м. Київ").active);
        assert_eq!(entry(&feed, "м. Київ").changed, "2026-12-13T08:15:00Z");

        let district = r#"[{"regionId":"13104","regionType":"District","regionName":"Голосіївський район","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T12:00:00Z"}]}]"#;
        assert!(hit_region(&parse_ukrainealarm(district).unwrap(), "kyiv").unwrap().active);
        let bucha = r#"[{"regionId":"75","regionType":"District","regionName":"Бучанський район","regionEngName":"Buchanskyi raion","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T12:00:00Z"}]}]"#;
        assert!(!hit_region(&parse_ukrainealarm(bucha).unwrap(), "kyiv").unwrap().active);

        let split = r#"[
            {"regionId":"31","regionType":"City","regionName":"Київ","regionEngName":"Kyiv","activeAlerts":[{"type":"ARTILLERY","lastUpdate":"2026-12-13T10:00:00Z"}]},
            {"regionId":"14","regionType":"State","regionName":"Київська область","regionEngName":"Kyivska oblast","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T09:30:00Z"}]}
        ]"#;
        let feed = parse_ukrainealarm(split).unwrap();
        assert!(entry(&feed, "м. Київ").active);
        assert_eq!(hit_region(&feed, "kyiv").unwrap().changed, "2026-12-13T09:30:00Z");
    }

    #[test]
    fn ukrainealarm_exact_ids_not_names_or_prefixes() {
        let by_name = r#"[{"regionId":"1","regionType":"Community","regionName":"","regionEngName":"Kharkivska oblast","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T16:45:00Z"}]}]"#;
        let feed = parse_ukrainealarm(by_name).unwrap();
        assert!(!entry(&feed, "Харківська область").active);
        assert!(!entry(&feed, "Закарпатська область").active);

        let prefixed = r#"[
            {"regionId":"110","regionType":"District","regionName":"Закарпатська область","regionEngName":"Zakarpatska oblast","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T01:00:00Z"}]},
            {"regionId":"1100","regionType":"","regionName":"Закарпатська область","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T01:00:00Z"}]},
            {"regionId":"011","regionType":"State","regionName":"Закарпатська область","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T01:00:00Z"}]}
        ]"#;
        assert!(!hit_region(&parse_ukrainealarm(prefixed).unwrap(), "uzh").unwrap().active);

        let quiet = parse_ukrainealarm("[]").unwrap();
        assert!(quiet.iter().all(|o| !o.active && o.changed.is_empty()));
        assert!(parse_ukrainealarm("").is_err());
        assert!(parse_ukrainealarm("   ").is_err());
        assert!(parse_ukrainealarm("{").is_err());
        assert!(parse_ukrainealarm(r#"{"states":{}}"#).is_err());
        assert!(parse_ukrainealarm("The number of requests in 1 minute has been exceeded. Please try again later.").is_err());
        assert!(parse_ukrainealarm(r#"[{"regionId":"22","activeAlerts":[{"type":"AIR"}]"#).is_err());
        assert!(parse_ukrainealarm("[] trailing").is_err());

        for r in crate::region::REGIONS {
            for uid in r.uids {
                let body = format!(
                    r#"[{{"regionId":"{uid}","regionType":"District","regionName":"чужа назва","regionEngName":"Wrong","lastUpdate":"2026-12-13T12:00:00Z","activeAlerts":[{{"type":"AIR","lastUpdate":"2026-12-13T11:00:00Z"}}]}}]"#
                );
                let feed = parse_ukrainealarm(&body).unwrap();
                for o in &feed {
                    let expect = o.name == r.names[0];
                    assert_eq!(o.active, expect, "{} id {uid} entry {}", r.id, o.name);
                    if expect {
                        assert_eq!(o.changed, "2026-12-13T11:00:00Z");
                        assert_eq!(o.uids, vec![(*uid).to_string()]);
                    }
                }
                assert!(hit_region(&feed, r.id).unwrap().active, "{}", r.id);
            }
        }
    }

    #[test]
    fn kharkiv_city_level_not_other_raions() {
        let raion = r#"[{"regionId":"124","regionType":"District","regionName":"Харківський район","regionEngName":"Kharkivskyi raion","lastUpdate":"2026-12-13T18:40:57Z","activeAlerts":[{"regionId":"124","regionType":"District","type":"AIR","lastUpdate":"2026-12-13T18:40:57Z"}]}]"#;
        let feed = parse_ukrainealarm(raion).unwrap();
        assert!(hit_region(&feed, "kharkiv").unwrap().active);
        assert_eq!(entry(&feed, "Харківська область").changed, "2026-12-13T18:40:57Z");
        assert!(!hit_region(&feed, "uzh").unwrap().active);

        let hromada = r#"[{"regionId":"1293","regionType":"State","regionName":"м. Харків та Харківська територіальна громада","regionEngName":"Kharkiv","lastUpdate":"2026-12-13T18:41:37Z","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T18:41:37Z"}]}]"#;
        let feed = parse_ukrainealarm(hromada).unwrap();
        assert!(hit_region(&feed, "kharkiv").unwrap().active);
        assert_eq!(entry(&feed, "Харківська область").uids, vec!["1293".to_string()]);
        assert!(!entry(&feed, "м. Київ").active);

        let lozova = r#"[{"regionId":"128","regionType":"District","regionName":"Лозівський район","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T17:30:00Z"}]},{"regionId":"127","regionType":"District","regionName":"Берестинський район","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T17:40:00Z"}]},{"regionId":"125","regionType":"District","regionName":"Ізюмський район","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T17:50:00Z"}]}]"#;
        let feed = parse_ukrainealarm(lozova).unwrap();
        assert!(!hit_region(&feed, "kharkiv").unwrap().active);
        assert!(entry(&feed, "Харківська область").uids.is_empty());

        let city = r#"[{"regionId":6293,"regionType":"City","regionName":"м. Харків","activeAlerts":[{"type":"AIR","lastUpdate":"2026-12-13T18:41:37Z"}]}]"#;
        assert!(hit_region(&parse_ukrainealarm(city).unwrap(), "kharkiv").unwrap().active);

        let no_oblast_row = r#"[{"regionId":"22","regionType":"State","regionName":"Харківська область","activeAlerts":[{"type":"ARTILLERY","lastUpdate":"2024-01-01T00:00:00Z"}]}]"#;
        assert!(!hit_region(&parse_ukrainealarm(no_oblast_row).unwrap(), "kharkiv").unwrap().active);
    }

    #[test]
    fn aiu_raw_matches_same_city_ids_and_ignores_other_kinds() {
        let kharkiv_raion = r#"{"source":"aiu","cachedat":"2026-12-13 20:42:00","raw":{"alerts":[
            {"location_title":"Харківський район","location_type":"raion","alert_type":"air_raid","location_uid":"124","location_oblast":"Харківська область","started_at":"2026-12-13T18:40:57Z","finished_at":null},
            {"location_title":"Вовчанська територіальна громада","location_type":"hromada","alert_type":"artillery_shelling","location_uid":"1313","started_at":"2024-06-01T00:00:00Z","finished_at":null},
            {"location_title":"Луганська область","location_type":"oblast","alert_type":"urban_fights","location_uid":"16","started_at":"2022-04-04T16:45:39.000Z","finished_at":null}
        ]}}"#;
        let feed = parse_aiu_raw(kharkiv_raion).unwrap();
        assert!(hit_region(&feed, "kharkiv").unwrap().active);
        assert_eq!(entry(&feed, "Харківська область").uids, vec!["124".to_string()]);
        assert!(!hit_region(&feed, "uzh").unwrap().active);

        let hromada = r#"{"alerts":[{"location_title":"Харківська територіальна громада","location_type":"hromada","alert_type":"air_raid","location_uid":"1293","started_at":"2026-12-13T18:41:37Z","finished_at":null},{"location_title":"м. Харків","location_type":"city","alert_type":"air_raid","location_uid":"6293","started_at":"2026-12-13T18:41:37Z","finished_at":null}]}"#;
        let feed = parse_aiu_raw(hromada).unwrap();
        assert!(hit_region(&feed, "kharkiv").unwrap().active);
        let mut ids = entry(&feed, "Харківська область").uids.clone();
        ids.sort();
        assert_eq!(ids, vec!["1293".to_string(), "6293".to_string()]);

        let lozova = r#"{"raw":{"alerts":[
            {"location_title":"Лозівський район","location_type":"raion","alert_type":"air_raid","location_uid":"128","started_at":"2026-12-13T17:30:00Z","finished_at":null},
            {"location_title":"Берестинський район","location_type":"raion","alert_type":"air_raid","location_uid":"127","started_at":"2026-12-13T17:40:00Z","finished_at":null},
            {"location_title":"Ізюмський район","location_type":"raion","alert_type":"air_raid","location_uid":"125","started_at":"2026-12-13T17:50:00Z","finished_at":null},
            {"location_title":"Харківська територіальна громада","location_type":"hromada","alert_type":"artillery_shelling","location_uid":"1293","started_at":"2024-02-01T00:00:00Z","finished_at":null},
            {"location_title":"м. Харків","location_type":"city","alert_type":"urban_fights","location_uid":"6293","started_at":"2024-03-01T00:00:00Z","finished_at":null}
        ]}}"#;
        assert!(!hit_region(&parse_aiu_raw(lozova).unwrap(), "kharkiv").unwrap().active);

        let done = r#"{"alerts":[{"location_uid":"124","location_type":"raion","alert_type":"air_raid","started_at":"2026-12-13T18:00:00Z","finished_at":"2026-12-13T19:00:00Z"}]}"#;
        assert!(!hit_region(&parse_aiu_raw(done).unwrap(), "kharkiv").unwrap().active);

        assert!(parse_aiu_raw("").is_err());
        assert!(parse_aiu_raw("The number of requests in 1 minute has been exceeded").is_err());
        assert!(parse_aiu_raw("{\"raw\":{\"alerts\":[").is_err());
    }

    #[test]
    fn ubilling_short_reads_only_alertnow() {
        let body = r#"{"states":{
            "Харківська область":{"alertnow":false,"changed":"2026-12-13 20:42:00"},
            "Закарпатська область":{"alertnow":true,"changed":"2026-12-13 20:42:00","active":false}
        }}"#;
        let feed = parse_feed(body).unwrap();
        let kh = hit_region(&feed, "kharkiv").unwrap();
        assert!(!kh.active);
        assert!(kh.changed.is_empty());
        let uzh = hit_region(&feed, "uzh").unwrap();
        assert!(uzh.active);
        assert!(uzh.changed.is_empty(), "changed короткой ленты не время начала");
    }
}
