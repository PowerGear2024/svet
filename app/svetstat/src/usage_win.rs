//! svetstat.dll — статистика использования ПК для программы «Свет». Формат и API — версия 2.
//!
//! Как считает:
//!   • Свой поток с очередью сообщений. Windows сама сообщает о смене активного окна
//!     (SetWinEventHook, EVENT_SYSTEM_FOREGROUND) — время до переключения точное, в миллисекундах.
//!     Раз в секунду — замер на случай, если окно то же, а сменился сайт или человек отошёл.
//!   • Время между замерами меряется монотонными часами (GetTickCount64). Разрыв больше
//!     5 секунд — компьютер спал, это время не засчитывается.
//!   • Простой: без мыши и клавиатуры дольше 3 минут время не идёт (видео и игры — 30 минут).
//!   • Путь процесса и название программы кешируются по окну — лишних запросов к системе нет.
//!
//! Что пишет в <папка>\usage\ГГГГ-ММ-ДД.tsv (строки, поля через табуляцию):
//!   вид  ключ  название  24 числа секунд по часам  категория  сколько раз переключались
//!   вид: a — программа, g — игра, s — сайт;  категория: g игры, v видео, c общение,
//!   w работа, b браузер, o другое.  Строка «#» — первое и последнее действие за день (минуты).
//! Заголовки окон не сохраняются — только названия программ и сайтов.

#![allow(non_snake_case, clippy::upper_case_acronyms)]

use std::collections::HashMap;
use std::ffi::c_void;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::Mutex;
use std::thread;

type HWND = *mut c_void;
type HANDLE = *mut c_void;
type BOOL = i32;

#[repr(C)]
#[derive(Default, Clone, Copy)]
struct RECT {
    left: i32,
    top: i32,
    right: i32,
    bottom: i32,
}

#[repr(C)]
struct MONITORINFO {
    cb: u32,
    rc_monitor: RECT,
    rc_work: RECT,
    flags: u32,
}

#[repr(C)]
struct LASTINPUTINFO {
    cb: u32,
    time: u32,
}

