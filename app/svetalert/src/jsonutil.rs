//! Маленький разбор JSON без внешних пакетов: объекты, массивы, строки, числа, bool, null.

#[derive(Clone, Debug, PartialEq)]
pub enum Val {
    Null,
    Bool(bool),
    Num(f64),
    Str(String),
    Arr(Vec<Val>),
    Obj(Vec<(String, Val)>),
}

impl Val {
    pub fn get(&self, k: &str) -> Option<&Val> {
        match self {
            Val::Obj(o) => o.iter().find(|(n, _)| n == k).map(|(_, v)| v),
            _ => None,
        }
    }
    pub fn as_str(&self) -> Option<&str> {
        match self {
            Val::Str(s) => Some(s),
            _ => None,
        }
    }
    pub fn as_bool(&self) -> Option<bool> {
        match self {
            Val::Bool(b) => Some(*b),
            _ => None,
        }
    }
    pub fn as_arr(&self) -> Option<&[Val]> {
        match self {
            Val::Arr(a) => Some(a),
            _ => None,
        }
    }
    pub fn as_obj(&self) -> Option<&[(String, Val)]> {
        match self {
            Val::Obj(o) => Some(o),
            _ => None,
        }
    }
}

struct P<'a> {
    s: &'a [u8],
    i: usize,
}

impl<'a> P<'a> {
    fn skip(&mut self) {
        while self.i < self.s.len() && self.s[self.i].is_ascii_whitespace() {
            self.i += 1;
        }
    }
    fn peek(&mut self) -> Option<u8> {
        self.skip();
        self.s.get(self.i).copied()
    }
    fn eat(&mut self, c: u8) -> bool {
        if self.peek() == Some(c) {
            self.i += 1;
            true
        } else {
            false
        }
    }
    fn parse(&mut self) -> Option<Val> {
        match self.peek()? {
            b'n' => self.lit(b"null", Val::Null),
            b't' => self.lit(b"true", Val::Bool(true)),
            b'f' => self.lit(b"false", Val::Bool(false)),
            b'"' => self.string().map(Val::Str),
            b'[' => self.array(),
            b'{' => self.object(),
            b'-' | b'0'..=b'9' => self.number(),
            _ => None,
        }
    }
    fn lit(&mut self, s: &[u8], v: Val) -> Option<Val> {
        self.skip();
        if self.s[self.i..].starts_with(s) {
            self.i += s.len();
            Some(v)
        } else {
            None
        }
    }
    fn string(&mut self) -> Option<String> {
        if !self.eat(b'"') {
            return None;
        }
        let mut out = String::new();
        while self.i < self.s.len() {
            let c = self.s[self.i];
            self.i += 1;
            match c {
                b'"' => return Some(out),
                b'\\' => {
                    let e = *self.s.get(self.i)?;
                    self.i += 1;
                    match e {
                        b'"' => out.push('"'),
                        b'\\' => out.push('\\'),
                        b'/' => out.push('/'),
                        b'b' => out.push('\u{0008}'),
                        b'f' => out.push('\u{000c}'),
                        b'n' => out.push('\n'),
                        b'r' => out.push('\r'),
                        b't' => out.push('\t'),
                        b'u' => {
                            let hex = self.s.get(self.i..self.i + 4)?;
                            self.i += 4;
                            let u = u16::from_str_radix(std::str::from_utf8(hex).ok()?, 16).ok()?;
                            if (0xD800..=0xDBFF).contains(&u) {
                                if self.s.get(self.i..self.i + 2) != Some(br"\u") {
                                    return None;
                                }
                                self.i += 2;
                                let hex2 = self.s.get(self.i..self.i + 4)?;
                                self.i += 4;
                                let u2 = u16::from_str_radix(std::str::from_utf8(hex2).ok()?, 16).ok()?;
                                let cp = 0x10000 + (((u as u32) - 0xD800) << 10) + ((u2 as u32) - 0xDC00);
                                out.push(char::from_u32(cp)?);
                            } else {
                                out.push(char::from_u32(u as u32)?);
                            }
                        }
                        _ => return None,
                    }
                }
                c if c < 0x80 => out.push(c as char),
                _ => {
                    self.i -= 1;
                    let rest = std::str::from_utf8(&self.s[self.i..]).ok()?;
                    let ch = rest.chars().next()?;
                    out.push(ch);
                    self.i += ch.len_utf8();
                }
            }
        }
        None
    }
    fn number(&mut self) -> Option<Val> {
        self.skip();
        let start = self.i;
        if self.eat(b'-') {}
        while self.i < self.s.len() && self.s[self.i].is_ascii_digit() {
            self.i += 1;
        }
        if self.i < self.s.len() && self.s[self.i] == b'.' {
            self.i += 1;
            while self.i < self.s.len() && self.s[self.i].is_ascii_digit() {
                self.i += 1;
            }
        }
        if self.i < self.s.len() && (self.s[self.i] == b'e' || self.s[self.i] == b'E') {
            self.i += 1;
            if self.i < self.s.len() && (self.s[self.i] == b'+' || self.s[self.i] == b'-') {
                self.i += 1;
            }
            while self.i < self.s.len() && self.s[self.i].is_ascii_digit() {
                self.i += 1;
            }
        }
        let t = std::str::from_utf8(&self.s[start..self.i]).ok()?;
        Some(Val::Num(t.parse().ok()?))
    }
    fn array(&mut self) -> Option<Val> {
        if !self.eat(b'[') {
            return None;
        }
        let mut a = Vec::new();
        if self.eat(b']') {
            return Some(Val::Arr(a));
        }
        loop {
            a.push(self.parse()?);
            if self.eat(b']') {
                return Some(Val::Arr(a));
            }
            if !self.eat(b',') {
                return None;
            }
        }
    }
    fn object(&mut self) -> Option<Val> {
        if !self.eat(b'{') {
            return None;
        }
        let mut o = Vec::new();
        if self.eat(b'}') {
            return Some(Val::Obj(o));
        }
        loop {
            let k = self.string()?;
            if !self.eat(b':') {
                return None;
            }
            o.push((k, self.parse()?));
            if self.eat(b'}') {
                return Some(Val::Obj(o));
            }
            if !self.eat(b',') {
                return None;
            }
        }
    }
}

