//! Города «Света» → точные id воздушных тревог.
//!
//! Город под тревогой, если AIR / air_raid есть у любого из его id:
//! область, район города, громада города, сам город.
//! Чужой район той же области (Лозовая для Харькова) город не включает.
//! Сравнение id только целиком: «11» не совпадает с «110» и «1100».
//!
//! Id областей — официальная таблица alerts.in.ua / UkraineAlarm (State).
//! Id районов — та же нумерация, сверена с `alerts.in.ua/assets/maps/UA/names.json`
//! и с живой лентой `ubilling ?source=aiu&raw` (2026-12-13).
//! Громада и город указаны там, где лента отдаёт их отдельно:
//! Харьков 1293 — UkraineAlarm regionType State
//! «м. Харків та Харківська територіальна громада», в aiu это hromada
//! «Харківська територіальна громада»; город «м. Харків» — 6293 (5000+громада).
//! Днепр: громада 332, город 5332. Запорожье: громада 564, город 5564.
//! Районы Киева 13101–13110 — районы самого города, не Киевской области.

pub struct Region {
    pub id: &'static str,
    /// Подписи для короткой областной ленты (ubilling без raw). У Киева — город и область.
    pub names: &'static [&'static str],
    /// Точные location uid / regionId, которые относятся к этому городу.
    pub uids: &'static [&'static str],
    #[allow(dead_code)]
    pub eng: &'static [&'static str],
}

pub const REGIONS: &[Region] = &[
    // Ужгород: область 11, Ужгородський район 66. Отдельной громады в карте нет.
    Region { id: "uzh", names: &["Закарпатська область"], uids: &["11", "66"], eng: &["Zakarpatska oblast"] },
    // Киев: город 31, область 14 и десять городских районов (не районы области).
    Region {
        id: "kyiv",
        names: &["м. Київ", "Київська область"],
        uids: &["31", "14", "13101", "13102", "13103", "13104", "13105", "13106", "13107", "13108", "13109", "13110"],
        eng: &["Kyiv", "Kyivska oblast"],
    },
    // Харьков: область 22, Харківський район 124, громада 1293, город 6293.
    Region { id: "kharkiv", names: &["Харківська область"], uids: &["22", "124", "1293", "6293"], eng: &["Kharkivska oblast"] },
    // Львов: область 27, Львівський район 90.
    Region { id: "lviv", names: &["Львівська область"], uids: &["27", "90"], eng: &["Lvivska oblast"] },
    // Днепр: область 9, Дніпровський район 44, громада 332, город 5332.
    Region { id: "dnipro", names: &["Дніпропетровська область"], uids: &["9", "44", "332", "5332"], eng: &["Dnipropetrovska oblast"] },
    // Полтава: область 19, Полтавський район 109.
    Region { id: "poltava", names: &["Полтавська область"], uids: &["19", "109"], eng: &["Poltavska oblast"] },
    // Запорожье: область 12, Запорізький район 149, громада 564, город 5564.
    Region { id: "zaporizhzhia", names: &["Запорізька область"], uids: &["12", "149", "564", "5564"], eng: &["Zaporizka oblast"] },
    // Ивано-Франковск: область 13, Івано-Франківський район 68.
    Region { id: "ivano", names: &["Івано-Франківська область"], uids: &["13", "68"], eng: &["Ivano-Frankivska oblast"] },
    // Тернополь: область 21, Тернопільський район 119.
    Region { id: "ternopil", names: &["Тернопільська область"], uids: &["21", "119"], eng: &["Ternopilska oblast"] },
    // Чернигов: область 25, Чернігівський район 140.
    Region { id: "chernihiv", names: &["Чернігівська область"], uids: &["25", "140"], eng: &["Chernihivska oblast"] },
    // Хмельницкий: область 3, Хмельницький район 134.
    Region { id: "khmelnytskyi", names: &["Хмельницька область"], uids: &["3", "134"], eng: &["Khmelnytska oblast"] },
    // Черновцы: область 26, Чернівецький район 137.
    Region { id: "chernivtsi", names: &["Чернівецька область"], uids: &["26", "137"], eng: &["Chernivetska oblast"] },
    // Сумы: область 20, Сумський район 114.
    Region { id: "sumy", names: &["Сумська область"], uids: &["20", "114"], eng: &["Sumska oblast"] },
    // Ровно: область 5, Рівненський район 112.
    Region { id: "rivne", names: &["Рівненська область"], uids: &["5", "112"], eng: &["Rivnenska oblast"] },
    // Житомир: область 10, Житомирський район 59.
    Region { id: "zhytomyr", names: &["Житомирська область"], uids: &["10", "59"], eng: &["Zhytomyrska oblast"] },
    // Кропивницкий: область 15, Кропивницький район 81.
    Region { id: "krop", names: &["Кіровоградська область"], uids: &["15", "81"], eng: &["Kirovohradska oblast"] },
    // Черкассы: область 24, Черкаський район 152.
    Region { id: "cherkasy", names: &["Черкаська область"], uids: &["24", "152"], eng: &["Cherkaska oblast"] },
];

