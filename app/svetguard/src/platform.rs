//! Реестр ConsentStore (камера и микрофон) и таблица ARP. Только Windows.

use std::ffi::c_void;

#[repr(C)]
struct SystemTime {
    year: u16,
    month: u16,
    dow: u16,
    day: u16,
    hour: u16,
    minute: u16,
    second: u16,
    ms: u16,
}

#[repr(C)]
struct FileTime {
    low: u32,
    high: u32,
}

const KEY_READ: u32 = 0x20019;
const HKEY_CURRENT_USER: usize = 0x80000001;
const ERROR_NO_MORE_ITEMS: u32 = 259;

#[link(name = "kernel32")]
extern "system" {
    fn GetSystemTimeAsFileTime(ft: *mut FileTime);
    fn GetLocalTime(st: *mut SystemTime);
    fn SystemTimeToFileTime(st: *const SystemTime, ft: *mut FileTime) -> i32;
    fn TzSpecificLocalTimeToSystemTime(zone: *const c_void, local: *const SystemTime, utc: *mut SystemTime) -> i32;
}

#[link(name = "advapi32")]
extern "system" {
    fn RegOpenKeyExW(key: usize, sub: *const u16, opt: u32, sam: u32, out: *mut usize) -> u32;
    fn RegCloseKey(key: usize) -> u32;
    fn RegEnumKeyExW(key: usize, index: u32, name: *mut u16, name_len: *mut u32, reserved: *mut u32, class: *mut u16, class_len: *mut u32, last: *mut FileTime) -> u32;
    fn RegQueryValueExW(key: usize, name: *const u16, reserved: *mut u32, typ: *mut u32, data: *mut u8, data_len: *mut u32) -> u32;
}

#[link(name = "iphlpapi")]
extern "system" {
    fn GetIpNetTable(table: *mut u8, size: *mut u32, order: i32) -> u32;
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn filetime_unix(ft: u64) -> i64 {
    crate::consent::filetime_unix(ft)
}

pub fn unix_now() -> i64 {
    let mut ft = FileTime { low: 0, high: 0 };
    unsafe { GetSystemTimeAsFileTime(&mut ft) };
    filetime_unix((ft.high as u64) << 32 | ft.low as u64)
}

fn local_to_unix(st: &SystemTime) -> i64 {
    let mut utc = SystemTime { year: 0, month: 0, dow: 0, day: 0, hour: 0, minute: 0, second: 0, ms: 0 };
    if unsafe { TzSpecificLocalTimeToSystemTime(std::ptr::null(), st, &mut utc) } == 0 {
        return 0;
    }
    let mut ft = FileTime { low: 0, high: 0 };
    if unsafe { SystemTimeToFileTime(&utc, &mut ft) } == 0 {
        return 0;
    }
    filetime_unix((ft.high as u64) << 32 | ft.low as u64)
}

pub fn local_today() -> (String, i64) {
    let mut st = SystemTime { year: 0, month: 0, dow: 0, day: 0, hour: 0, minute: 0, second: 0, ms: 0 };
    unsafe { GetLocalTime(&mut st) };
    let today = format!("{:04}-{:02}-{:02}", st.year, st.month, st.day);
    st.hour = 0;
    st.minute = 0;
    st.second = 0;
    st.ms = 0;
    (today, local_to_unix(&st))
}

fn qdword(key: usize, name: &str) -> u64 {
    let n = wide(name);
    let mut typ = 0u32;
    let mut buf = [0u8; 32];
    let mut len = buf.len() as u32;
    let rc = unsafe { RegQueryValueExW(key, n.as_ptr(), std::ptr::null_mut(), &mut typ, buf.as_mut_ptr(), &mut len) };
    if rc != 0 || len < 4 {
        return 0;
    }
    match typ {
        11 if len >= 8 => u64::from_le_bytes(buf[..8].try_into().unwrap()), // REG_QWORD
        4 => u32::from_le_bytes(buf[..4].try_into().unwrap()) as u64,       // REG_DWORD
        1 => { // REG_SZ
            let nchars = (len as usize / 2).saturating_sub(1);
            let u: Vec<u16> = buf[..nchars * 2].chunks(2).map(|c| u16::from_le_bytes([c[0], c[1]])).collect();
            String::from_utf16_lossy(&u).trim().parse().unwrap_or(0)
        }
        _ => 0,
    }
}

fn enum_apps(root: &str, out: &mut Vec<(String, u64, u64)>) {
    let path = wide(root);
    let mut key = 0usize;
    if unsafe { RegOpenKeyExW(HKEY_CURRENT_USER, path.as_ptr(), 0, KEY_READ, &mut key) } != 0 {
        return;
    }
    let mut index = 0u32;
    loop {
        let mut name = [0u16; 512];
        let mut nlen = name.len() as u32;
        let rc = unsafe { RegEnumKeyExW(key, index, name.as_mut_ptr(), &mut nlen, std::ptr::null_mut(), std::ptr::null_mut(), std::ptr::null_mut(), std::ptr::null_mut()) };
        if rc == ERROR_NO_MORE_ITEMS || rc != 0 {
            break;
        }
        index += 1;
        let sub = String::from_utf16_lossy(&name[..nlen as usize]);
        if sub.eq_ignore_ascii_case("NonPackaged") {
            let child = format!("{root}\\NonPackaged");
            enum_apps(&child, out);
            continue;
        }
        let full = wide(&format!("{root}\\{sub}"));
        let mut app = 0usize;
        if unsafe { RegOpenKeyExW(HKEY_CURRENT_USER, full.as_ptr(), 0, KEY_READ, &mut app) } != 0 {
            continue;
        }
        let start = qdword(app, "LastUsedTimeStart");
        let stop = qdword(app, "LastUsedTimeStop");
        out.push((sub, start, stop));
        unsafe { RegCloseKey(app) };
    }
    unsafe { RegCloseKey(key) };
}

fn arp() -> Vec<(String, String)> {
    let mut size = 0u32;
    unsafe { GetIpNetTable(std::ptr::null_mut(), &mut size, 0) };
    if size == 0 || size > (1 << 20) {
        return Vec::new();
    }
    let mut buf = vec![0u8; size as usize];
    let rc = unsafe { GetIpNetTable(buf.as_mut_ptr(), &mut size, 0) };
    if rc != 0 {
        return Vec::new();
    }
    let n = u32::from_le_bytes(buf[..4].try_into().unwrap()) as usize;
    let mut out = Vec::new();
    for i in 0..n {
        let off = 4 + i * 24;
        if off + 24 > buf.len() {
            break;
        }
        let phys_len = u32::from_le_bytes(buf[off + 4..off + 8].try_into().unwrap()) as usize;
        let addr = u32::from_le_bytes(buf[off + 16..off + 20].try_into().unwrap());
        let typ = u32::from_le_bytes(buf[off + 20..off + 24].try_into().unwrap());
        let ip = addr.to_le_bytes();
        let mut mac = [0u8; 6];
        let take = phys_len.min(6);
        mac[..take].copy_from_slice(&buf[off + 8..off + 8 + take]);
        if crate::lan::is_lan_neighbor(ip, mac, typ) {
            out.push((crate::lan::fmt_mac(mac), crate::lan::fmt_ip(ip)));
        }
    }
    out
}

pub fn sample() -> (Vec<(String, u64, u64)>, Vec<(String, u64, u64)>, Vec<(String, String)>) {
    let mut cam = Vec::new();
    let mut mic = Vec::new();
    enum_apps(r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam", &mut cam);
    enum_apps(r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone", &mut mic);
    (cam, mic, arp())
}
