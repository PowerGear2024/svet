// Свойства файла (вкладка «Подробно»): описание, версия, авторы — из svetstat.rc.
// Нужен rc.exe из Windows SDK; если его нет, библиотека соберётся без описания.
use std::path::PathBuf;
use std::process::Command;

fn main() {
    println!("cargo:rerun-if-changed=svetstat.rc");
    println!("cargo:rerun-if-env-changed=WINDRES");
    let out = PathBuf::from(std::env::var("OUT_DIR").unwrap()).join("svetstat.res");
    let kits = PathBuf::from(r"C:\Program Files (x86)\Windows Kits\10\bin");
    let mut rcs: Vec<PathBuf> = std::fs::read_dir(&kits)
        .map(|d| d.flatten().map(|e| e.path().join(r"x64\rc.exe")).filter(|p| p.exists()).collect())
        .unwrap_or_default();
    rcs.sort();
    if let Some(rc) = rcs.last() {
        let ok = Command::new(rc).args(["/nologo", "/fo"]).arg(&out).arg("svetstat.rc").status().map(|s| s.success()).unwrap_or(false);
        if ok {
            println!("cargo:rustc-link-arg={}", out.display());
            return;
        }
    }
    // кросс-сборка: windres из mingw понимает тот же .rc
    let windres = std::env::var("WINDRES").unwrap_or_else(|_| "x86_64-w64-mingw32-windres".into());
    let ok = Command::new(&windres).args(["-O", "coff", "-o"]).arg(&out).arg("svetstat.rc").status().map(|s| s.success()).unwrap_or(false);
    if ok {
        println!("cargo:rustc-link-arg={}", out.display());
        return;
    }
    println!("cargo:warning=rc.exe не найден — svetstat.dll без описания в свойствах");
}
