//! svetguard.dll — камера, микрофон и устройства локальной сети. API версии 1.
//!
//! Всё читается только на этом компьютере: реестр ConsentStore и таблица ARP.
//! Известные и скрытые MAC, а также журнал доступа за сегодня — в
//! <папка>\guard_devices.json (программа передаёт %LOCALAPPDATA%\Svet).
//!
//! Первый осмотр сети запоминается как база, без тревоги. Новые MAC после неё
//! приходят в снимке со статусом "new".
//!
//! Строка версии файла — `FILE_VER` (1.3.0): она же в снимке JSON и в ресурсе DLL.
//! `svetguard_version` возвращает поколение ABI, не эту строку: Свет.exe
//! принимает только значение 1.
//!
//! `svetguard_shutdown` не возвращается, пока фоновый поток не вышел. Хост при
//! горячей замене файл не выгружает: старый модуль остаётся в памяти до выхода.

mod consent;
mod lan;
mod net;
mod oui;
mod power;
mod seal;
mod startup;
mod store;

#[cfg(windows)]
mod platform;

use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Mutex, OnceLock};
use std::thread::JoinHandle;
use store::{classify, hide_device, mark_known, observe_access, snapshot_json, Device, Store};

pub const FILE_VER: &str = "1.3.0";
pub const API: u32 = 1;

struct Live {
    dir: String,
    today: String,
    midnight: i64,
    store: Store,
    devices: Vec<Device>,
    snap: String,
    cam: bool,
    mic: bool,
    power: power::Track,
    net: Vec<net::Conn>,
    startup: Vec<startup::Item>,
    start_base: startup::Base,
}

fn blank_live() -> Live {
    Live {
        dir: String::new(),
        today: String::new(),
        midnight: 0,
        store: Store::default(),
        devices: Vec::new(),
        snap: snapshot_json(
            &Store::default(),
            &[],
            0,
            0,
            false,
            false,
            "",
            &store::WatchJSON::default(),
        ),
        cam: false,
        mic: false,
        power: power::Track::default(),
        net: Vec::new(),
        startup: Vec::new(),
        start_base: startup::Base::default(),
    }
}

fn live() -> &'static Mutex<Live> {
    static L: OnceLock<Mutex<Live>> = OnceLock::new();
    L.get_or_init(|| Mutex::new(blank_live()))
}

fn lock_live() -> std::sync::MutexGuard<'static, Live> {
    live().lock().unwrap_or_else(|e| e.into_inner())
}

struct Gate {
    stop: AtomicBool,
    join: Mutex<Option<JoinHandle<()>>>,
    gen: AtomicU32,
}

fn gate() -> &'static Gate {
    static G: OnceLock<Gate> = OnceLock::new();
    G.get_or_init(|| Gate {
        stop: AtomicBool::new(false),
        join: Mutex::new(None),
        gen: AtomicU32::new(0),
    })
}

pub fn join_worker(stop: &AtomicBool, handle: &mut Option<JoinHandle<()>>) {
    stop.store(true, Ordering::SeqCst);
    if let Some(h) = handle.take() {
        let _ = h.join();
    }
}

fn persist(g: &mut Live) {
    if g.dir.is_empty() {
        return;
    }
    store::normalize(&mut g.store);
    store::save(
        &std::path::PathBuf::from(&g.dir).join("guard_devices.json"),
        &g.store,
    );
}

