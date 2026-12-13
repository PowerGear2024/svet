//! Конверт SVETENC1 для файлов на диске.
//! Windows: CryptProtectData / CryptUnprotectData, CRYPTPROTECT_UI_FORBIDDEN (0x01),
//! энтропия `SvetUzhgorod-DPAPI-v1` — тот же формат, что у Свет.exe и соседних DLL.
//! Другие ОС: проверяемый блоб, чтобы `cargo test` гонял конверт, отказ от подмены
//! и перенос старого текста. Заголовок везде один: 8 байт `SVETENC1`.

use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};

pub const MAGIC: &[u8] = b"SVETENC1";
const ENTROPY: &[u8] = b"SvetUzhgorod-DPAPI-v1";

#[derive(Clone, Copy)]
#[allow(dead_code)]
pub enum Kind {
    Json,
    Tsv,
    #[allow(dead_code)]
    Text,
}

#[derive(Debug)]
pub enum Read {
    Missing,
    Tampered,
    Data { bytes: Vec<u8>, #[allow(dead_code)] legacy: bool },
}

pub fn seal(plain: &[u8]) -> Result<Vec<u8>, ()> {
    let blob = protect(plain)?;
    let mut out = Vec::with_capacity(MAGIC.len() + blob.len());
    out.extend_from_slice(MAGIC);
    out.extend_from_slice(&blob);
    Ok(out)
}

pub fn open_sealed(data: &[u8]) -> Result<Vec<u8>, ()> {
    if data.len() < MAGIC.len() || &data[..MAGIC.len()] != MAGIC {
        return Err(());
    }
    unprotect(&data[MAGIC.len()..])
}

/// Читает файл. Старый открытый текст помечает legacy и сразу переписывает
/// в конверте. Повреждённый конверт — Tampered, файл на диске не трогаем.
pub fn read_store(path: &Path, kind: Kind) -> Read {
    let data = match fs::read(path) {
        Ok(d) => d,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Read::Missing,
        Err(_) => return Read::Tampered,
    };
    if data.starts_with(MAGIC) {
        return match open_sealed(&data) {
            Ok(bytes) => Read::Data { bytes, legacy: false },
            Err(()) => Read::Tampered,
        };
    }
    if !legacy_plain(&data, kind) {
        return Read::Tampered;
    }
    let _ = write_store(path, &data);
    Read::Data { bytes: data, legacy: true }
}

pub fn write_store(path: &Path, plain: &[u8]) -> bool {
    let Ok(data) = seal(plain) else { return false };
    if let Some(dir) = path.parent() {
        if !dir.as_os_str().is_empty() && fs::create_dir_all(dir).is_err() {
            return false;
        }
    }
    let tmp = tmp_path(path);
    let write = (|| {
        let mut f = fs::File::create(&tmp)?;
        f.write_all(&data)?;
        f.sync_all()?;
        Ok::<(), std::io::Error>(())
    })();
    if write.is_err() {
        let _ = fs::remove_file(&tmp);
        return false;
    }
    replace_file(&tmp, path)
}

fn tmp_path(path: &Path) -> PathBuf {
    let mut name = path.as_os_str().to_os_string();
    name.push(".tmp");
    PathBuf::from(name)
}

fn replace_file(tmp: &Path, dst: &Path) -> bool {
    #[cfg(windows)]
    if move_replace(tmp, dst) {
        return true;
    }
    if fs::rename(tmp, dst).is_ok() {
        return true;
    }
    let _ = fs::remove_file(dst);
    if fs::rename(tmp, dst).is_ok() {
        return true;
    }
    let _ = fs::remove_file(tmp);
    false
}

#[cfg(windows)]
fn move_replace(from: &Path, to: &Path) -> bool {
    use std::os::windows::ffi::OsStrExt;
    #[link(name = "kernel32")]
    extern "system" {
        fn MoveFileExW(from: *const u16, to: *const u16, flags: u32) -> i32;
    }
    fn wide(p: &Path) -> Vec<u16> {
        p.as_os_str().encode_wide().chain(std::iter::once(0)).collect()
    }
    let a = wide(from);
    let b = wide(to);
    const REPLACE: u32 = 0x1;
    const WRITE_THROUGH: u32 = 0x8;
    unsafe { MoveFileExW(a.as_ptr(), b.as_ptr(), REPLACE | WRITE_THROUGH) != 0 }
}

fn legacy_plain(data: &[u8], kind: Kind) -> bool {
    if data.is_empty() || data.contains(&0) || std::str::from_utf8(data).is_err() {
        return false;
    }
    let t = trim_ascii(data);
    if t.is_empty() {
        return false;
    }
    match kind {
        Kind::Json => matches!(t.first(), Some(b'{') | Some(b'[')),
        Kind::Tsv => looks_tsv(t),
        Kind::Text => true,
    }
}

fn looks_tsv(t: &[u8]) -> bool {
    let mut line = t.split(|&b| b == b'\n').next().unwrap_or(t);
    if let Some(s) = line.strip_suffix(b"\r") {
        line = s;
    }
    if line.starts_with(b"#\t") {
        return true;
    }
    line.len() >= 2 && matches!(line[0], b'a' | b'g' | b's') && line[1] == b'\t'
}

fn trim_ascii(data: &[u8]) -> &[u8] {
    let mut s = data;
    while s.first().is_some_and(u8::is_ascii_whitespace) {
        s = &s[1..];
    }
    while s.last().is_some_and(u8::is_ascii_whitespace) {
        s = &s[..s.len() - 1];
    }
    s
}

#[cfg(windows)]
fn protect(plain: &[u8]) -> Result<Vec<u8>, ()> {
    dpapi(plain, true)
}

#[cfg(windows)]
fn unprotect(blob: &[u8]) -> Result<Vec<u8>, ()> {
    if blob.is_empty() {
        return Err(());
    }
    dpapi(blob, false)
}

#[cfg(windows)]
fn dpapi(input: &[u8], encrypt: bool) -> Result<Vec<u8>, ()> {
    #[repr(C)]
    struct DataBlob {
        cb_data: u32,
        pb_data: *mut u8,
    }
    #[link(name = "crypt32")]
    extern "system" {
        fn CryptProtectData(
            data_in: *mut DataBlob,
            descr: *const u16,
            entropy: *mut DataBlob,
            reserved: *mut std::ffi::c_void,
            prompt: *mut std::ffi::c_void,
            flags: u32,
            data_out: *mut DataBlob,
        ) -> i32;
        fn CryptUnprotectData(
            data_in: *mut DataBlob,
            descr: *mut *mut u16,
            entropy: *mut DataBlob,
            reserved: *mut std::ffi::c_void,
            prompt: *mut std::ffi::c_void,
            flags: u32,
            data_out: *mut DataBlob,
        ) -> i32;
    }
    #[link(name = "kernel32")]
    extern "system" {
        fn LocalFree(p: *mut std::ffi::c_void) -> *mut std::ffi::c_void;
    }
    const UI_FORBIDDEN: u32 = 0x01;
    unsafe {
        let mut inn = DataBlob {
            cb_data: input.len() as u32,
            pb_data: if input.is_empty() { std::ptr::null_mut() } else { input.as_ptr() as *mut u8 },
        };
        let mut entropy = DataBlob {
            cb_data: ENTROPY.len() as u32,
            pb_data: ENTROPY.as_ptr() as *mut u8,
        };
        let mut out = DataBlob { cb_data: 0, pb_data: std::ptr::null_mut() };
        let ok = if encrypt {
            CryptProtectData(
                &mut inn,
                std::ptr::null(),
                &mut entropy,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                UI_FORBIDDEN,
                &mut out,
            )
        } else {
            CryptUnprotectData(
                &mut inn,
                std::ptr::null_mut(),
                &mut entropy,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                UI_FORBIDDEN,
                &mut out,
            )
        };
        if ok == 0 {
            if !out.pb_data.is_null() {
                LocalFree(out.pb_data as *mut std::ffi::c_void);
            }
            return Err(());
        }
        let n = out.cb_data as usize;
        let buf = if n == 0 || out.pb_data.is_null() {
            Vec::new()
        } else {
            std::slice::from_raw_parts(out.pb_data, n).to_vec()
        };
        if !out.pb_data.is_null() {
            LocalFree(out.pb_data as *mut std::ffi::c_void);
        }
        Ok(buf)
    }
}

#[cfg(not(windows))]
fn protect(plain: &[u8]) -> Result<Vec<u8>, ()> {
    Ok(stub_protect(plain))
}

#[cfg(not(windows))]
fn unprotect(blob: &[u8]) -> Result<Vec<u8>, ()> {
    stub_open(blob)
}

#[cfg(not(windows))]
fn stub_protect(plain: &[u8]) -> Vec<u8> {
    let mac = stub_mac(plain);
    let mut out = Vec::with_capacity(12 + plain.len());
    out.extend_from_slice(b"SVST");
    out.extend_from_slice(&mac.to_le_bytes());
    out.extend_from_slice(&(plain.len() as u32).to_le_bytes());
    for (i, b) in plain.iter().enumerate() {
        out.push(b ^ ENTROPY[i % ENTROPY.len()] ^ (i as u8));
    }
    out
}

#[cfg(not(windows))]
fn stub_open(blob: &[u8]) -> Result<Vec<u8>, ()> {
    if blob.len() < 12 || &blob[..4] != b"SVST" {
        return Err(());
    }
    let want = u32::from_le_bytes(blob[4..8].try_into().unwrap());
    let n = u32::from_le_bytes(blob[8..12].try_into().unwrap()) as usize;
    if blob.len() - 12 != n {
        return Err(());
    }
    let mut plain = vec![0u8; n];
    for i in 0..n {
        plain[i] = blob[12 + i] ^ ENTROPY[i % ENTROPY.len()] ^ (i as u8);
    }
    if stub_mac(&plain) != want {
        return Err(());
    }
    Ok(plain)
}

#[cfg(not(windows))]
fn stub_mac(p: &[u8]) -> u32 {
    let mut h = 0x811c9dc5u32;
    for &b in p {
        h ^= b as u32;
        h = h.wrapping_mul(0x01000193);
    }
    h
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_hides_plaintext_and_rejects_tamper() {
        let plain = "{\"city\":\"uzh\",\"note\":\"Свет\"}".as_bytes();
        let sealed = seal(plain).unwrap();
        assert!(sealed.starts_with(MAGIC));
        assert!(!sealed.windows(plain.len()).any(|w| w == plain));
        assert_eq!(open_sealed(&sealed).unwrap(), plain);
        let mut bad = sealed.clone();
        let i = bad.len() - 1;
        bad[i] ^= 0x5a;
        assert!(open_sealed(&bad).is_err());
        assert!(open_sealed(b"not-a-seal").is_err());
        assert!(open_sealed(b"SVETENC1").is_err() || open_sealed(b"SVETENC1xxxx").is_err());
    }

    #[test]
    fn legacy_json_migrates_and_tampered_file_stays() {
        let dir = std::env::temp_dir().join(format!(
            "svet-seal-{}",
            std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_nanos()
        ));
        let path = dir.join("alert_history.json");
        let legacy = br#"{"date":"2026-12-13","region":"uzh","items":[{"start":1,"end":2}]}"#;
        fs::create_dir_all(&dir).unwrap();
        fs::write(&path, legacy).unwrap();
        match read_store(&path, Kind::Json) {
            Read::Data { bytes, legacy: true } => assert_eq!(bytes, legacy),
            other => panic!("legacy: {other:?}"),
        }
        let raw = fs::read(&path).unwrap();
        assert!(raw.starts_with(MAGIC));
        assert!(!raw.windows(6).any(|w| w == b"\"date\""));
        match read_store(&path, Kind::Json) {
            Read::Data { bytes, legacy: false } => assert_eq!(bytes, legacy),
            other => panic!("second: {other:?}"),
        }
        let mut tampered = raw.clone();
        tampered[10] ^= 0xff;
        fs::write(&path, &tampered).unwrap();
        assert!(matches!(read_store(&path, Kind::Json), Read::Tampered));
        assert_eq!(fs::read(&path).unwrap(), tampered);
        let tsv = dir.join("usage").join("2026-12-13.tsv");
        fs::create_dir_all(tsv.parent().unwrap()).unwrap();
        let row = b"#\t480\t900\na\tchrome.exe\tChrome\t1\tb\t1\n";
        fs::write(&tsv, row).unwrap();
        match read_store(&tsv, Kind::Tsv) {
            Read::Data { bytes, legacy: true } => assert_eq!(bytes, row),
            other => panic!("tsv: {other:?}"),
        }
        assert!(fs::read(&tsv).unwrap().starts_with(MAGIC));
        fs::write(&tsv, b"\x01\x02 binary").unwrap();
        assert!(matches!(read_store(&tsv, Kind::Tsv), Read::Tampered));
        assert!(matches!(read_store(dir.join("nope.json").as_path(), Kind::Json), Read::Missing));
        let _ = fs::remove_dir_all(dir);
    }
}