#[repr(C)]
#[derive(Default)]
struct SYSTEMTIME {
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
struct MSG {
    hwnd: HWND,
    message: u32,
    wparam: usize,
    lparam: isize,
    time: u32,
    pt: [i32; 2],
    private: u32,
}

type WinEventProc = unsafe extern "system" fn(HANDLE, u32, HWND, i32, i32, u32, u32);

#[link(name = "user32")]
extern "system" {
    fn GetForegroundWindow() -> HWND;
    fn GetWindowThreadProcessId(h: HWND, pid: *mut u32) -> u32;
    fn GetWindowRect(h: HWND, r: *mut RECT) -> BOOL;
    fn MonitorFromWindow(h: HWND, f: u32) -> HANDLE;
    fn GetMonitorInfoW(m: HANDLE, mi: *mut MONITORINFO) -> BOOL;
    fn GetLastInputInfo(li: *mut LASTINPUTINFO) -> BOOL;
    fn IsIconic(h: HWND) -> BOOL;
    fn EnumChildWindows(parent: HWND, f: unsafe extern "system" fn(HWND, isize) -> BOOL, l: isize) -> BOOL;
    fn SetWinEventHook(emin: u32, emax: u32, m: HANDLE, f: WinEventProc, pid: u32, tid: u32, flags: u32) -> HANDLE;
    fn UnhookWinEvent(h: HANDLE) -> BOOL;
    fn SetTimer(h: HWND, id: usize, ms: u32, f: *const c_void) -> usize;
    fn KillTimer(h: HWND, id: usize) -> BOOL;
    fn GetMessageW(m: *mut MSG, h: HWND, a: u32, b: u32) -> BOOL;
    fn DispatchMessageW(m: *const MSG) -> isize;
    fn PostThreadMessageW(tid: u32, msg: u32, w: usize, l: isize) -> BOOL;
    fn SendMessageTimeoutW(h: HWND, msg: u32, w: usize, l: isize, flags: u32, timeout: u32, result: *mut usize) -> isize;
}

#[link(name = "kernel32")]
extern "system" {
    fn OpenProcess(access: u32, inherit: BOOL, pid: u32) -> HANDLE;
    fn CloseHandle(h: HANDLE) -> BOOL;
    fn QueryFullProcessImageNameW(h: HANDLE, flags: u32, s: *mut u16, n: *mut u32) -> BOOL;
    fn GetTickCount() -> u32;
    fn GetTickCount64() -> u64;
    fn GetLocalTime(t: *mut SYSTEMTIME);
    fn GetCurrentThreadId() -> u32;
    fn CreateEventW(attr: *mut c_void, manual: BOOL, initial: BOOL, name: *const u16) -> HANDLE;
    fn SetEvent(h: HANDLE) -> BOOL;
    fn ResetEvent(h: HANDLE) -> BOOL;
    fn WaitForSingleObject(h: HANDLE, ms: u32) -> u32;
}

#[link(name = "version")]
extern "system" {
    fn GetFileVersionInfoSizeW(f: *const u16, h: *mut u32) -> u32;
    fn GetFileVersionInfoW(f: *const u16, h: u32, n: u32, d: *mut c_void) -> BOOL;
    fn VerQueryValueW(b: *const c_void, sub: *const u16, out: *mut *mut c_void, n: *mut u32) -> BOOL;
}

const PROCESS_QUERY_LIMITED_INFORMATION: u32 = 0x1000;
const EVENT_SYSTEM_FOREGROUND: u32 = 3;
const WM_TIMER: u32 = 0x0113;
const WM_QUIT: u32 = 0x0012;
const WM_GETTEXT: u32 = 0x000D;
const WM_APP_FLUSH: u32 = 0x8000 + 7;
const WM_APP_STOP: u32 = 0x8000 + 8;
const SMTO_ABORTIFHUNG: u32 = 0x0002;
const MAX_GAP_MS: u64 = 5000; // больше — компьютер спал или поток стоял: не засчитываем

// ---------- данные ----------

#[derive(Clone)]
struct Entry {
    kind: char,
    name: String,
    cat: char,
    ms: [u64; 24],
    acts: u32,
}

/// Что сейчас на экране (кеш по окну).
#[derive(Clone, Default)]
struct Fg {
    hwnd: usize,
    pid: u32,
    exe: String,
    path: String,
    browser: bool,
    game: bool,
    player: bool,
    site: Option<(&'static str, char)>, // сайт и его категория
    skip: bool,
}

struct State {
    dir: PathBuf,
    day: String,
    items: HashMap<(char, String), Entry>,
    names: HashMap<String, String>, // путь .exe → название из свойств файла
    first: i32,                     // первое и последнее действие за день, минуты (−1 — не было)
    last: i32,
    dirty: bool,
    fg: Fg,
    last_tick: u64,
    last_exe: String,
    since_save: u64,
}

static STATE: Mutex<Option<State>> = Mutex::new(None);
static THREAD: AtomicU32 = AtomicU32::new(0); // id потока счёта (0 — не запущен)
static GEN: AtomicU32 = AtomicU32::new(0); // поколение: поток от прошлого запуска уже ничего не пишет
static STOP: AtomicU32 = AtomicU32::new(0); // 1 — поток должен выйти
static JOIN: Mutex<Option<thread::JoinHandle<()>>> = Mutex::new(None);
static FLUSH_EV: std::sync::atomic::AtomicPtr<c_void> = std::sync::atomic::AtomicPtr::new(std::ptr::null_mut());

fn state_lock() -> std::sync::MutexGuard<'static, Option<State>> {
    STATE.lock().unwrap_or_else(|e| e.into_inner())
}

thread_local! {
    static MY_GEN: std::cell::Cell<u32> = const { std::cell::Cell::new(0) };
}

fn wide(s: &str) -> Vec<u16> {
    s.encode_utf16().chain(std::iter::once(0)).collect()
}

fn local() -> SYSTEMTIME {
    let mut t = SYSTEMTIME::default();
    unsafe { GetLocalTime(&mut t) };
    t
}

fn day_key(t: &SYSTEMTIME) -> String {
    format!("{:04}-{:02}-{:02}", t.year, t.month, t.day)
}

fn file_for(dir: &PathBuf, day: &str) -> PathBuf {
    dir.join("usage").join(format!("{day}.tsv"))
}

fn load_day(st: &mut State) {
    st.items.clear();
    st.first = -1;
    st.last = -1;
    let text = match crate::seal::read_store(&file_for(&st.dir, &st.day), crate::seal::Kind::Tsv) {
        crate::seal::Read::Data { bytes, .. } => String::from_utf8_lossy(&bytes).into_owned(),
        _ => return,
    };
    for line in text.lines() {
        let f: Vec<&str> = line.split('\t').collect();
        if f.first() == Some(&"#") && f.len() >= 3 {
            st.first = f[1].parse().unwrap_or(-1);
            st.last = f[2].parse().unwrap_or(-1);
            continue;
        }
        if f.len() < 4 {
            continue;
        }
        let mut kind = f[0].chars().next().unwrap_or('a');
        let mut cat = f.get(4).and_then(|s| s.chars().next()).unwrap_or('o');
        if kind == 'g' && NOT_GAMES.contains(&f[1]) {
            kind = 'a'; // раньше ошибочно приняли за игру (например, «Ножницы» во весь экран)
            cat = 'o';
        }
        let mut ms = [0u64; 24];
        for (i, v) in f[3].split(',').take(24).enumerate() {
            ms[i] = v.parse::<u64>().unwrap_or(0) * 1000;
        }
        let acts = f.get(5).and_then(|s| s.parse().ok()).unwrap_or(0);
        let e = st.items.entry((kind, f[1].to_string())).or_insert(Entry { kind, name: f[2].to_string(), cat, ms: [0; 24], acts: 0 });
        for i in 0..24 {
            e.ms[i] += ms[i];
        }
        e.acts += acts;
    }
}

fn save(st: &mut State) {
    if !st.dirty {
        return;
    }
    let dir = st.dir.join("usage");
    let _ = fs::create_dir_all(&dir);
    let clean = |s: &str| s.replace(['\t', '\n', '\r'], " ");
    let mut out = format!("#\t{}\t{}\n", st.first, st.last);
    for ((_, key), e) in &st.items {
        let hs: Vec<String> = e.ms.iter().map(|m| (m / 1000).to_string()).collect();
        out.push_str(&format!("{}\t{}\t{}\t{}\t{}\t{}\n", e.kind, clean(key), clean(&e.name), hs.join(","), e.cat, e.acts));
    }
    let path = file_for(&st.dir, &st.day);
    if crate::seal::write_store(&path, out.as_bytes()) {
        st.dirty = false;
    }
}

// ---------- что за окно ----------

/// Имена, которых нет в свойствах файла (приложения из Microsoft Store и т. п.).
const NICE: &[(&str, &str)] = &[
    ("whatsapp.root.exe", "WhatsApp"), ("whatsapp.exe", "WhatsApp"), ("telegram.exe", "Telegram"), ("ms-teams.exe", "Microsoft Teams"),
    ("messenger.exe", "Messenger"), ("spotify.exe", "Spotify"), ("discord.exe", "Discord"),
    ("slack.exe", "Slack"), ("zoom.exe", "Zoom"), ("signal.exe", "Signal"), ("viber.exe", "Viber"), ("skype.exe", "Skype"),
    ("code.exe", "VS Code"), ("devenv.exe", "Visual Studio"), ("obsidian.exe", "Obsidian"), ("notion.exe", "Notion"),
    ("figma.exe", "Figma"), ("photoshop.exe", "Photoshop"), ("illustrator.exe", "Illustrator"), ("blender.exe", "Blender"),
    ("winword.exe", "Word"), ("excel.exe", "Excel"), ("powerpnt.exe", "PowerPoint"), ("outlook.exe", "Outlook"), ("onenote.exe", "OneNote"),
    ("acrord32.exe", "Acrobat Reader"), ("acrobat.exe", "Acrobat"), ("notepad++.exe", "Notepad++"), ("steam.exe", "Steam"),
];

fn describe(path: &str) -> String {
    let exe = path.rsplit('\\').next().unwrap_or(path).to_lowercase();
    if let Some((_, n)) = NICE.iter().find(|(e, _)| *e == exe) {
        return n.to_string();
    }
    let stem = path.rsplit('\\').next().unwrap_or(path);
    let stem = stem.strip_suffix(".exe").or_else(|| stem.strip_suffix(".EXE")).unwrap_or(stem);
    let fallback = {
        let mut c = stem.chars();
        match c.next() {
            Some(f) => f.to_uppercase().collect::<String>() + c.as_str(),
            None => String::new(),
        }
    };
    unsafe {
        let w = wide(path);
        let mut h = 0u32;
        let n = GetFileVersionInfoSizeW(w.as_ptr(), &mut h);
        if n == 0 {
            return fallback;
        }
        let mut buf = vec![0u8; n as usize];
        if GetFileVersionInfoW(w.as_ptr(), 0, n, buf.as_mut_ptr() as *mut c_void) == 0 {
            return fallback;
        }
        let mut p: *mut c_void = std::ptr::null_mut();
        let mut len = 0u32;
        let mut lang = (0x0409u16, 0x04B0u16);
        if VerQueryValueW(buf.as_ptr() as _, wide("\\VarFileInfo\\Translation").as_ptr(), &mut p, &mut len) != 0 && len >= 4 {
            let t = p as *const u16;
            lang = (*t, *t.add(1));
        }
        for field in ["FileDescription", "ProductName"] {
            let sub = format!("\\StringFileInfo\\{:04x}{:04x}\\{field}", lang.0, lang.1);
            if VerQueryValueW(buf.as_ptr() as _, wide(&sub).as_ptr(), &mut p, &mut len) != 0 && len > 1 {
                let s = std::slice::from_raw_parts(p as *const u16, (len - 1) as usize);
                let d = String::from_utf16_lossy(s).trim().to_string();
                if !d.is_empty() && d.chars().count() <= 40 {
                    return d;
                }
            }
        }
    }
    fallback
}

const BROWSERS: &[&str] = &[
    "chrome.exe", "msedge.exe", "firefox.exe", "opera.exe", "brave.exe", "browser.exe", "vivaldi.exe", "arc.exe", "yandex.exe", "librewolf.exe",
];
const PLAYERS: &[&str] = &[
    "vlc.exe", "mpc-hc64.exe", "mpc-hc.exe", "mpc-be64.exe", "potplayermini64.exe", "potplayer.exe", "mpv.exe", "wmplayer.exe",
    "video.ui.exe", "microsoft.media.player.exe", "spotify.exe", "aimp.exe",
];
const NOT_GAMES: &[&str] = &[
    "explorer.exe", "applicationframehost.exe", "powerpnt.exe", "code.exe", "devenv.exe", "obs64.exe", "searchhost.exe",
    "startmenuexperiencehost.exe", "shellexperiencehost.exe", "textinputhost.exe", "mstsc.exe", "photos.exe",
    "snippingtool.exe", "screenclippinghost.exe", "sharex.exe", "lightshot.exe", "greenshot.exe", "taskmgr.exe",
    "vmware.exe", "vmplayer.exe", "virtualboxvm.exe", "mmc.exe", "magnify.exe",
];
const GAME_DIRS: &[&str] = &[
    "\\steamapps\\common\\", "\\epic games\\", "\\riot games\\", "\\gog games\\", "\\gog galaxy\\games\\", "\\xboxgames\\",
    "\\ubisoft game launcher\\games\\", "\\ea games\\", "\\battle.net\\", "\\wargaming.net\\", "\\games\\", "\\windowsapps\\microsoft.minecraft",
];
const CHAT_APPS: &[&str] = &["whatsapp.root.exe", "messenger.exe", "telegram.exe", "discord.exe", "viber.exe", "whatsapp.exe", "zoom.exe", "ms-teams.exe", "teams.exe", "skype.exe", "slack.exe", "signal.exe"];
const WORK_APPS: &[&str] = &[
    "winword.exe", "excel.exe", "powerpnt.exe", "onenote.exe", "outlook.exe", "code.exe", "devenv.exe", "idea64.exe", "pycharm64.exe",
    "notepad++.exe", "acrord32.exe", "acrobat.exe", "photoshop.exe", "figma.exe", "blender.exe", "soffice.bin", "obsidian.exe", "notion.exe",
    "windowsterminal.exe", "powershell.exe", "cmd.exe", "rider64.exe", "goland64.exe", "webstorm64.exe", "illustrator.exe", "afterfx.exe", "premiere pro.exe",
];
/// Сайты по заголовку вкладки: (что ищем, как назвать, категория).
const SITES: &[(&str, &str, char)] = &[
    ("youtube", "YouTube", 'v'), ("tiktok", "TikTok", 'v'), ("netflix", "Netflix", 'v'), ("twitch", "Twitch", 'v'),
    ("megogo", "MEGOGO", 'v'), ("kinopoisk", "Кинопоиск", 'v'), ("rezka", "HDrezka", 'v'), ("sweet.tv", "SWEET.TV", 'v'),
    ("spotify", "Spotify", 'v'), ("soundcloud", "SoundCloud", 'v'),
    ("instagram", "Instagram", 'c'), ("facebook", "Facebook", 'c'), ("telegram", "Telegram", 'c'), ("whatsapp", "WhatsApp", 'c'),
    ("discord", "Discord", 'c'), ("reddit", "Reddit", 'c'), (" / x", "X", 'c'), ("threads", "Threads", 'c'), ("viber", "Viber", 'c'),
    ("gmail", "Gmail", 'w'), ("outlook", "Outlook", 'w'), ("chatgpt", "ChatGPT", 'w'), ("claude", "Claude", 'w'), ("gemini", "Gemini", 'w'),
    ("google docs", "Google Docs", 'w'), ("документи google", "Google Docs", 'w'), ("google sheets", "Google Sheets", 'w'),
    ("таблиці google", "Google Sheets", 'w'), ("github", "GitHub", 'w'), ("stack overflow", "Stack Overflow", 'w'), ("notion", "Notion", 'w'),
    ("wikipedia", "Wikipedia", 'o'), ("вікіпедія", "Wikipedia", 'o'), ("википедия", "Wikipedia", 'o'),
    ("rozetka", "Rozetka", 'o'), ("olx", "OLX", 'o'), ("prom.ua", "Prom", 'o'), ("aliexpress", "AliExpress", 'o'),
    ("приватбанк", "Приват24", 'o'), ("privat24", "Приват24", 'o'), ("monobank", "monobank", 'o'),
    ("google maps", "Google Maps", 'o'), ("google карти", "Google Maps", 'o'),
    ("linkedin", "LinkedIn", 'w'), ("trello", "Trello", 'w'), ("jira", "Jira", 'w'), ("figma", "Figma", 'w'),
    ("deepseek", "DeepSeek", 'w'), ("perplexity", "Perplexity", 'w'), ("google drive", "Google Drive", 'w'), ("google диск", "Google Drive", 'w'),
    ("coursera", "Coursera", 'w'), ("udemy", "Udemy", 'w'), ("prometheus", "Prometheus", 'w'),
    ("pinterest", "Pinterest", 'c'), ("twitter", "X", 'c'), ("snapchat", "Snapchat", 'c'),
    ("amazon", "Amazon", 'o'), ("ebay", "eBay", 'o'), ("epicentr", "Епіцентр", 'o'), ("нова пошта", "Нова пошта", 'o'), ("nova poshta", "Нова пошта", 'o'),
    ("дія", "Дія", 'o'), ("diia", "Дія", 'o'), ("google translate", "Google Перекладач", 'o'), ("google перекладач", "Google Перекладач", 'o'),
    ("booking", "Booking", 'o'), ("duolingo", "Duolingo", 'o'),
];

fn fullscreen(h: HWND) -> bool {
    unsafe {
        let mut r = RECT::default();
        if GetWindowRect(h, &mut r) == 0 {
            return false;
        }
        let mut mi = MONITORINFO { cb: std::mem::size_of::<MONITORINFO>() as u32, rc_monitor: RECT::default(), rc_work: RECT::default(), flags: 0 };
        if GetMonitorInfoW(MonitorFromWindow(h, 2), &mut mi) == 0 {
            return false;
        }
        let m = mi.rc_monitor;
        r.left <= m.left && r.top <= m.top && r.right >= m.right && r.bottom >= m.bottom
    }
}

fn idle_ms() -> u64 {
    let mut li = LASTINPUTINFO { cb: 8, time: 0 };
    unsafe {
        if GetLastInputInfo(&mut li) == 0 {
            return 0;
        }
        GetTickCount().wrapping_sub(li.time) as u64
    }
}

/// Заголовок окна. SendMessageTimeout, а не GetWindowText: поток интерфейса может
/// ждать этот же счёт (flush), и прямой SendMessage к его окну завис бы навсегда.
fn title_of(h: HWND) -> String {
    unsafe {
        let mut buf = [0u16; 512];
        let mut copied = 0usize;
        let ok = SendMessageTimeoutW(h, WM_GETTEXT, buf.len(), buf.as_mut_ptr() as isize, SMTO_ABORTIFHUNG, 50, &mut copied);
        if ok == 0 {
            return String::new();
        }
        let n = copied.min(buf.len().saturating_sub(1));
        String::from_utf16_lossy(&buf[..n]).to_lowercase()
    }
}

/// Приложения из Microsoft Store живут внутри окна ApplicationFrameHost:
/// настоящий процесс — у дочернего окна с другим pid.
unsafe extern "system" fn find_uwp(h: HWND, l: isize) -> BOOL {
    let out = &mut *(l as *mut (u32, u32)); // (pid хозяина, найденный pid)
    let mut pid = 0u32;
    GetWindowThreadProcessId(h, &mut pid);
    if pid != 0 && pid != out.0 {
        out.1 = pid;
        return 0;
    }
    1
}

fn image_path(pid: u32) -> Option<String> {
    unsafe {
        let p = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid);
        if p.is_null() {
            return None;
        }
        let mut buf = [0u16; 1024];
        let mut n = buf.len() as u32;
        let ok = QueryFullProcessImageNameW(p, 0, buf.as_mut_ptr(), &mut n);
        CloseHandle(p);
        if ok == 0 {
            return None;
        }
        Some(String::from_utf16_lossy(&buf[..n as usize]))
    }
}