fn poll_once() {
    let now = unix_now();
    let (today, midnight) = clock(now);
    let (cam_keys, mic_keys, seen) = sample();
    let (pw, net_rows, found) = sample_extra();
    let mut live_uses = store::live_from_keys("cam", &cam_keys);
    live_uses.extend(store::live_from_keys("mic", &mic_keys));
    let cam = live_uses.iter().any(|u| u.kind == "cam");
    let mic = live_uses.iter().any(|u| u.kind == "mic");
    let mut g = lock_live();
    if !today.is_empty() {
        g.today = today.clone();
        g.midnight = midnight;
    }
    let day = if g.today.is_empty() {
        "1970-01-01".to_string()
    } else {
        g.today.clone()
    };
    observe_access(&mut g.store, &day, &live_uses, now);
    g.devices = classify(&mut g.store, &seen);
    g.cam = cam;
    g.mic = mic;
    power::observe(&mut g.power, pw, now);
    g.net = net_rows;
    let (items, dirty) = startup::diff(&mut g.start_base, &found);
    g.startup = items;
    let watch = watch_of(&g);
    g.snap = snapshot_json(&g.store, &g.devices, now, g.midnight, cam, mic, "", &watch);
    persist(&mut g);
    if dirty && !g.dir.is_empty() {
        let path = std::path::PathBuf::from(&g.dir).join("guard_startup.json");
        let base = g.start_base.clone();
        startup::save(&path, &base);
    }
}

fn sample_extra() -> (power::Power, Vec<net::Conn>, Vec<startup::Item>) {
    #[cfg(windows)]
    {
        (
            platform::query_power(),
            platform::query_net(),
            platform::query_startup(),
        )
    }
    #[cfg(not(windows))]
    {
        (power::unknown(), Vec::new(), Vec::new())
    }
}

fn watch_of(g: &Live) -> store::WatchJSON {
    let (power, log) = power::to_json(&g.power);
    let net = net::to_json(&g.net);
    let (startup, startup_new) = startup::to_json(&g.startup);
    store::WatchJSON {
        power,
        log,
        net,
        startup,
        startup_new,
    }
}

fn sample() -> (
    Vec<(String, u64, u64)>,
    Vec<(String, u64, u64)>,
    Vec<(String, String)>,
) {
    #[cfg(windows)]
    {
        platform::sample()
    }
    #[cfg(not(windows))]
    {
        (Vec::new(), Vec::new(), Vec::new())
    }
}

fn unix_now() -> i64 {
    #[cfg(windows)]
    {
        platform::unix_now()
    }
    #[cfg(not(windows))]
    {
        std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_secs() as i64)
            .unwrap_or(0)
    }
}

fn clock(now: i64) -> (String, i64) {
    #[cfg(windows)]
    {
        let _ = now;
        platform::local_today()
    }
    #[cfg(not(windows))]
    {
        let midnight = now.div_euclid(86400) * 86400;
        ("1970-01-01".into(), midnight)
    }
}

/// Останавливает поток и дожидается его, не отпуская слот: параллельный init
/// не запустит второй поток, пока этот не выйдет.
fn stop_worker() {
    let g = gate();
    let mut slot = g.join.lock().unwrap_or_else(|e| e.into_inner());
    g.gen.fetch_add(1, Ordering::SeqCst);
    join_worker(&g.stop, &mut slot);
}

fn worker(gen: u32) {
    loop {
        if gate().stop.load(Ordering::SeqCst) || gate().gen.load(Ordering::SeqCst) != gen {
            break;
        }
        poll_once();
        for _ in 0..20 {
            if gate().stop.load(Ordering::SeqCst) || gate().gen.load(Ordering::SeqCst) != gen {
                return;
            }
            std::thread::sleep(std::time::Duration::from_millis(250));
        }
    }
}

fn wide_to_string(p: *const u16) -> String {
    if p.is_null() {
        return String::new();
    }
    unsafe {
        let mut n = 0;
        while *p.add(n) != 0 && n < 4096 {
            n += 1;
        }
        String::from_utf16_lossy(std::slice::from_raw_parts(p, n))
    }
}

fn act(mac: &str, known: bool) {
    if mac.is_empty() {
        return;
    }
    let now = unix_now();
    let mut g = lock_live();
    if known {
        mark_known(&mut g.store, mac);
    } else {
        hide_device(&mut g.store, mac);
    }
    let m = lan::norm_mac(mac);
    if m.is_empty() {
        return;
    }
    if known {
        if let Some(d) = g.devices.iter_mut().find(|d| d.mac == m) {
            d.status = "known".into();
        }
    } else {
        g.devices.retain(|d| d.mac != m);
    }
    let watch = watch_of(&g);
    g.snap = snapshot_json(
        &g.store, &g.devices, now, g.midnight, g.cam, g.mic, "", &watch,
    );
    persist(&mut g);
}

