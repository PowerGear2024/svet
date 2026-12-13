//! svetstat.dll — статистика использования ПК для программы «Свет».
//! Формат файла и API — версия 2. Версия файла — 2.10 (svetstat.rc).
//! Дневные usage\ГГГГ-ММ-ДД.tsv на диске лежат в конверте SVETENC1.

mod seal;

#[cfg(windows)]
#[path = "usage_win.rs"]
mod usage_win;

#[cfg(not(windows))]
mod usage_stub {
    #[no_mangle]
    pub extern "C" fn svet_usage_version() -> u32 {
        2
    }

    /// Запуск счёта. На не-Windows сборке библиотека не считает — только тесты конверта.
    #[no_mangle]
    pub unsafe extern "C" fn svet_usage_start(_dir: *const u16) -> i32 {
        0
    }

    #[no_mangle]
    pub extern "C" fn svet_usage_flush() -> i32 {
        0
    }

    #[no_mangle]
    pub extern "C" fn svet_usage_stop() {}
}