/// Узнать активное окно. Путь и признаки берём из кеша, если окно то же.
fn probe(prev: &Fg) -> Fg {
    let h = unsafe { GetForegroundWindow() };
    if h.is_null() || unsafe { IsIconic(h) } != 0 {
        return Fg { skip: true, ..Default::default() };
    }
    let mut pid = 0u32;
    unsafe { GetWindowThreadProcessId(h, &mut pid) };
    if let Some(p) = image_path(pid) {
        if p.to_lowercase().ends_with("\\applicationframehost.exe") {
            let mut st = (pid, 0u32);
            unsafe { EnumChildWindows(h, find_uwp, &mut st as *mut (u32, u32) as isize) };
            if st.1 != 0 {
                pid = st.1;
            }
        }
    }
    let mut fg = if prev.hwnd == h as usize && prev.pid == pid && !prev.path.is_empty() {
        prev.clone()
    } else {
        let Some(path) = image_path(pid) else {
            return Fg { skip: true, ..Default::default() };
        };
        let lower = path.to_lowercase();
        let exe = lower.rsplit('\\').next().unwrap_or(&lower).to_string();
        let browser = BROWSERS.contains(&exe.as_str());
        let player = PLAYERS.contains(&exe.as_str());
        // игра: из папки игр, или во весь экран — но не системная программа Windows
        let system = lower.starts_with("c:\\windows\\") || lower.contains("\\windowsapps\\microsoft.") && !lower.contains("minecraft");
        let game = !browser && !player && !NOT_GAMES.contains(&exe.as_str()) && !WORK_APPS.contains(&exe.as_str())
            && !CHAT_APPS.contains(&exe.as_str())
            && (GAME_DIRS.iter().any(|d| lower.contains(d)) || (!system && fullscreen(h)));
        let skip = matches!(exe.as_str(), "lockapp.exe" | "logonui.exe" | "screensaver.exe") || exe.starts_with("свет");
        Fg { hwnd: h as usize, pid, exe, path, browser, game, player, site: None, skip }
    };
    // сайт меняется без смены окна — заголовок браузера смотрим каждый раз
    fg.site = None;
    if fg.browser {
        let t = title_of(h);
        fg.site = SITES.iter().find(|(k, _, _)| t.contains(k)).map(|(_, n, c)| (*n, *c));
    }
    fg
}

