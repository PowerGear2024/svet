//! svetprotect.dll — защита программы «Свет». API версии 1.
//!
//! Делает три вещи, все — только на этом компьютере и только в пользу владельца:
//!   1. Автозапуск: держит ключ HKCU\…\Run = «"exe" --autostart» и снимает отметку
//!      «отключено» в StartupApproved\Run, если её кто-то поставил извне. Если
//!      пользователь сам выключил автозапуск (autostart=0) — ничего не трогает.
//!   2. Резервные копии: хранит копии exe и указанных файлов (DLL, настройки) в
//!      отдельной папке.
//!   3. Восстановление: если защищённый файл случайно удалили, кладёт его обратно
//!      из резервной копии. exe во время работы и так заблокирован Windows.
//!
//! Намеренно НЕ мешает пользователю: не возрождает программу после того, как её
//! осознанно удалили (exe при работе удалить нельзя, а когда программа выключена —
//! ничто не «воскрешает» её против воли). Зависания ловит не эта DLL, а сторож.
//!
//! Хост зовёт: svetprotect_version (== 1), svetprotect_arm(utf16 настройки),
//! svetprotect_tick() на каждом тике, svetprotect_snap(buf,len) для состояния,
//! svetprotect_shutdown(). Потоков не создаёт. При panic=abort код не паникует.

pub const API: u32 = 1;
pub const FILE_VER: &str = "1.2.0";

#[no_mangle]
pub extern "C" fn svetprotect_version() -> u32 {
    API
}

use std::sync::{Mutex, OnceLock};

#[derive(Default)]
struct Status {
    armed: bool,
    autostart_fixed: u32,
    task_fixed: u32,
    task_try_at: u32,
    restored: u32,
    backed_up: u32,
    ticks: u32,
    last_restored: String,
}

#[derive(Default)]
struct Cfg {
    exe: String,
    backup: String,
    autostart: bool,
    tasks: Vec<(String, String)>, // (имя задачи, путь к XML)
    files: Vec<String>,
    st: Status,
}

fn state() -> &'static Mutex<Cfg> {
    static S: OnceLock<Mutex<Cfg>> = OnceLock::new();
    S.get_or_init(|| Mutex::new(Cfg::default()))
}

fn lock() -> std::sync::MutexGuard<'static, Cfg> {
    match state().lock() {
        Ok(g) => g,
        Err(p) => p.into_inner(),
    }
}

/// Читает строку настроек (utf16, с нулём) в поля конфигурации.
/// Формат — строки «ключ=значение», перевод строки \n. Повторяемый ключ file=.
unsafe fn read_wide(ptr: *const u16) -> String {
    if ptr.is_null() {
        return String::new();
    }
    let mut n = 0usize;
    while *ptr.add(n) != 0 {
        n += 1;
        if n > 1 << 20 {
            break;
        }
    }
    let s = std::slice::from_raw_parts(ptr, n);
    String::from_utf16_lossy(s)
}

fn parse_cfg(text: &str, c: &mut Cfg) {
    c.exe.clear();
    c.backup.clear();
    c.autostart = false;
    c.tasks.clear();
    c.files.clear();
    for line in text.lines() {
        let line = line.trim();
        let Some((k, v)) = line.split_once('=') else { continue };
        let v = v.trim().to_string();
        match k.trim() {
            "exe" => c.exe = v,
            "backup" => c.backup = v,
            "autostart" => c.autostart = v == "1" || v.eq_ignore_ascii_case("true"),
            "task" => {
                // формат: имя|путь-к-xml
                if let Some((name, xml)) = v.split_once('|') {
                    let name = name.trim().to_string();
                    let xml = xml.trim().to_string();
                    if !name.is_empty() && !xml.is_empty() {
                        c.tasks.push((name, xml));
                    }
                }
            }
            "file" => {
                if !v.is_empty() {
                    c.files.push(v);
                }
            }
            _ => {}
        }
    }
}

/// svetprotect_arm — принять настройки и сделать первую резервную копию.
#[no_mangle]
pub unsafe extern "C" fn svetprotect_arm(cfg: *const u16) -> i32 {
    let text = read_wide(cfg);
    let mut c = lock();
    parse_cfg(&text, &mut c);
    c.st.armed = true;
    #[cfg(windows)]
    {
        plat::backup_all(&c);
    }
    1
}

