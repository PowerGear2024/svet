#![cfg_attr(not(windows), allow(dead_code))]
//! База автозапуска. Первый осмотр становится известным, следующее новое — `is_new`.
//! Файл на диске — конверт SVETENC1 (`seal`), как и остальные данные сторожа.

use crate::seal::{self, Kind};
use crate::store::json_escape;
use std::path::Path;

#[derive(Clone, Debug, PartialEq)]
pub struct Item {
    pub source: String,
    pub name: String,
    pub command: String,
    pub is_new: bool,
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct Base {
    pub primed: bool,
    pub known: Vec<String>,
    pub fresh: Vec<String>,
}

pub fn item_key(it: &Item) -> String {
    format!("{}|{}|{}", it.source, it.name, it.command)
}

/// Первый вызов запоминает всё как базу. Дальше отсутствующие в базе — новые.
pub fn diff(base: &mut Base, found: &[Item]) -> (Vec<Item>, bool) {
    if !base.primed {
        // Пустой первый осмотр не становится базой: иначе сбой чтения
        // пометит всё следующее как «новое».
        if found.is_empty() {
            return (Vec::new(), false);
        }
        base.known.clear();
        base.fresh.clear();
        for it in found {
            let k = item_key(it);
            if !base.known.iter().any(|e| e == &k) {
                base.known.push(k);
            }
        }
        trim(&mut base.known);
        base.primed = true;
        let mut out = found.to_vec();
        for it in &mut out {
            it.is_new = false;
        }
        return (out, true);
    }
    let mut dirty = false;
    let mut out = Vec::with_capacity(found.len());
    for it in found {
        let k = item_key(it);
        let mut row = it.clone();
        if base.known.iter().any(|e| e == &k) {
            row.is_new = false;
        } else {
            row.is_new = true;
            if !base.fresh.iter().any(|e| e == &k) {
                base.fresh.push(k);
                dirty = true;
            }
        }
        out.push(row);
    }
    if dirty {
        trim(&mut base.fresh);
    }
    (out, dirty)
}

fn trim(list: &mut Vec<String>) {
    if list.len() > 400 {
        let n = list.len() - 400;
        list.drain(0..n);
    }
}

pub fn load(path: &Path) -> Base {
    match seal::read_store(path, Kind::Json) {
        seal::Read::Data { bytes, .. } => parse_base(&String::from_utf8_lossy(&bytes)),
        _ => Base::default(),
    }
}

pub fn save(path: &Path, base: &Base) -> bool {
    seal::write_store(path, render_base(base).as_bytes())
}

fn render_base(base: &Base) -> String {
    let known = join_strings(&base.known);
    let fresh = join_strings(&base.fresh);
    format!(
        "{{\"primed\":{},\"known\":[{known}],\"fresh\":[{fresh}]}}",
        if base.primed { "true" } else { "false" }
    )
}

fn join_strings(list: &[String]) -> String {
    list.iter()
        .map(|s| format!("\"{}\"", json_escape(s)))
        .collect::<Vec<_>>()
        .join(",")
}

fn parse_base(text: &str) -> Base {
    Base {
        primed: text.contains("\"primed\":true") || text.contains("\"primed\": true"),
        known: str_array(text, "known"),
        fresh: str_array(text, "fresh"),
    }
}

fn str_array(text: &str, key: &str) -> Vec<String> {
    let pat = format!("\"{key}\"");
    let Some(i) = text.find(&pat) else {
        return Vec::new();
    };
    let rest = &text[i + pat.len()..];
    let Some(b) = rest.find('[') else {
        return Vec::new();
    };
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
        let Some((s, n)) = parse_json_str(inner) else {
            break;
        };
        out.push(s);
        inner = &inner[n..];
    }
    out
}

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
                    b'n' => o.push('\n'),
                    _ => o.push(b[i] as char),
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

/// Первые `<Command>` и `<Arguments>` из XML задачи. Без внешнего XML-парсера.
pub fn xml_exec(xml: &str) -> (String, String) {
    (tag_text(xml, "Command"), tag_text(xml, "Arguments"))
}

pub fn tag_text(xml: &str, tag: &str) -> String {
    let open = format!("<{tag}");
    let close = format!("</{tag}>");
    let Some(i) = xml.find(&open) else {
        return String::new();
    };
    let rest = &xml[i + open.len()..];
    let Some(gt) = rest.find('>') else {
        return String::new();
    };
    if rest[..gt].ends_with('/') {
        return String::new();
    }
    let body = &rest[gt + 1..];
    let Some(end) = body.find(&close) else {
        return String::new();
    };
    let raw = body[..end].trim();
    if let Some(inner) = raw.strip_prefix("<![CDATA[") {
        return decode_xml(inner.strip_suffix("]]>").unwrap_or(inner).trim());
    }
    decode_xml(raw)
}

