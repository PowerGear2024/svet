//! Камера и микрофон: приложение активно, пока LastUsedTimeStop == 0 и старт ненулевой.

pub fn is_active(start: u64, stop: u64) -> bool {
    stop == 0 && start > 0
}

pub fn filetime_unix(ft: u64) -> i64 {
    const EPOCH: u64 = 116444736000000000;
    if ft < EPOCH {
        return 0;
    }
    ((ft - EPOCH) / 10_000_000) as i64
}

/// Имя из ключа реестра: путь к exe или семейство пакета Microsoft.
pub fn friendly(key: &str) -> String {
    let key = key.trim();
    if key.is_empty() {
        return String::new();
    }
    if key.contains('\\') || key.contains('/') {
        let base = key.rsplit(['\\', '/']).next().unwrap_or(key);
        let stem = base.strip_suffix(".exe").or_else(|| base.strip_suffix(".EXE")).unwrap_or(base);
        return if stem.is_empty() { base.to_string() } else { stem.to_string() };
    }
    let base = key.split('_').next().unwrap_or(key);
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
    fn names() {
        assert_eq!(friendly(r"C:\Program Files\Zoom\bin\Zoom.exe"), "Zoom");
        assert_eq!(friendly("Microsoft.WindowsCamera_8wekyb3d8bbwe"), "Камера Windows");
        assert_eq!(friendly("MSTeams_8wekyb3d8bbwe"), "Teams");
        assert_eq!(filetime_unix(0), 0);
    }
}