/// svetprotect_tick — один проход защиты. Возвращает биты: 1 автозапуск поправлен,
/// 2 файл восстановлен, 4 обновлена резервная копия.
#[no_mangle]
pub extern "C" fn svetprotect_tick() -> i32 {
    let mut c = lock();
    if !c.st.armed {
        return 0;
    }
    c.st.ticks = c.st.ticks.wrapping_add(1);
    let mut bits = 0i32;
    #[cfg(windows)]
    {
        if plat::ensure_autostart(&c) {
            c.st.autostart_fixed = c.st.autostart_fixed.wrapping_add(1);
            bits |= 1;
        }
        // задачу Планировщика проверяем не каждый тик, а раз в ~15 — восстановление
        // удалённой задачи в пределах полуминуты, без лишних запусков schtasks.
        if c.st.task_try_at == 0 || c.st.ticks.wrapping_sub(c.st.task_try_at) >= 15 {
            c.st.task_try_at = c.st.ticks;
            let n = plat::ensure_tasks(&c);
            if n > 0 {
                c.st.task_fixed = c.st.task_fixed.wrapping_add(n);
                bits |= 8;
            }
        }
        let (restored, name) = plat::restore_missing(&c);
        if restored > 0 {
            c.st.restored = c.st.restored.wrapping_add(restored);
            c.st.last_restored = name;
            bits |= 2;
        }
        if plat::backup_all(&c) {
            c.st.backed_up = c.st.backed_up.wrapping_add(1);
            bits |= 4;
        }
    }
    #[cfg(not(windows))]
    {
        let _ = &c;
    }
    bits
}

fn json_escape(s: &str) -> String {
    let mut o = String::with_capacity(s.len() + 2);
    for ch in s.chars() {
        match ch {
            '"' => o.push_str("\\\""),
            '\\' => o.push_str("\\\\"),
            '\n' => o.push_str("\\n"),
            '\r' => o.push_str("\\r"),
            '\t' => o.push_str("\\t"),
            c if (c as u32) < 0x20 => o.push_str(&format!("\\u{:04x}", c as u32)),
            c => o.push(c),
        }
    }
    o
}

fn status_json(c: &Cfg) -> String {
    format!(
        "{{\"ok\":true,\"version\":\"{}\",\"armed\":{},\"autostart\":{},\"autostart_fixed\":{},\"task_fixed\":{},\"restored\":{},\"backed_up\":{},\"ticks\":{},\"files\":{},\"backup\":\"{}\",\"last_restored\":\"{}\"}}",
        FILE_VER,
        c.st.armed,
        c.autostart,
        c.st.autostart_fixed,
        c.st.task_fixed,
        c.st.restored,
        c.st.backed_up,
        c.st.ticks,
        c.files.len(),
        json_escape(&c.backup),
        json_escape(&c.st.last_restored),
    )
}

/// svetprotect_snap — состояние в JSON. Как у других модулей: первый вызов с
/// нулевым буфером (или малым) возвращает нужную длину, второй — заполняет.
#[no_mangle]
pub unsafe extern "C" fn svetprotect_snap(buf: *mut u8, cap: usize) -> usize {
    let c = lock();
    let js = status_json(&c);
    let bytes = js.as_bytes();
    if buf.is_null() || cap < bytes.len() {
        return bytes.len();
    }
    std::ptr::copy_nonoverlapping(bytes.as_ptr(), buf, bytes.len());
    bytes.len()
}

/// svetprotect_shutdown — потоков нет, просто снимаем флаг.
#[no_mangle]
pub extern "C" fn svetprotect_shutdown() {
    let mut c = lock();
    c.st.armed = false;
}

#[cfg(windows)]
mod plat {
    use super::Cfg;
    use std::ffi::c_void;
    use std::fs;
    use std::os::windows::process::CommandExt;
    use std::path::Path;
    use std::process::Command;

    // HKEY_CURRENT_USER = (ULONG_PTR)(LONG)0x80000001 — расширяем со знаком на x64.
    const HKEY_CURRENT_USER: usize = 0x80000001u32 as i32 as isize as usize;
    const HKEY_LOCAL_MACHINE: usize = 0x80000002u32 as i32 as isize as usize;
    const KEY_ALL_ACCESS: u32 = 0xF003F;
    const KEY_READ: u32 = 0x20019;
    const REG_SZ: u32 = 1;
    const REG_BINARY: u32 = 3;
    const ERROR_SUCCESS: u32 = 0;
    const CREATE_NO_WINDOW: u32 = 0x0800_0000;

    const RUN_KEY: &str = r"Software\Microsoft\Windows\CurrentVersion\Run";
    const APPROVED_KEY: &str =
        r"Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run";
    const RUN_NAME: &str = "SvetUzhgorod";

