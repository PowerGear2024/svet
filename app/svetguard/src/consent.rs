#![cfg_attr(not(windows), allow(dead_code))]
//! Камера и микрофон: кто сейчас держит устройство, и как зовут программу.
//!
//! В реестре ConsentStore у Win32-программ (ветка NonPackaged) обратный слэш
//! пути записан символом `#`. LastUsedTimeStop == 0 при ненулевом старте значит
//! «ещё открыто», но упавший процесс часто оставляет именно такую пару.

/// FILETIME: 100-наносекундные интервалы.
pub const FT_SEC: u64 = 10_000_000;

pub fn is_active(start: u64, stop: u64) -> bool {
    stop == 0 && start > 0
}

/// Запись ещё живая, а не хвост упавшего процесса.
///
/// `running`: `Some` — найден ли exe в списке процессов (только пути Win32).
/// `None` — пакет UWP или список процессов недоступен: тогда отсекаем старт
/// до загрузки Windows и штамп из будущего.
pub fn is_current(start: u64, stop: u64, boot: u64, now: u64, running: Option<bool>) -> bool {
    if !is_active(start, stop) {
        return false;
    }
    // Старт раньше этой загрузки: процесс умер вместе с прошлой сессией
    // и не записал LastUsedTimeStop. 30 с — допуск на разницу часов.
    if boot > 0 && start.saturating_add(30 * FT_SEC) < boot {
        return false;
    }
    if now > 0 && start > now.saturating_add(120 * FT_SEC) {
        return false;
    }
    match running {
        Some(false) => false,
        Some(true) | None => true,
    }
}

pub fn filetime_unix(ft: u64) -> i64 {
    const EPOCH: u64 = 116444736000000000;
    if ft < EPOCH {
        return 0;
    }
    ((ft - EPOCH) / 10_000_000) as i64
}

/// В `ConsentStore\...\NonPackaged` обратный слэш записан как `#`.
pub fn nonpackaged_to_path(key: &str) -> String {
    let key = key.trim();
    if key.contains('#') {
        key.replace('#', "\\")
    } else {
        key.to_string()
    }
}

/// Имя exe в нижнем регистре, если ключ — путь Win32, а не семейство пакета UWP.
pub fn exe_file(key: &str) -> Option<String> {
    let path = nonpackaged_to_path(key);
    let base = path.rsplit(['\\', '/']).next().unwrap_or(path.as_str());
    if !base.to_ascii_lowercase().ends_with(".exe") {
        return None;
    }
    let name = base.to_lowercase();
    if name.is_empty() || name == ".exe" {
        return None;
    }
    Some(name)
}

fn strip_exe(base: &str) -> &str {
    if base.len() >= 4 && base.to_ascii_lowercase().ends_with(".exe") {
        return &base[..base.len() - 4];
    }
    base
}

/// Имя из ключа реестра: путь к exe (в том числе с `#`) или семейство пакета.
pub fn friendly(key: &str) -> String {
    let raw = key.trim();
    if raw.is_empty() {
        return String::new();
    }
    let path = nonpackaged_to_path(raw);
    let looks_path = path.contains('\\') || path.contains('/') || path.to_ascii_lowercase().ends_with(".exe");
    if looks_path {
        let base = path.rsplit(['\\', '/']).next().unwrap_or(path.as_str());
        let stem = strip_exe(base);
        return if stem.is_empty() { base.to_string() } else { stem.to_string() };
    }
    let base = path.split('!').next().unwrap_or(path.as_str());
    let base = base.split('_').next().unwrap_or(base);
    let short = base.rsplit('.').next().unwrap_or(base);
    match short {
        "WindowsCamera" | "WindowsCameraApp" => "Камера Windows".into(),
        "ShellExperienceHost" => "Windows".into(),
        "SkypeApp" => "Skype".into(),
        "Teams" | "MSTeams" => "Teams".into(),
        "Zoom" => "Zoom".into(),
        other => other.to_string(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn active_rule() {
        assert!(is_active(100, 0));
        assert!(!is_active(100, 200));
        assert!(!is_active(0, 0));
    }

    #[test]
    fn stale_stop_zero_is_not_in_use() {
        let boot = 1_000_000 * FT_SEC;
        let now = boot + 3_600 * FT_SEC;
        assert!(!is_current(boot - 31 * FT_SEC, 0, boot, now, Some(true)), "до загрузки");
        assert!(is_current(boot - 10 * FT_SEC, 0, boot, now, Some(true)), "допуск 30 с");
        assert!(!is_current(boot + FT_SEC, 0, boot, now, Some(false)), "процесс уже не жив");
        assert!(is_current(boot + FT_SEC, 0, boot, now, Some(true)));
        assert!(is_current(boot + FT_SEC, 0, boot, now, None), "UWP без списка процессов");
        assert!(!is_current(now + 121 * FT_SEC, 0, boot, now, None), "штамп из будущего");
        assert!(!is_current(boot + FT_SEC, boot + 2 * FT_SEC, boot, now, Some(true)));
        assert!(!is_current(0, 0, boot, now, None));
    }

    #[test]
    fn nonpackaged_paths_and_packages() {
        assert_eq!(
            nonpackaged_to_path(r"C:#Program Files#Zoom#bin#Zoom.exe"),
            r"C:\Program Files\Zoom\bin\Zoom.exe"
        );
        assert_eq!(friendly(r"C:#Program Files#Zoom#bin#Zoom.exe"), "Zoom");
        assert_eq!(friendly(r"C:#Program Files#Zoom#bin#Zoom.EXE"), "Zoom");
        assert_eq!(exe_file(r"C:#Program Files#Zoom#bin#Zoom.exe"), Some("zoom.exe".into()));
        let uk = "C:#Users#Іван#AppData#Local#Discord#Discord.exe";
        assert_eq!(friendly(uk), "Discord");
        assert_eq!(exe_file(uk), Some("discord.exe".into()));
        assert!(nonpackaged_to_path(uk).contains("Іван"));
        assert_eq!(friendly("chrome.exe"), "chrome");
        assert_eq!(exe_file("chrome.exe"), Some("chrome.exe".into()));
        assert_eq!(friendly(r"C:\Program Files\Zoom\bin\Zoom.exe"), "Zoom");
        assert_eq!(friendly("Microsoft.WindowsCamera_8wekyb3d8bbwe"), "Камера Windows");
        assert_eq!(friendly("Microsoft.WindowsCamera_8wekyb3d8bbwe!App"), "Камера Windows");
        assert_eq!(friendly("MSTeams_8wekyb3d8bbwe"), "Teams");
        assert_eq!(exe_file("Microsoft.WindowsCamera_8wekyb3d8bbwe"), None);
        assert_eq!(friendly(""), "");
        assert_eq!(filetime_unix(0), 0);
    }
}