fn app_cat(fg: &Fg) -> char {
    if fg.game {
        'g'
    } else if fg.player {
        'v'
    } else if fg.browser {
        'b'
    } else if CHAT_APPS.contains(&fg.exe.as_str()) {
        'c'
    } else if WORK_APPS.contains(&fg.exe.as_str()) {
        'w'
    } else {
        'o'
    }
}

/// Закрыть отрезок времени до «сейчас» и посмотреть, что на экране теперь.
/// Вызывать только с потока счёта: пока смотрим окна, замок отпущен, чтобы
/// GetWindowText/EnumChildWindows не упёрлись в поток интерфейса, который сам
/// ждёт этот замок.
fn tick(_switched: bool) {
    let mine = MY_GEN.with(|g| g.get());
    if mine != 0 && mine != GEN.load(Ordering::SeqCst) {
        return; // поток от прошлого запуска доживает последние миллисекунды
    }
    let now = unsafe { GetTickCount64() };
    let t = local();
    let day = day_key(&t);
    let hour = (t.hour as usize).min(23);
    let minute = t.hour as i32 * 60 + t.minute as i32;

    let (gap, fg, known_name, last_exe) = {
        let mut g = state_lock();
        let Some(st) = g.as_mut() else { return };
        let gap = now.saturating_sub(st.last_tick);
        st.last_tick = now;
        if st.day != day {
            save(st);
            st.day = day.clone();
            load_day(st);
        }
        let known = st.names.get(&st.fg.path).cloned();
        (gap, st.fg.clone(), known, st.last_exe.clone())
    };

    let count = !fg.skip && !fg.exe.is_empty() && gap > 0 && gap <= MAX_GAP_MS;
    let passive = fg.game || fg.player || fg.site.map(|s| s.1 == 'v').unwrap_or(false);
    let limit = if passive { 30 * 60_000 } else { 3 * 60_000 };
    let active = count && idle_ms() <= limit;
    let mut fresh_name = known_name;
    if active && fresh_name.is_none() && !fg.path.is_empty() {
        fresh_name = Some(describe(&fg.path));
    }
    let nf = probe(&fg);
    // имя новой программы — тоже вне замка: чтение версии файла не должно держать его
    let act_name = if !nf.skip && !nf.exe.is_empty() && nf.exe != last_exe {
        Some(describe(&nf.path))
    } else {
        None
    };

    let mut g = state_lock();
    let Some(st) = g.as_mut() else { return };
    if st.day != day {
        save(st);
        st.day = day;
        load_day(st);
    }
    if let Some(name) = fresh_name.clone() {
        st.names.insert(fg.path.clone(), name);
    }

    // отрезок с прошлого замера — тому, что было на экране
    if active {
        {
            let name = fresh_name.or_else(|| st.names.get(&fg.path).cloned()).unwrap_or_default();
            if !name.is_empty() {
                let kind = if fg.game { 'g' } else { 'a' };
                let cat = app_cat(&fg);
                let e = st.items.entry((kind, fg.exe.clone())).or_insert(Entry { kind, name: name.clone(), cat, ms: [0; 24], acts: 0 });
                e.ms[hour] += gap;
                e.cat = cat;
                e.name = name;
                if let Some((sname, scat)) = fg.site {
                    let e = st.items.entry(('s', sname.to_string())).or_insert(Entry { kind: 's', name: sname.to_string(), cat: scat, ms: [0; 24], acts: 0 });
                    e.ms[hour] += gap;
                }
                if st.first < 0 {
                    st.first = minute;
                }
                st.last = minute;
                st.dirty = true;
            }
        }
    }

    // что теперь на экране; переключение на другую программу — плюс одно открытие
    if !nf.skip && !nf.exe.is_empty() && nf.exe != last_exe {
        let kind = if nf.game { 'g' } else { 'a' };
        if let Some(e) = st.items.get_mut(&(kind, nf.exe.clone())) {
            e.acts += 1;
        } else if let Some(name) = act_name.clone() {
            st.names.insert(nf.path.clone(), name.clone());
            st.items.insert((kind, nf.exe.clone()), Entry { kind, name, cat: app_cat(&nf), ms: [0; 24], acts: 1 });
        }
        st.last_exe = nf.exe.clone();
        st.dirty = true;
    }
    st.fg = nf;

    st.since_save += gap.min(MAX_GAP_MS);
    if st.since_save >= 30_000 {
        st.since_save = 0;
        save(st);
    }
}