    #[link(name = "advapi32")]
    extern "system" {
        fn RegCreateKeyExW(
            key: usize,
            sub: *const u16,
            reserved: u32,
            class: *const u16,
            options: u32,
            sam: u32,
            sa: *const c_void,
            out: *mut usize,
            disp: *mut u32,
        ) -> u32;
        fn RegQueryValueExW(
            key: usize,
            name: *const u16,
            reserved: *mut u32,
            typ: *mut u32,
            data: *mut u8,
            len: *mut u32,
        ) -> u32;
        fn RegSetValueExW(
            key: usize,
            name: *const u16,
            reserved: u32,
            typ: u32,
            data: *const u8,
            len: u32,
        ) -> u32;
        fn RegCloseKey(key: usize) -> u32;
        fn RegOpenKeyExW(key: usize, sub: *const u16, opt: u32, sam: u32, out: *mut usize) -> u32;
    }

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    struct Key(usize);
    impl Drop for Key {
        fn drop(&mut self) {
            unsafe {
                RegCloseKey(self.0);
            }
        }
    }

    fn open_create(sub: &str) -> Option<Key> {
        let mut h: usize = 0;
        let r = unsafe {
            RegCreateKeyExW(
                HKEY_CURRENT_USER,
                wide(sub).as_ptr(),
                0,
                std::ptr::null(),
                0,
                KEY_ALL_ACCESS,
                std::ptr::null(),
                &mut h,
                std::ptr::null_mut(),
            )
        };
        if r == ERROR_SUCCESS {
            Some(Key(h))
        } else {
            None
        }
    }

    fn query_sz(k: &Key, name: &str) -> Option<String> {
        let wname = wide(name);
        let mut typ: u32 = 0;
        let mut len: u32 = 0;
        let r = unsafe {
            RegQueryValueExW(k.0, wname.as_ptr(), std::ptr::null_mut(), &mut typ, std::ptr::null_mut(), &mut len)
        };
        if r != ERROR_SUCCESS || typ != REG_SZ || len == 0 || len > 1 << 16 {
            return None;
        }
        let mut buf = vec![0u8; len as usize];
        let mut blen = len;
        let r = unsafe {
            RegQueryValueExW(k.0, wname.as_ptr(), std::ptr::null_mut(), &mut typ, buf.as_mut_ptr(), &mut blen)
        };
        if r != ERROR_SUCCESS {
            return None;
        }
        // байты → UTF-16 → строка, без хвостового нуля
        let u16s: Vec<u16> = buf[..blen as usize]
            .chunks_exact(2)
            .map(|c| u16::from_le_bytes([c[0], c[1]]))
            .collect();
        let mut s = String::from_utf16_lossy(&u16s);
        while s.ends_with('\0') {
            s.pop();
        }
        Some(s)
    }

    fn set_sz(k: &Key, name: &str, val: &str) -> bool {
        let data = wide(val);
        let bytes = unsafe {
            std::slice::from_raw_parts(data.as_ptr() as *const u8, data.len() * 2)
        };
        unsafe {
            RegSetValueExW(k.0, wide(name).as_ptr(), 0, REG_SZ, bytes.as_ptr(), bytes.len() as u32)
                == ERROR_SUCCESS
        }
    }

    // Первый байт отметки StartupApproved: чётный — включено, нечётный — отключено.
    fn query_first_byte(k: &Key, name: &str) -> Option<u8> {
        let wname = wide(name);
        let mut typ: u32 = 0;
        let mut len: u32 = 0;
        let r = unsafe {
            RegQueryValueExW(k.0, wname.as_ptr(), std::ptr::null_mut(), &mut typ, std::ptr::null_mut(), &mut len)
        };
        if r != ERROR_SUCCESS || typ != REG_BINARY || len == 0 || len > 256 {
            return None;
        }
        let mut buf = vec![0u8; len as usize];
        let mut blen = len;
        let r = unsafe {
            RegQueryValueExW(k.0, wname.as_ptr(), std::ptr::null_mut(), &mut typ, buf.as_mut_ptr(), &mut blen)
        };
        if r != ERROR_SUCCESS || blen == 0 {
            return None;
        }
        Some(buf[0])
    }

    fn set_enabled(k: &Key, name: &str) -> bool {
        let v = [0x02u8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0];
        unsafe {
            RegSetValueExW(k.0, wide(name).as_ptr(), 0, REG_BINARY, v.as_ptr(), v.len() as u32)
                == ERROR_SUCCESS
        }
    }

    /// Чинит автозапуск через Run-ключ — но только ПОЧИНКОЙ уже существующего
    /// значения, не создавая его заново. Основной способ теперь — задача
    /// Планировщика (ensure_task); при переходе на неё программа убирает Run-ключ,
    /// и воскрешать его здесь нельзя, иначе программа запускалась бы дважды.
    /// Если пользователь сам выключил автозапуск (autostart=0) — ничего не делаем.
    pub fn ensure_autostart(c: &Cfg) -> bool {
        if !c.autostart || c.exe.is_empty() {
            return false;
        }
        let mut fixed = false;
        let want = format!("\"{}\" --autostart", c.exe);
        if let Some(k) = open_create(RUN_KEY) {
            // Только если значение Run УЖЕ есть (используется запасной путь).
            if let Some(cur) = query_sz(&k, RUN_NAME) {
                if !cur.eq_ignore_ascii_case(&want) {
                    fixed |= set_sz(&k, RUN_NAME, &want);
                }
                if let Some(k2) = open_create(APPROVED_KEY) {
                    if let Some(b) = query_first_byte(&k2, RUN_NAME) {
                        if b & 1 == 1 {
                            fixed |= set_enabled(&k2, RUN_NAME);
                        }
                    }
                }
            }
        }
        fixed
    }

