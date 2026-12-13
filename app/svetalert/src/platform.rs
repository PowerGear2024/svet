//! WinHTTP и местные часы. Только Windows.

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

#[link(name = "kernel32")]
extern "system" {
    fn GetSystemTimeAsFileTime(ft: *mut FileTime);
    fn GetLocalTime(st: *mut SystemTime);
    fn SystemTimeToFileTime(st: *const SystemTime, ft: *mut FileTime) -> i32;
    fn TzSpecificLocalTimeToSystemTime(zone: *const c_void, local: *const SystemTime, utc: *mut SystemTime) -> i32;
}

#[link(name = "winhttp")]
extern "system" {
    fn WinHttpOpen(ua: *const u16, access: u32, proxy: *const u16, bypass: *const u16, flags: u32) -> *mut c_void;
    fn WinHttpSetTimeouts(h: *mut c_void, resolve: i32, connect: i32, send: i32, recv: i32) -> i32;
    fn WinHttpConnect(h: *mut c_void, host: *const u16, port: u16, reserved: u32) -> *mut c_void;
    fn WinHttpOpenRequest(c: *mut c_void, verb: *const u16, path: *const u16, ver: *const u16, refer: *const u16, accept: *const u16, flags: u32) -> *mut c_void;
    fn WinHttpSendRequest(r: *mut c_void, hdr: *const u16, hdr_len: u32, opt: *const c_void, opt_len: u32, total: u32, ctx: usize) -> i32;
    fn WinHttpReceiveResponse(r: *mut c_void, reserved: *const c_void) -> i32;
    fn WinHttpQueryHeaders(r: *mut c_void, info: u32, name: *const u16, buf: *mut c_void, buflen: *mut u32, index: *mut u32) -> i32;
    fn WinHttpReadData(r: *mut c_void, buf: *mut u8, len: u32, read: *mut u32) -> i32;
    fn WinHttpCloseHandle(h: *mut c_void) -> i32;
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn filetime_unix(ft: u64) -> i64 {
    const EPOCH: u64 = 116444736000000000;
    if ft < EPOCH {
        return 0;
    }
    ((ft - EPOCH) / 10_000_000) as i64
}

pub fn unix_now() -> i64 {
    let mut ft = FileTime { low: 0, high: 0 };
    unsafe { GetSystemTimeAsFileTime(&mut ft) };
    filetime_unix((ft.high as u64) << 32 | ft.low as u64)
}

fn local_to_unix(st: &SystemTime) -> i64 {
    let mut utc = SystemTime { year: 0, month: 0, dow: 0, day: 0, hour: 0, minute: 0, second: 0, ms: 0 };
    let ok = unsafe { TzSpecificLocalTimeToSystemTime(std::ptr::null(), st, &mut utc) };
    if ok == 0 {
        return 0;
    }
    let mut ft = FileTime { low: 0, high: 0 };
    if unsafe { SystemTimeToFileTime(&utc, &mut ft) } == 0 {
        return 0;
    }
    filetime_unix((ft.high as u64) << 32 | ft.low as u64)
}

/// (YYYY-MM-DD, unix местной полуночи)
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

pub fn http_get(url: &str, token: &str) -> Result<String, String> {
    let rest = url.strip_prefix("https://").ok_or("https")?;
    let (host, path) = match rest.find('/') {
        Some(i) => (&rest[..i], &rest[i..]),
        None => (rest, "/"),
    };
    let ua = wide("Svet/2.14");
    let host_w = wide(host);
    let path_w = wide(path);
    let verb = wide("GET");
    let hdr = if token.is_empty() {
        wide("")
    } else {
        wide(&format!("Authorization: Bearer {token}\r\n"))
    };
    unsafe {
        let s = WinHttpOpen(ua.as_ptr(), 4, std::ptr::null(), std::ptr::null(), 0);
        let s = if s.is_null() { WinHttpOpen(ua.as_ptr(), 0, std::ptr::null(), std::ptr::null(), 0) } else { s };
        if s.is_null() {
            return Err("winhttp".into());
        }
        WinHttpSetTimeouts(s, 8000, 8000, 12000, 20000);
        let c = WinHttpConnect(s, host_w.as_ptr(), 443, 0);
        if c.is_null() {
            WinHttpCloseHandle(s);
            return Err("connect".into());
        }
        let r = WinHttpOpenRequest(c, verb.as_ptr(), path_w.as_ptr(), std::ptr::null(), std::ptr::null(), std::ptr::null(), 0x00800000);
        if r.is_null() {
            WinHttpCloseHandle(c);
            WinHttpCloseHandle(s);
            return Err("request".into());
        }
        let (hp, hl) = if token.is_empty() { (std::ptr::null(), 0) } else { (hdr.as_ptr(), -1i32 as u32) };
        if WinHttpSendRequest(r, hp, hl, std::ptr::null(), 0, 0, 0) == 0 || WinHttpReceiveResponse(r, std::ptr::null()) == 0 {
            WinHttpCloseHandle(r);
            WinHttpCloseHandle(c);
            WinHttpCloseHandle(s);
            return Err("send".into());
        }
        let mut status: u32 = 0;
        let mut sz: u32 = 4;
        let mut idx: u32 = 0;
        WinHttpQueryHeaders(r, 19 | 0x20000000, std::ptr::null(), &mut status as *mut u32 as *mut c_void, &mut sz, &mut idx);
        let mut out = Vec::new();
        let mut buf = [0u8; 16 * 1024];
        loop {
            let mut n = 0u32;
            if WinHttpReadData(r, buf.as_mut_ptr(), buf.len() as u32, &mut n) == 0 {
                break;
            }
            if n == 0 {
                break;
            }
            out.extend_from_slice(&buf[..n as usize]);
        }
        WinHttpCloseHandle(r);
        WinHttpCloseHandle(c);
        WinHttpCloseHandle(s);
        if status != 200 {
            return Err(format!("http {status}"));
        }
        String::from_utf8(out).map_err(|_| "utf8".into())
    }
}