fn decode_xml(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    let b = s.as_bytes();
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'&' {
            if let Some(semi) = s[i..].find(';') {
                let ent = &s[i + 1..i + semi];
                let ch = match ent {
                    "amp" => "&",
                    "lt" => "<",
                    "gt" => ">",
                    "quot" => "\"",
                    "apos" => "'",
                    _ => "",
                };
                if !ch.is_empty() {
                    o.push_str(ch);
                    i += semi + 1;
                    continue;
                }
            }
        }
        let ch = s[i..].chars().next().unwrap_or('\u{fffd}');
        o.push(ch);
        i += ch.len_utf8();
    }
    o
}

pub fn to_json(items: &[Item]) -> (String, i32) {
    let mut n = 0i32;
    let mut body = String::from("[");
    for (i, it) in items.iter().enumerate() {
        if it.is_new {
            n += 1;
        }
        if i > 0 {
            body.push(',');
        }
        body.push_str(&format!(
            r#"{{"source":"{}","name":"{}","command":"{}","is_new":{}}}"#,
            json_escape(&clip(&it.source, 32)),
            json_escape(&clip(&it.name, 160)),
            json_escape(&clip(&it.command, 180)),
            if it.is_new { "true" } else { "false" },
        ));
    }
    body.push(']');
    (body, n)
}

fn clip(s: &str, n: usize) -> String {
    let mut t: String = s.chars().take(n).collect();
    if s.chars().count() > n {
        t.push('…');
    }
    t
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn item(source: &str, name: &str, command: &str) -> Item {
        Item {
            source: source.into(),
            name: name.into(),
            command: command.into(),
            is_new: false,
        }
    }

    #[test]
    fn baseline_then_new_stays_marked() {
        let mut b = Base::default();
        let first = vec![item("hkcu_run", "One", "C:\\One.exe")];
        let (rows, dirty) = diff(&mut b, &first);
        assert!(dirty && b.primed);
        assert!(!rows[0].is_new);
        let second = vec![
            item("hkcu_run", "One", "C:\\One.exe"),
            item("task", "Nightly", "C:\\Job.exe /q"),
        ];
        let (rows, dirty) = diff(&mut b, &second);
        assert!(dirty);
        assert!(!rows[0].is_new);
        assert!(rows[1].is_new);
        let (rows, dirty) = diff(&mut b, &second);
        assert!(!dirty, "повтор того же нового не должен переписывать файл");
        assert!(rows[1].is_new);
        let (js, n) = to_json(&rows);
        assert_eq!(n, 1);
        assert!(js.contains(r#""is_new":true"#));
        assert!(js.contains("Nightly"));
    }

    #[test]
    fn sealed_roundtrip() {
        let mut b = Base::default();
        let _ = diff(&mut b, &[item("folder", "A\"B", "C:\\A.exe")]);
        let dir = std::env::temp_dir().join(format!(
            "svetguard-start-{}",
            SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        let path = dir.join("guard_startup.json");
        assert!(save(&path, &b));
        let raw = std::fs::read(&path).unwrap();
        assert!(raw.starts_with(b"SVETENC1"));
        assert!(
            !raw.windows(12).any(|w| w == b"\"primed\":true"),
            "открытого JSON на диске нет"
        );
        let loaded = load(&path);
        assert!(loaded.primed);
        assert!(loaded.known.iter().any(|k| k.contains("A\"B")));
        let _ = std::fs::remove_dir_all(dir);
    }

    #[test]
    fn xml_command_and_cdata() {
        let xml = r#"<Exec><Command>C:\Program Files\Foo &amp; Bar\foo.exe</Command><Arguments>--go</Arguments></Exec>"#;
        let (cmd, args) = xml_exec(xml);
        assert_eq!(cmd, r"C:\Program Files\Foo & Bar\foo.exe");
        assert_eq!(args, "--go");
        let cdata = "<Command><![CDATA[C:\\X\\y.exe]]></Command>";
        assert_eq!(tag_text(cdata, "Command"), r"C:\X\y.exe");
        assert_eq!(tag_text("<Command />", "Command"), "");
        assert_eq!(tag_text("<Nothing>", "Command"), "");
    }
}