    /// Зарегистрирована ли задача в Планировщике (ветка Tree читается обычным
    /// пользователем — процесс не порождаем).
    fn task_registered(name: &str) -> bool {
        let sub = format!(
            r"SOFTWARE\Microsoft\Windows NT\CurrentVersion\Schedule\TaskCache\Tree\{}",
            name
        );
        let w = wide(&sub);
        let mut h: usize = 0;
        let r = unsafe { RegOpenKeyExW(HKEY_LOCAL_MACHINE, w.as_ptr(), 0, KEY_READ, &mut h) };
        if r == ERROR_SUCCESS {
            unsafe {
                RegCloseKey(h);
            }
            true
        } else {
            false
        }
    }

    /// Восстанавливает задачи Планировщика, удалённые извне. Создаёт каждую из того
    /// же XML, что пишет программа. Пропускает, если автозапуск выключен, нет
    /// шаблона или задача на месте. Возвращает число воссозданных задач.
    pub fn ensure_tasks(c: &Cfg) -> u32 {
        if !c.autostart {
            return 0;
        }
        let mut n = 0u32;
        for (name, xml) in &c.tasks {
            if name.is_empty() || xml.is_empty() {
                continue;
            }
            if !Path::new(xml).exists() {
                continue; // нет шаблона — нечем воссоздавать
            }
            if task_registered(name) {
                continue; // задача на месте
            }
            let ok = match Command::new("schtasks")
                .args(["/Create", "/TN", name, "/XML", xml, "/F"])
                .creation_flags(CREATE_NO_WINDOW)
                .output()
            {
                Ok(o) => o.status.success(),
                Err(_) => false,
            };
            if ok {
                n = n.wrapping_add(1);
            }
        }
        n
    }

    fn file_name(p: &str) -> Option<String> {
        Path::new(p).file_name().map(|s| s.to_string_lossy().to_string())
    }

    fn copy_atomic(src: &Path, dst: &Path) -> bool {
        if let Some(parent) = dst.parent() {
            let _ = fs::create_dir_all(parent);
        }
        let tmp = dst.with_extension("sp_tmp");
        if fs::copy(src, &tmp).is_err() {
            let _ = fs::remove_file(&tmp);
            return false;
        }
        if fs::rename(&tmp, dst).is_err() {
            let _ = fs::remove_file(&tmp);
            return false;
        }
        true
    }

    fn needs_copy(src: &Path, dst: &Path) -> bool {
        let sm = match fs::metadata(src) {
            Ok(m) => m,
            Err(_) => return false,
        };
        let dm = match fs::metadata(dst) {
            Ok(m) => m,
            Err(_) => return true, // копии ещё нет
        };
        if sm.len() != dm.len() {
            return true;
        }
        match (sm.modified(), dm.modified()) {
            (Ok(a), Ok(b)) => a > b,
            _ => false,
        }
    }

    /// Обновляет резервные копии exe и всех файлов. true — что-то копировали.
    pub fn backup_all(c: &Cfg) -> bool {
        if c.backup.is_empty() {
            return false;
        }
        let _ = fs::create_dir_all(&c.backup);
        let mut did = false;
        let mut all: Vec<&String> = Vec::new();
        if !c.exe.is_empty() {
            all.push(&c.exe);
        }
        all.extend(c.files.iter());
        for p in all {
            let Some(name) = file_name(p) else { continue };
            let src = Path::new(p);
            let dst = Path::new(&c.backup).join(&name);
            if src.exists() && needs_copy(src, &dst) {
                did |= copy_atomic(src, &dst);
            }
        }
        did
    }

    /// Возвращает копии удалённых файлов на место. НЕ трогает exe (при работе он
    /// заблокирован; когда программа выключена — эта DLL не работает). Возвращает
    /// (сколько восстановлено, имя последнего).
    pub fn restore_missing(c: &Cfg) -> (u32, String) {
        if c.backup.is_empty() {
            return (0, String::new());
        }
        let mut n = 0u32;
        let mut last = String::new();
        for p in &c.files {
            let Some(name) = file_name(p) else { continue };
            let live = Path::new(p);
            if live.exists() {
                continue;
            }
            let bak = Path::new(&c.backup).join(&name);
            if bak.exists() && copy_atomic(&bak, live) {
                n += 1;
                last = name;
            }
        }
        (n, last)
    }
}
