//! Реестр ConsentStore (камера и микрофон) и таблица ARP. Только Windows.

use std::collections::HashSet;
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

/// `HKEY_CURRENT_USER` — это `(ULONG_PTR)(LONG)0x80000001`. На x64 его нужно
/// расширять со знаком, иначе `RegOpenKeyExW` получает неверный описатель
/// и камера с микрофоном всегда выглядят свободными.
const HKEY_CURRENT_USER: usize = 0x80000001u32 as i32 as isize as usize;
#[cfg(target_pointer_width = "64")]
const _: () = assert!(HKEY_CURRENT_USER == 0xFFFF_FFFF_8000_0001);

const KEY_READ: u32 = 0x20019;
const ERROR_NO_MORE_ITEMS: u32 = 259;
const REG_BINARY: u32 = 3;
const REG_DWORD: u32 = 4;
const REG_SZ: u32 = 1;
const REG_QWORD: u32 = 11;
const TH32CS_SNAPPROCESS: u32 = 0x2;

#[repr(C)]
struct ProcessEntryW {
    size: u32,
    cnt_usage: u32,
    pid: u32,
    default_heap_id: usize,
    module_id: u32,
    cnt_threads: u32,
    parent_pid: u32,
    pri_class_base: i32,
    flags: u32,
    exe: [u16; 260],
}

#[link(name = "kernel32")]
extern "system" {
    fn GetSystemTimeAsFileTime(ft: *mut FileTime);
    fn GetLocalTime(st: *mut SystemTime);
    fn SystemTimeToFileTime(st: *const SystemTime, ft: *mut FileTime) -> i32;
    fn TzSpecificLocalTimeToSystemTime(zone: *const c_void, local: *const SystemTime, utc: *mut SystemTime) -> i32;
    fn GetTickCount64() -> u64;
    fn CreateToolhelp32Snapshot(flags: u32, pid: u32) -> isize;
    fn Process32FirstW(snap: isize, entry: *mut ProcessEntryW) -> i32;
    fn Process32NextW(snap: isize, entry: *mut ProcessEntryW) -> i32;
    fn CloseHandle(handle: isize) -> i32;
}

#[link(name = "advapi32")]
extern "system" {
    fn RegOpenKeyExW(key: usize, sub: *const u16, opt: u32, sam: u32, out: *mut usize) -> u32;
    fn RegCloseKey(key: usize) -> u32;
    fn RegEnumKeyExW(
        key: usize,
        index: u32,
        name: *mut u16,
        name_len: *mut u32,
        reserved: *mut u32,
        class: *mut u16,
        class_len: *mut u32,
        last: *mut FileTime,
    ) -> u32;
    fn RegQueryValueExW(key: usize, name: *const u16, reserved: *mut u32, typ: *mut u32, data: *mut u8, data_len: *mut u32) -> u32;
}

#[link(name = "iphlpapi")]
extern "system" {
    fn GetIpNetTable(table: *mut u8, size: *mut u32, order: i32) -> u32;
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn filetime_now() -> u64 {
    let mut ft = FileTime { low: 0, high: 0 };
    unsafe { GetSystemTimeAsFileTime(&mut ft) };
    (ft.high as u64) << 32 | ft.low as u64
}

fn filetime_unix(ft: u64) -> i64 {
    crate::consent::filetime_unix(ft)
}

pub fn unix_now() -> i64 {
    filetime_unix(filetime_now())
}

fn boot_filetime(now_ft: u64) -> u64 {
    let ms = unsafe { GetTickCount64() };
    now_ft.saturating_sub(ms.saturating_mul(10_000))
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
        // FILETIME бывает и REG_QWORD, и REG_BINARY из 8 байт.
        REG_QWORD | REG_BINARY if len >= 8 => u64::from_le_bytes(buf[..8].try_into().unwrap()),
        REG_DWORD => u32::from_le_bytes(buf[..4].try_into().unwrap()) as u64,
        REG_SZ => {
            let nchars = (len as usize / 2).saturating_sub(1);
            let u: Vec<u16> = buf[..nchars * 2].chunks(2).map(|c| u16::from_le_bytes([c[0], c[1]])).collect();
            String::from_utf16_lossy(&u).trim().parse().unwrap_or(0)
        }
        _ => 0,
    }
}