fn save_state() -> i32 {
    match state_lock().as_mut() {
        Some(st) => {
            save(st);
            1
        }
        None => 0,
    }
}

unsafe extern "system" fn on_foreground(_: HANDLE, _: u32, _: HWND, _: i32, _: i32, _: u32, _: u32) {
    tick(true); // точное время переключения — от Windows
}

// ---------- API ----------

/// Запуск: dir — папка данных (UTF-16 с нулём). 1 — запущено, 0 — уже работает или ошибка.
#[no_mangle]
pub unsafe extern "C" fn svet_usage_start(dir: *const u16) -> i32 {
    if dir.is_null() || THREAD.load(Ordering::SeqCst) != 0 {
        return 0;
    }
    let mut n = 0;
    while *dir.add(n) != 0 && n < 4096 {
        n += 1;
    }
    let dir = PathBuf::from(String::from_utf16_lossy(std::slice::from_raw_parts(dir, n)));
    let t = local();
    let mut st = State {
        dir, day: day_key(&t), items: HashMap::new(), names: HashMap::new(), first: -1, last: -1, dirty: false,
        fg: Fg::default(), last_tick: GetTickCount64(), last_exe: String::new(), since_save: 0,
    };
    load_day(&mut st);
    *state_lock() = Some(st);
    STOP.store(0, Ordering::SeqCst);
    if FLUSH_EV.load(Ordering::SeqCst).is_null() {
        let ev = CreateEventW(std::ptr::null_mut(), 0, 0, std::ptr::null());
        FLUSH_EV.store(ev, Ordering::SeqCst);
    }
    let flush_ev = FLUSH_EV.load(Ordering::SeqCst) as usize; // *mut не Send — несём как число
    let gen = GEN.fetch_add(1, Ordering::SeqCst) + 1;
    let (tx, rx) = std::sync::mpsc::channel();
    let handle = thread::spawn(move || {
        let flush_ev = flush_ev as HANDLE;
        MY_GEN.with(|g| g.set(gen));
        let tid = GetCurrentThreadId();
        let hook = SetWinEventHook(EVENT_SYSTEM_FOREGROUND, EVENT_SYSTEM_FOREGROUND, std::ptr::null_mut(), on_foreground, 0, 0, 0);
        let timer = SetTimer(std::ptr::null_mut(), 0, 1000, std::ptr::null());
        let _ = tx.send(tid);
        tick(true);
        let mut m: MSG = std::mem::zeroed();
        loop {
            if STOP.load(Ordering::SeqCst) != 0 {
                break;
            }
            let r = GetMessageW(&mut m, std::ptr::null_mut(), 0, 0);
            if r <= 0 {
                break; // WM_QUIT или ошибка
            }
            if STOP.load(Ordering::SeqCst) != 0 {
                break;
            }
            match m.message {
                WM_TIMER => tick(false),
                WM_APP_FLUSH => {
                    tick(false);
                    save_state();
                    if !flush_ev.is_null() {
                        SetEvent(flush_ev);
                    }
                }
                WM_APP_STOP | WM_QUIT => break,
                _ => {
                    DispatchMessageW(&m);
                }
            }
        }
        tick(false); // досчитать отрезок до остановки
        if let Some(mut st) = state_lock().take() {
            save(&mut st);
        }
        KillTimer(std::ptr::null_mut(), timer);
        if !hook.is_null() {
            UnhookWinEvent(hook);
        }
        if !flush_ev.is_null() {
            SetEvent(flush_ev); // разбудить flush, если он ждал и поток уже уходит
        }
    });
    *JOIN.lock().unwrap_or_else(|e| e.into_inner()) = Some(handle);
    match rx.recv_timeout(std::time::Duration::from_secs(3)) {
        Ok(tid) => {
            THREAD.store(tid, Ordering::SeqCst);
            1
        }
        Err(_) => {
            STOP.store(1, Ordering::SeqCst);
            if let Some(h) = JOIN.lock().unwrap_or_else(|e| e.into_inner()).take() {
                let _ = h.join();
            }
            state_lock().take();
            0
        }
    }
}