pub fn parse_json(s: &str) -> Result<Val, String> {
    let mut p = P { s: s.as_bytes(), i: 0 };
    match p.parse() {
        Some(v) => Ok(v),
        None => Err("json".into()),
    }
}

/// Весь текст — один JSON. Пустое тело, обрезки и хвост после значения — ошибка.
pub fn parse_json_exact(s: &str) -> Result<Val, String> {
    let s = s.trim();
    if s.is_empty() {
        return Err("json".into());
    }
    let mut p = P { s: s.as_bytes(), i: 0 };
    let v = p.parse().ok_or_else(|| "json".to_string())?;
    p.skip();
    if p.i != p.s.len() {
        return Err("json".into());
    }
    Ok(v)
}

/// json_escape — строка внутри JSON-кавычек.
pub fn json_escape(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '"' => o.push_str("\\\""),
            '\\' => o.push_str("\\\\"),
            '\n' => o.push_str("\\n"),
            '\r' => o.push_str("\\r"),
            '\t' => o.push_str("\\t"),
            c if c < ' ' => o.push_str(&format!("\\u{:04x}", c as u32)),
            c => o.push(c),
        }
    }
    o
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn unicode_and_bool() {
        let v = parse_json(r#"{"states":{"\u041a\u0438\u0457\u0432":{"alertnow":true,"changed":"2026-12-13 12:00:00"}}}"#).unwrap();
        let st = v.get("states").unwrap().get("Київ").unwrap();
        assert_eq!(st.get("alertnow").and_then(|x| x.as_bool()), Some(true));
        assert_eq!(st.get("changed").and_then(|x| x.as_str()), Some("2026-12-13 12:00:00"));
        let raw = parse_json(r#"{"states":{"Харківська область":{"alertnow":false}}}"#).unwrap();
        assert!(raw.get("states").unwrap().get("Харківська область").is_some());
    }
}
