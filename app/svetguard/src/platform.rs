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
    fn TzSpecificLocalTimeToSystemTime(
        zone: *const c_void,
        local: *const SystemTime,
        utc: *mut SystemTime,
    ) -> i32;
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
    fn RegQueryValueExW(
        key: usize,
        name: *const u16,
        reserved: *mut u32,
        typ: *mut u32,
        data: *mut u8,
        data_len: *mut u32,
    ) -> u32;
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
    let mut utc = SystemTime {
        year: 0,
        month: 0,
        dow: 0,
        day: 0,
        hour: 0,
        minute: 0,
        second: 0,
        ms: 0,
    };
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
    let mut st = SystemTime {
        year: 0,
        month: 0,
        dow: 0,
        day: 0,
        hour: 0,
        minute: 0,
        second: 0,
        ms: 0,
    };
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
    let rc = unsafe {
        RegQueryValueExW(
            key,
            n.as_ptr(),
            std::ptr::null_mut(),
            &mut typ,
            buf.as_mut_ptr(),
            &mut len,
        )
    };
    if rc != 0 || len < 4 {
        return 0;
    }
    match typ {
        // FILETIME бывает и REG_QWORD, и REG_BINARY из 8 байт.
        REG_QWORD | REG_BINARY if len >= 8 => u64::from_le_bytes(buf[..8].try_into().unwrap()),
        REG_DWORD => u32::from_le_bytes(buf[..4].try_into().unwrap()) as u64,
        REG_SZ => {
            let nchars = (len as usize / 2).saturating_sub(1);
            let u: Vec<u16> = buf[..nchars * 2]
                .chunks(2)
                .map(|c| u16::from_le_bytes([c[0], c[1]]))
                .collect();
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
            let n = ent
                .exe
                .iter()
                .position(|&c| c == 0)
                .unwrap_or(ent.exe.len());
            let name = String::from_utf16_lossy(&ent.exe[..n])
                .trim()
                .to_lowercase();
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

fn retain_current(
    keys: Vec<(String, u64, u64)>,
    boot: u64,
    now: u64,
    procs: &Option<HashSet<String>>,
) -> Vec<(String, u64, u64)> {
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

pub fn sample() -> (
    Vec<(String, u64, u64)>,
    Vec<(String, u64, u64)>,
    Vec<(String, String)>,
) {
    let now = filetime_now();
    let boot = boot_filetime(now);
    let procs = running_exes();
    let mut cam = Vec::new();
    let mut mic = Vec::new();
    enum_apps(
        r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\webcam",
        &mut cam,
    );
    enum_apps(
        r"SOFTWARE\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone",
        &mut mic,
    );
    (
        retain_current(cam, boot, now, &procs),
        retain_current(mic, boot, now, &procs),
        arp(),
    )
}

const HKEY_LOCAL_MACHINE: usize = 0x80000002u32 as i32 as isize as usize;
const REG_EXPAND_SZ: u32 = 2;
const PROCESS_QUERY_LIMITED_INFORMATION: u32 = 0x1000;
const AF_INET: u32 = 2;
const TCP_TABLE_OWNER_PID_ALL: i32 = 5;
const UDP_TABLE_OWNER_PID: i32 = 1;

#[link(name = "kernel32")]
extern "system" {
    fn GetSystemPowerStatus(status: *mut SysPower) -> i32;
    fn OpenProcess(access: u32, inherit: i32, pid: u32) -> isize;
    fn QueryFullProcessImageNameW(
        process: isize,
        flags: u32,
        name: *mut u16,
        size: *mut u32,
    ) -> i32;
    fn GetEnvironmentVariableW(name: *const u16, buf: *mut u16, cap: u32) -> u32;
}

#[link(name = "iphlpapi")]
extern "system" {
    fn GetExtendedTcpTable(
        table: *mut u8,
        size: *mut u32,
        order: i32,
        family: u32,
        class: i32,
        reserved: u32,
    ) -> u32;
    fn GetExtendedUdpTable(
        table: *mut u8,
        size: *mut u32,
        order: i32,
        family: u32,
        class: i32,
        reserved: u32,
    ) -> u32;
}

#[link(name = "advapi32")]
extern "system" {
    fn RegEnumValueW(
        key: usize,
        index: u32,
        name: *mut u16,
        name_len: *mut u32,
        reserved: *mut u32,
        typ: *mut u32,
        data: *mut u8,
        data_len: *mut u32,
    ) -> u32;
}

#[repr(C)]
struct SysPower {
    ac: u8,
    flag: u8,
    percent: u8,
    sys: u8,
    life: u32,
    full: u32,
}

pub fn query_power() -> crate::power::Power {
    let mut s = SysPower {
        ac: 255,
        flag: 255,
        percent: 255,
        sys: 0,
        life: u32::MAX,
        full: u32::MAX,
    };
    if unsafe { GetSystemPowerStatus(&mut s) } == 0 {
        return crate::power::unknown();
    }
    crate::power::decode(s.ac, s.flag, s.percent, s.sys, s.life)
}

pub fn query_net() -> Vec<crate::net::Conn> {
    let tcp = crate::lan::read_sized_buffer(|ptr, sz| unsafe {
        GetExtendedTcpTable(ptr, sz, 0, AF_INET, TCP_TABLE_OWNER_PID_ALL, 0)
    });
    let udp = crate::lan::read_sized_buffer(|ptr, sz| unsafe {
        GetExtendedUdpTable(ptr, sz, 0, AF_INET, UDP_TABLE_OWNER_PID, 0)
    });
    let mut rows = crate::net::select(crate::net::parse_tcp(&tcp), crate::net::parse_udp(&udp));
    let mut names = std::collections::HashMap::<u32, String>::new();
    for row in &mut rows {
        let pid = row.pid;
        let name = names.entry(pid).or_insert_with(|| process_name(pid));
        row.process = name.clone();
    }
    rows
}

fn process_name(pid: u32) -> String {
    if pid == 0 {
        return "0".into();
    }
    unsafe {
        let h = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid);
        if h == 0 || h == -1 {
            return pid.to_string();
        }
        let mut buf = [0u16; 520];
        let mut n = buf.len() as u32;
        let ok = QueryFullProcessImageNameW(h, 0, buf.as_mut_ptr(), &mut n);
        CloseHandle(h);
        if ok == 0 || n == 0 || n as usize > buf.len() {
            return pid.to_string();
        }
        let full = String::from_utf16_lossy(&buf[..n as usize]);
        let base = full.rsplit(['\\', '/']).next().unwrap_or(&full).trim();
        if base.is_empty() {
            pid.to_string()
        } else {
            base.to_string()
        }
    }
}

pub fn query_startup() -> Vec<crate::startup::Item> {
    let mut out = Vec::new();
    enum_run(
        HKEY_CURRENT_USER,
        r"Software\Microsoft\Windows\CurrentVersion\Run",
        "hkcu_run",
        &mut out,
    );
    enum_run(
        HKEY_CURRENT_USER,
        r"Software\Microsoft\Windows\CurrentVersion\RunOnce",
        "hkcu_runonce",
        &mut out,
    );
    enum_run(
        HKEY_LOCAL_MACHINE,
        r"Software\Microsoft\Windows\CurrentVersion\Run",
        "hklm_run",
        &mut out,
    );
    if let Some(dir) = startup_folder() {
        scan_startup_dir(&dir, &mut out);
    }
    walk_tasks(
        std::path::Path::new(r"C:\Windows\System32\Tasks"),
        std::path::Path::new(r"C:\Windows\System32\Tasks"),
        0,
        &mut out,
    );
    if out.len() > 80 {
        out.truncate(80);
    }
    out
}

fn enum_run(root: usize, sub: &str, source: &str, out: &mut Vec<crate::startup::Item>) {
    let path = wide(sub);
    let mut key = 0usize;
    if unsafe { RegOpenKeyExW(root, path.as_ptr(), 0, KEY_READ, &mut key) } != 0 {
        return;
    }
    let mut index = 0u32;
    loop {
        if out.len() >= 80 || index > 256 {
            break;
        }
        let mut name = [0u16; 256];
        let mut nlen = (name.len() - 1) as u32;
        let mut typ = 0u32;
        let mut data = [0u8; 2048];
        let mut dlen = data.len() as u32;
        let rc = unsafe {
            RegEnumValueW(
                key,
                index,
                name.as_mut_ptr(),
                &mut nlen,
                std::ptr::null_mut(),
                &mut typ,
                data.as_mut_ptr(),
                &mut dlen,
            )
        };
        if rc == ERROR_NO_MORE_ITEMS {
            break;
        }
        if rc != 0 {
            index += 1;
            continue;
        }
        index += 1;
        if typ != REG_SZ && typ != REG_EXPAND_SZ {
            continue;
        }
        if nlen as usize >= name.len() {
            continue;
        }
        let value = String::from_utf16_lossy(&name[..nlen as usize])
            .trim()
            .to_string();
        let nbytes = (dlen as usize).min(data.len());
        let command = utf16_z(&data[..nbytes]);
        if value.is_empty() || command.is_empty() {
            continue;
        }
        out.push(crate::startup::Item {
            source: source.into(),
            name: value,
            command,
            is_new: false,
        });
    }
    unsafe { RegCloseKey(key) };
}

fn utf16_z(data: &[u8]) -> String {
    let n = data.len() / 2;
    let mut u = Vec::with_capacity(n);
    for i in 0..n {
        let c = u16::from_le_bytes([data[i * 2], data[i * 2 + 1]]);
        if c == 0 {
            break;
        }
        u.push(c);
    }
    String::from_utf16_lossy(&u).trim().to_string()
}

fn env_var(name: &str) -> Option<String> {
    let n = wide(name);
    let mut buf = [0u16; 520];
    let got = unsafe { GetEnvironmentVariableW(n.as_ptr(), buf.as_mut_ptr(), buf.len() as u32) };
    if got == 0 || got as usize >= buf.len() {
        return None;
    }
    Some(String::from_utf16_lossy(&buf[..got as usize]))
}

fn startup_folder() -> Option<String> {
    let root = env_var("APPDATA")?;
    Some(format!(
        r"{root}\Microsoft\Windows\Start Menu\Programs\Startup"
    ))
}

fn scan_startup_dir(dir: &str, out: &mut Vec<crate::startup::Item>) {
    let Ok(rd) = std::fs::read_dir(dir) else {
        return;
    };
    for ent in rd.flatten() {
        if out.len() >= 80 {
            break;
        }
        let name = ent.file_name().to_string_lossy().to_string();
        if name == "." || name == ".." || name.eq_ignore_ascii_case("desktop.ini") {
            continue;
        }
        let Ok(ft) = ent.file_type() else { continue };
        if !ft.is_file() {
            continue;
        }
        let command = ent.path().to_string_lossy().to_string();
        out.push(crate::startup::Item {
            source: "folder".into(),
            name,
            command,
            is_new: false,
        });
    }
}

fn walk_tasks(
    dir: &std::path::Path,
    root: &std::path::Path,
    depth: usize,
    out: &mut Vec<crate::startup::Item>,
) {
    if depth > 6 || out.len() >= 80 {
        return;
    }
    let Ok(rd) = std::fs::read_dir(dir) else {
        return;
    };
    for ent in rd.flatten() {
        if out.len() >= 80 {
            return;
        }
        let name = ent.file_name().to_string_lossy().to_string();
        if name.eq_ignore_ascii_case("Microsoft") {
            continue;
        }
        let path = ent.path();
        let Ok(ft) = ent.file_type() else { continue };
        if ft.is_dir() {
            walk_tasks(&path, root, depth + 1, out);
            continue;
        }
        if !ft.is_file() {
            continue;
        }
        let Ok(meta) = ent.metadata() else { continue };
        if meta.len() > 256 * 1024 {
            continue;
        }
        let Ok(xml) = std::fs::read_to_string(&path) else {
            continue;
        };
        let (cmd, args) = crate::startup::xml_exec(&xml);
        if cmd.is_empty() {
            continue;
        }
        let command = if args.is_empty() {
            cmd
        } else {
            format!("{cmd} {args}")
        };
        let rel = path.strip_prefix(root).unwrap_or(&path);
        let task = rel.to_string_lossy().replace('/', "\\");
        out.push(crate::startup::Item {
            source: "task".into(),
            name: task,
            command,
            is_new: false,
        });
    }
}
