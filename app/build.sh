#!/usr/bin/env bash
# Сборка «Свет.exe». Вшивает SHA-256 библиотеки svetstat.dll в программу (dllhash.go),
# чтобы при запуске проверить скачанную библиотеку. DLL в exe не встраивается.
#   ./build.sh [выходной-файл]   (по умолчанию «Свет.exe»)
set -e
cd "$(dirname "$0")"
out="${1:-Свет.exe}"
if [ ! -f svetstat.dll ]; then
  echo "нет svetstat.dll — сначала: cd svetstat && cargo build --release && cp target/release/svetstat.dll .." >&2
  exit 1
fi
sha=$(sha256sum svetstat.dll | cut -d' ' -f1)
cat > dllhash.go <<GO
package main

// Контрольная сумма svetstat.dll, встроенная в программу при сборке (см. build.sh).
// По ней программа проверяет скачанную библиотеку: совпал SHA-256 — библиотека подлинная.
var dllSHA = "$sha"
GO
gofmt -w dllhash.go
go build -trimpath -ldflags "-H windowsgui -s -w" -o "$out" .
echo "собрано: $out (dll sha256 ${sha:0:16}…)"