/// Поколение C ABI. Свет.exe грузит модуль только если здесь 1.
/// Номер 1.3.0 — это [`FILE_VER`] в JSON-снимке, а не это число.
#[no_mangle]
pub extern "system" fn svetguard_version() -> u32 {
    API
}

#[no_mangle]
pub extern "system" fn svetguard_init(dir: *const u16) -> i32 {
    let path = wide_to_string(dir);
    {
        let mut g = lock_live();
        if !path.is_empty() {
            g.dir = path.clone();
            g.store = store::load(&std::path::PathBuf::from(&path).join("guard_devices.json"));
            g.start_base =
                startup::load(&std::path::PathBuf::from(&path).join("guard_startup.json"));
        }
    }
    let g = gate();
    let mut slot = g.join.lock().unwrap_or_else(|e| e.into_inner());
    if slot.is_some() {
        return 1;
    }
    g.stop.store(false, Ordering::SeqCst);
    let gen = g.gen.fetch_add(1, Ordering::SeqCst) + 1;
    *slot = Some(std::thread::spawn(move || worker(gen)));
    1
}

#[no_mangle]
pub extern "system" fn svetguard_get_snapshot(buf: *mut u8, cap: i32) -> i32 {
    let snap = lock_live().snap.clone();
    let b = snap.into_bytes();
    let n = b.len() as i32;
    if buf.is_null() || cap < n {
        return n;
    }
    unsafe { std::ptr::copy_nonoverlapping(b.as_ptr(), buf, b.len()) };
    n
}

#[no_mangle]
pub extern "system" fn svetguard_mark_known(mac: *const u16) -> i32 {
    act(&wide_to_string(mac), true);
    1
}

#[no_mangle]
pub extern "system" fn svetguard_hide_device(mac: *const u16) -> i32 {
    act(&wide_to_string(mac), false);
    1
}

#[no_mangle]
pub extern "system" fn svetguard_shutdown() {
    stop_worker();
    let mut live = lock_live();
    persist(&mut live);
    // Отпустить строки и векторы до FreeLibrary: деструкторы DLL при выгрузке не бегут.
    *live = blank_live();
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::Arc;

    #[test]
    fn shutdown_joins_before_return() {
        let stop = Arc::new(AtomicBool::new(false));
        let done = Arc::new(AtomicBool::new(false));
        let s2 = stop.clone();
        let d2 = done.clone();
        let handle = std::thread::spawn(move || {
            while !s2.load(Ordering::SeqCst) {
                std::thread::sleep(std::time::Duration::from_millis(5));
            }
            d2.store(true, Ordering::SeqCst);
        });
        let mut handle = Some(handle);
        join_worker(&stop, &mut handle);
        assert!(
            done.load(Ordering::SeqCst),
            "поток должен завершиться до возврата"
        );
        assert!(handle.is_none());
    }

    #[test]
    fn reload_after_shutdown() {
        assert_eq!(svetguard_version(), 1);
        assert_eq!(svetguard_init(std::ptr::null()), 1);
        assert_eq!(svetguard_init(std::ptr::null()), 1);
        svetguard_shutdown();
        assert_eq!(svetguard_init(std::ptr::null()), 1);
        svetguard_shutdown();
        let n = svetguard_get_snapshot(std::ptr::null_mut(), 0);
        assert!(n > 20);
        let mut buf = vec![0u8; n as usize];
        let got = svetguard_get_snapshot(buf.as_mut_ptr(), n);
        assert_eq!(got, n);
        let snap = String::from_utf8(buf.clone()).expect("utf-8");
        assert!(snap.contains(&format!("\"version\":\"{}\"", FILE_VER)));
        assert!(snap.contains("\"api\":1"));
        let short = svetguard_get_snapshot(buf.as_mut_ptr(), n - 1);
        assert_eq!(short, n);
    }
}
