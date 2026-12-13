//! Города «Света» → области в ленте воздушных тревог.
//! Киев — и «м. Київ», и «Київська область»: тревога, если активна любая из них.

pub struct Region {
    pub id: &'static str,
    pub names: &'static [&'static str],
    /// Официальные regionId UkraineAlarm / UID alerts.in.ua, в том же порядке, что `names`.
    /// У Киева сначала город (31), потом область (14) — это разные регионы.
    pub ua_ids: &'static [&'static str],
    pub eng: &'static [&'static str],
}

pub const REGIONS: &[Region] = &[
    Region { id: "uzh", names: &["Закарпатська область"], ua_ids: &["11"], eng: &["Zakarpatska oblast"] },
    Region { id: "kyiv", names: &["м. Київ", "Київська область"], ua_ids: &["31", "14"], eng: &["Kyiv", "Kyivska oblast"] },
    Region { id: "kharkiv", names: &["Харківська область"], ua_ids: &["22"], eng: &["Kharkivska oblast"] },
    Region { id: "lviv", names: &["Львівська область"], ua_ids: &["27"], eng: &["Lvivska oblast"] },
    Region { id: "dnipro", names: &["Дніпропетровська область"], ua_ids: &["9"], eng: &["Dnipropetrovska oblast"] },
    Region { id: "poltava", names: &["Полтавська область"], ua_ids: &["19"], eng: &["Poltavska oblast"] },
    Region { id: "zaporizhzhia", names: &["Запорізька область"], ua_ids: &["12"], eng: &["Zaporizka oblast"] },
    Region { id: "ivano", names: &["Івано-Франківська область"], ua_ids: &["13"], eng: &["Ivano-Frankivska oblast"] },
    Region { id: "ternopil", names: &["Тернопільська область"], ua_ids: &["21"], eng: &["Ternopilska oblast"] },
    Region { id: "chernihiv", names: &["Чернігівська область"], ua_ids: &["25"], eng: &["Chernihivska oblast"] },
    Region { id: "khmelnytskyi", names: &["Хмельницька область"], ua_ids: &["3"], eng: &["Khmelnytska oblast"] },
    Region { id: "chernivtsi", names: &["Чернівецька область"], ua_ids: &["26"], eng: &["Chernivetska oblast"] },
    Region { id: "sumy", names: &["Сумська область"], ua_ids: &["20"], eng: &["Sumska oblast"] },
    Region { id: "rivne", names: &["Рівненська область"], ua_ids: &["5"], eng: &["Rivnenska oblast"] },
    Region { id: "zhytomyr", names: &["Житомирська область"], ua_ids: &["10"], eng: &["Zhytomyrska oblast"] },
    Region { id: "krop", names: &["Кіровоградська область"], ua_ids: &["15"], eng: &["Kirovohradska oblast"] },
    Region { id: "cherkasy", names: &["Черкаська область"], ua_ids: &["24"], eng: &["Cherkaska oblast"] },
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

/// Каноническое имя области «Света» для записи UkraineAlarm.
/// `regionId` области (тип State/City или пустой) важнее подписи.
/// Район и громада с тем же номером область не включают: воздушной тревоги
/// на всю область в ленте нет, пока нет самой области.
pub fn ua_canonical(region_id: &str, region_name: &str, region_eng: &str, region_type: &str) -> Option<&'static str> {
    let id = region_id.trim();
    if !id.is_empty() && id_type_ok(region_type) {
        if let Some(name) = name_for_id(id) {
            return Some(name);
        }
    }
    label_name(region_name).or_else(|| label_name(region_eng))
}

fn name_for_id(id: &str) -> Option<&'static str> {
    for r in REGIONS {
        for (i, uid) in r.ua_ids.iter().enumerate() {
            if *uid == id {
                return r.names.get(i).copied();
            }
        }
    }
    None
}

fn id_type_ok(ty: &str) -> bool {
    let t = ty.trim().to_ascii_lowercase();
    if t.is_empty() {
        return true;
    }
    !matches!(
        t.as_str(),
        "district" | "community" | "hromada" | "raion" | "rayon" | "village" | "settlement" | "city_district"
    )
}

fn fold_ua(s: &str) -> String {
    norm(&s.replace('-', " ").replace('_', " "))
}