pub fn norm(s: &str) -> String {
    let mut out = String::new();
    let mut sp = false;
    for c in s.chars() {
        let c = match c {
            'І' | 'і' | 'Ї' | 'ї' | 'И' | 'и' | 'Ы' | 'ы' => 'и',
            'Є' | 'є' | 'Е' | 'е' | 'Э' | 'э' | 'Ё' | 'ё' => 'е',
            'Ґ' | 'ґ' | 'Г' | 'г' => 'г',
            'Ь' | 'ь' | 'Ъ' | 'ъ' | '\'' | '’' | 'ʼ' => continue,
            '.' | ',' => ' ',
            c => c.to_lowercase().next().unwrap_or(c),
        };
        if c.is_whitespace() {
            if !out.is_empty() {
                sp = true;
            }
            continue;
        }
        if sp {
            out.push(' ');
            sp = false;
        }
        out.push(c);
    }
    out
}

pub fn region_of(city: &str) -> Option<&'static Region> {
    let n = norm(city);
    if n.is_empty() {
        return None;
    }
    for r in REGIONS {
        if norm(r.id) == n {
            return Some(r);
        }
        for name in r.names {
            if norm(name) == n {
                return Some(r);
            }
        }
    }
    None
}

pub fn label_of(city: &str) -> String {
    region_of(city).map(|r| r.names[0].to_string()).unwrap_or_else(|| city.trim().to_string())
}

/// Точный uid без ведущих нулей. Пустая строка, префикс и «011» не подходят.
pub fn exact_uid(raw: &str) -> Option<&str> {
    let id = raw.trim();
    if id.is_empty() || id.len() > 6 || !id.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    if id.len() > 1 && id.starts_with('0') {
        return None;
    }
    Some(id)
}

/// Город «Света», которому принадлежит этот regionId / location_uid.
/// Имя и тип региона не смотрим: только полное совпадение id.
pub fn region_by_uid(region_id: &str) -> Option<&'static Region> {
    let id = exact_uid(region_id)?;
    REGIONS.iter().find(|r| r.uids.iter().any(|u| *u == id))
}

/// Подпись города для записи ленты. Совпадение только по точному id.
#[allow(dead_code)]
pub fn ua_canonical(region_id: &str, _region_name: &str, _region_eng: &str, _region_type: &str) -> Option<&'static str> {
    region_by_uid(region_id).map(|r| r.names[0])
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_svet_city_maps() {
        let ids = ["uzh", "kyiv", "kharkiv", "lviv", "dnipro", "poltava", "zaporizhzhia", "ivano", "ternopil", "chernihiv", "khmelnytskyi", "chernivtsi", "sumy", "rivne", "zhytomyr", "krop", "cherkasy"];
        assert_eq!(REGIONS.len(), ids.len());
        for id in ids {
            let r = region_of(id).unwrap_or_else(|| panic!("{id}"));
            assert!(!r.names.is_empty());
            assert!(!r.uids.is_empty());
            assert!(region_of(r.names[0]).unwrap().id == id);
        }
    }

    #[test]
    fn kyiv_is_city_and_oblast() {
        let r = region_of("kyiv").unwrap();
        assert_eq!(r.names, &["м. Київ", "Київська область"]);
        assert_eq!(region_of("Київська область").unwrap().id, "kyiv");
        assert_eq!(region_of("м. Київ").unwrap().id, "kyiv");
        assert!(r.uids.contains(&"31"));
        assert!(r.uids.contains(&"14"));
        assert_eq!(ua_canonical("31", "", "", "State"), Some("м. Київ"));
        assert_eq!(ua_canonical("14", "", "", "State"), Some("м. Київ"));
        assert_eq!(ua_canonical("13104", "Голосіївський район", "", "District"), Some("м. Київ"));
        assert!(ua_canonical("75", "Бучанський район", "", "District").is_none());
        assert!(ua_canonical("", "Київ", "", "").is_none());
        assert!(ua_canonical("", "", "Kyiv", "City").is_none());
    }

    #[test]
    fn ids_are_exact_and_not_prefixes() {
        let mut seen = std::collections::BTreeSet::new();
        for r in REGIONS {
            for uid in r.uids {
                assert!(seen.insert(*uid), "duplicate id {uid}");
                assert_eq!(exact_uid(uid), Some(*uid));
                assert_eq!(ua_canonical(uid, "не та підпис", "Wrong place", "District"), Some(r.names[0]));
                assert_eq!(ua_canonical(uid, "не та підпис", "Wrong place", ""), Some(r.names[0]));
            }
        }
        assert!(ua_canonical("110", "Закарпатська область", "Zakarpatska oblast", "District").is_none());
        assert!(ua_canonical("1100", "Закарпатська область", "", "State").is_none());
        assert!(ua_canonical("011", "Закарпатська область", "", "State").is_none());
        assert!(ua_canonical("11 ", "інша", "", "Community").is_some());
        assert_eq!(region_by_uid("11").unwrap().id, "uzh");
        assert!(region_by_uid("128").is_none(), "Лозова не Харьков");
        assert_eq!(region_by_uid("124").unwrap().id, "kharkiv");
        assert_eq!(region_by_uid("1293").unwrap().id, "kharkiv");
        assert_eq!(region_by_uid("6293").unwrap().id, "kharkiv");
        assert!(ua_canonical("99999", "Харківська область", "Kharkivska oblast", "District").is_none());
        assert!(ua_canonical("", "Харківська обл.", "", "State").is_none());
        assert!(ua_canonical("22", "Богодухівський район", "Bohodukhivskyi raion", "District").is_some());
    }
}