fn running_exes() -> Option<HashSet<String>> {
    unsafe {
        let snap = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
        if snap == 0 || snap == -1 {
            return None;
        }
        let mut ent: ProcessEntryW = std::mem::zeroed();
        ent.size = std::mem::size_of::<ProcessEntryW>() as u32;
        if Process32FirstW(snap, &mut ent) == 0 {
            CloseHandle(snap);
            return None;
        }
        let mut set = HashSet::new();
        loop {
            let n = ent.exe.iter().position(|&c| c == 0).unwrap_or(ent.exe.len());
            let name = String::from_utf16_lossy(&ent.exe[..n]).trim().to_lowercase();
            if !name.is_empty() {
                set.insert(name);
            }
            ent.size = std::mem::size_of::<ProcessEntryW>() as u32;
            if Process32NextW(snap, &mut ent) == 0 {
                break;
            }
        }
        CloseHandle(snap);
        if set.is_empty() {
            None
        } else {
            Some(set)
        }
    }
}

/// Дочерние ключи открываются прямо по UTF-16 из перечисления, без проезда
/// через String: так не теряются символы вне BMP и кривые суррогаты.
fn enum_key(key: usize, out: &mut Vec<(String, u64, u64)>) {
    let mut index = 0u32;
    loop {
        let mut name = [0u16; 512];
        let mut nlen = (name.len() - 1) as u32;
        let rc = unsafe {
            RegEnumKeyExW(
                key,
                index,
                name.as_mut_ptr(),
                &mut nlen,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                std::ptr::null_mut(),
            )
        };
        if rc == ERROR_NO_MORE_ITEMS {
            break;
        }
        if rc != 0 {
            break;
        }
        index += 1;
        if nlen as usize >= name.len() {
            continue;
        }
        name[nlen as usize] = 0;
        let sub = String::from_utf16_lossy(&name[..nlen as usize]);
        let mut child = 0usize;
        if unsafe { RegOpenKeyExW(key, name.as_ptr(), 0, KEY_READ, &mut child) } != 0 {
            continue;
        }
        if sub.eq_ignore_ascii_case("NonPackaged") {
            enum_key(child, out);
            unsafe { RegCloseKey(child) };
            continue;
        }
        let start = qdword(child, "LastUsedTimeStart");
        let stop = qdword(child, "LastUsedTimeStop");
        unsafe { RegCloseKey(child) };
        if !sub.is_empty() {
            out.push((sub, start, stop));
        }
    }
}

fn enum_apps(root: &str, out: &mut Vec<(String, u64, u64)>) {
    let path = wide(root);
    let mut key = 0usize;
    if unsafe { RegOpenKeyExW(HKEY_CURRENT_USER, path.as_ptr(), 0, KEY_READ, &mut key) } != 0 {
        return;
    }
    enum_key(key, out);
    unsafe { RegCloseKey(key) };
}

fn retain_current(keys: Vec<(String, u64, u64)>, boot: u64, now: u64, procs: &Option<HashSet<String>>) -> Vec<(String, u64, u64)> {
    keys.into_iter()
        .filter(|(name, start, stop)| {
            let running = match (procs, crate::consent::exe_file(name)) {
                (Some(set), Some(exe)) => Some(set.contains(&exe)),
                _ => None,
            };
            crate::consent::is_current(*start, *stop, boot, now, running)
        })
        .collect()
}

fn arp() -> Vec<(String, String)> {
    let buf = crate::lan::read_sized_buffer(|ptr, sz| unsafe { GetIpNetTable(ptr, sz, 0) });
    crate::lan::parse_ip_net_table(&buf)
}

pub fn sample() -> (Vec<(String, u64, u64)>, Vec<(String, u64, u64)>, Vec<(String, String)>) {
    let now = filetime_now();
    let boot = boot_filetime(now);
    let procs = running_exes();
    let mut cam = Vec::new();
    let mut mic = Vec::new();
    enum_apps(r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam", &mut cam);
    enum_apps(r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone", &mut mic);
    (retain_current(cam, boot, now, &procs), retain_current(mic, boot, now, &procs), arp())
}