fn admin_stem(n: &str) -> &str {
    // `norm` уже выкинул «ь», поэтому «область» здесь «област».
    const SUFFIXES: &[&str] = &[" област", " oblast", " region", " city", " обл", " obl"];
    for suf in SUFFIXES {
        if let Some(rest) = n.strip_suffix(suf) {
            let rest = rest.trim_end();
            if !rest.is_empty() {
                return rest;
            }
        }
    }
    n
}

fn stem_is_safe(stem: &str) -> bool {
    stem.chars().count() >= 4 && !matches!(stem, "kyiv" | "киив" | "м киив" | "киев")
}

fn alias_name(n: &str) -> Option<&'static str> {
    const ALIAS: &[(&str, &str)] = &[
        ("kyiv", "м. Київ"),
        ("kyiv city", "м. Київ"),
        ("киив", "м. Київ"),
        ("м киив", "м. Київ"),
        ("kyiv oblast", "Київська область"),
        ("kyiv region", "Київська область"),
        ("kyivska", "Київська область"),
        ("kyivska oblast", "Київська область"),
        ("киивска", "Київська область"),
        ("zaporizhska oblast", "Запорізька область"),
        ("zaporizhzhia oblast", "Запорізька область"),
        ("zakarpattia oblast", "Закарпатська область"),
        ("kirovogradska oblast", "Кіровоградська область"),
        ("chernivtsi oblast", "Чернівецька область"),
        ("dnipropetrovsk oblast", "Дніпропетровська область"),
    ];
    ALIAS.iter().find(|(k, _)| *k == n).map(|(_, v)| *v)
}

fn label_name(raw: &str) -> Option<&'static str> {
    let n = fold_ua(raw);
    if n.is_empty() {
        return None;
    }
    if let Some(canon) = alias_name(&n) {
        return Some(canon);
    }
    for r in REGIONS {
        for name in r.names {
            if fold_ua(name) == n {
                return Some(*name);
            }
        }
        for (i, eng) in r.eng.iter().enumerate() {
            if fold_ua(eng) == n {
                return Some(r.names[i]);
            }
        }
    }
    let stem = admin_stem(&n);
    if !stem_is_safe(stem) {
        return None;
    }
    for r in REGIONS {
        for name in r.names {
            if admin_stem(&fold_ua(name)) == stem {
                return Some(*name);
            }
        }
        for (i, eng) in r.eng.iter().enumerate() {
            if admin_stem(&fold_ua(eng)) == stem {
                return Some(r.names[i]);
            }
        }
    }
    None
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
            assert!(region_of(r.names[0]).unwrap().id == id);
        }
    }

    #[test]
    fn kyiv_is_city_and_oblast() {
        let r = region_of("kyiv").unwrap();
        assert_eq!(r.names, &["м. Київ", "Київська область"]);
        assert_eq!(region_of("Київська область").unwrap().id, "kyiv");
        assert_eq!(region_of("м. Київ").unwrap().id, "kyiv");
        assert_eq!(r.ua_ids, &["31", "14"]);
        assert_eq!(ua_canonical("31", "", "", "State"), Some("м. Київ"));
        assert_eq!(ua_canonical("14", "", "", "State"), Some("Київська область"));
        assert_eq!(ua_canonical("", "Київ", "", ""), Some("м. Київ"));
        assert_eq!(ua_canonical("", "", "Kyiv Oblast", ""), Some("Київська область"));
        assert_eq!(ua_canonical("", "", "Kyiv", "City"), Some("м. Київ"));
    }

    #[test]
    fn ukrainealarm_ids_are_unique_and_aligned() {
        let mut seen = std::collections::BTreeSet::new();
        for r in REGIONS {
            assert_eq!(r.ua_ids.len(), r.names.len(), "{}", r.id);
            assert_eq!(r.eng.len(), r.names.len(), "{}", r.id);
            for (i, uid) in r.ua_ids.iter().enumerate() {
                assert!(seen.insert(*uid), "duplicate id {uid}");
                assert_eq!(ua_canonical(uid, "не та підпис", "Wrong oblast", "State"), Some(r.names[i]));
                assert_eq!(ua_canonical("99999", r.names[i], "", "District"), Some(r.names[i]));
                assert_eq!(ua_canonical("99999", "", r.eng[i], "Community"), Some(r.names[i]));
            }
        }
        assert!(ua_canonical("22", "Богодухівський район", "Bohodukhivskyi raion", "District").is_none());
        assert_eq!(ua_canonical("", "Харківська обл.", "", "State"), Some("Харківська область"));
        assert_eq!(ua_canonical("", "Закарпатська обл.", "", ""), Some("Закарпатська область"));
    }
}
