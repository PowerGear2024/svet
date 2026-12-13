//! Города «Света» → области в ленте воздушных тревог.
//! Киев — и «м. Київ», и «Київська область»: тревога, если активна любая из них.

pub struct Region {
    pub id: &'static str,
    pub names: &'static [&'static str],
}

pub const REGIONS: &[Region] = &[
    Region { id: "uzh", names: &["Закарпатська область"] },
    Region { id: "kyiv", names: &["м. Київ", "Київська область"] },
    Region { id: "kharkiv", names: &["Харківська область"] },
    Region { id: "lviv", names: &["Львівська область"] },
    Region { id: "dnipro", names: &["Дніпропетровська область"] },
    Region { id: "poltava", names: &["Полтавська область"] },
    Region { id: "zaporizhzhia", names: &["Запорізька область"] },
    Region { id: "ivano", names: &["Івано-Франківська область"] },
    Region { id: "ternopil", names: &["Тернопільська область"] },
    Region { id: "chernihiv", names: &["Чернігівська область"] },
    Region { id: "khmelnytskyi", names: &["Хмельницька область"] },
    Region { id: "chernivtsi", names: &["Чернівецька область"] },
    Region { id: "sumy", names: &["Сумська область"] },
    Region { id: "rivne", names: &["Рівненська область"] },
    Region { id: "zhytomyr", names: &["Житомирська область"] },
    Region { id: "krop", names: &["Кіровоградська область"] },
    Region { id: "cherkasy", names: &["Черкаська область"] },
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
    }
}
