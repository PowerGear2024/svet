// Свойства файла (вкладка «Подробно»): описание и версия 1.0.0 из svetprotect.rc.
use std::path::PathBuf;
use std::process::Command;

fn main() {
    let target = std::env::var("TARGET").unwrap_or_default();
    if !target.contains("windows") {
        return;
    }
    println!("cargo:rerun-if-changed=svetprotect.rc");
    println!("cargo:rerun-if-env-changed=WINDRES");
    let out = PathBuf::from(std::env::var("OUT_DIR").unwrap()).join("svetprotect.res");
    let kits = PathBuf::from(r"C:\Program Files (x86)\Windows Kits\10\bin");
    let mut rcs: Vec<PathBuf> = std::fs::read_dir(&kits)
        .map(|d| d.flatten().map(|e| e.path().join(r"x64\rc.exe")).filter(|p| p.exists()).collect())
        .unwrap_or_default();
    rcs.sort();
    if let Some(rc) = rcs.last() {
        let ok = Command::new(rc).args(["/nologo", "/fo"]).arg(&out).arg("svetprotect.rc").status().map(|s| s.success()).unwrap_or(false);
        if ok {
            println!("cargo:rustc-link-arg={}", out.display());
            return;
        }
    }
    let windres = std::env::var("WINDRES").unwrap_or_else(|_| "x86_64-w64-mingw32-windres".into());
    let ok = Command::new(&windres).args(["-O", "coff", "-o"]).arg(&out).arg("svetprotect.rc").status().map(|s| s.success()).unwrap_or(false);
    if ok {
        println!("cargo:rustc-link-arg={}", out.display());
        return;
    }
    println!("cargo:warning=rc.exe не найден — svetprotect.dll без описания в свойствах");
}