/// Записать накопленное на диск (перед тем как окно читает файлы).
/// С потока интерфейса не зовём WinAPI окон сами: просим поток счёта досчитать
/// и записать, и ждём его. Иначе заголовок окна «Света» и замок взаимно ждут друг друга.
#[no_mangle]
pub extern "C" fn svet_usage_flush() -> i32 {
    let tid = THREAD.load(Ordering::SeqCst);
    if tid == 0 {
        return save_state();
    }
    if unsafe { GetCurrentThreadId() } == tid {
        tick(false);
        return save_state();
    }
    let ev = FLUSH_EV.load(Ordering::SeqCst);
    if ev.is_null() {
        return save_state();
    }
    unsafe {
        ResetEvent(ev); // до Post, иначе поток успеет сигналить в уже сброшенное событие
        if PostThreadMessageW(tid, WM_APP_FLUSH, 0, 0) == 0 {
            return save_state();
        }
        WaitForSingleObject(ev, 2000);
    }
    1
}

/// Остановить счёт и сохранить. Не возвращается, пока поток счёта не вышел:
/// сразу после этого программу можно выгрузить из памяти (FreeLibrary).
#[no_mangle]
pub extern "C" fn svet_usage_stop() {
    let tid = THREAD.swap(0, Ordering::SeqCst);
    STOP.store(1, Ordering::SeqCst);
    if tid != 0 {
        unsafe { PostThreadMessageW(tid, WM_APP_STOP, 0, 0) };
    }
    if let Some(h) = JOIN.lock().unwrap_or_else(|e| e.into_inner()).take() {
        let _ = h.join();
    }
    GEN.fetch_add(1, Ordering::SeqCst);
    STOP.store(0, Ordering::SeqCst);
    if let Some(mut st) = state_lock().take() {
        save(&mut st);
    }
}

/// Версия формата данных и API. Файл в свойствах DLL — 2.10 (svetstat.rc);
/// номер API не поднимаем: уже выпущенный exe ждёт именно 2 и иначе
/// откажется загрузить отдельное обновление библиотеки.
#[no_mangle]
pub extern "C" fn svet_usage_version() -> u32 {
    2
}
