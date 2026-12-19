#!/usr/bin/env bash
# Сборка установщика «Свет» (один exe: Свет + модули + Монітор + значок).
#
# Значок и ресурс берутся из пакета app (boltart):
#   cd ../app && go run ./tools/genwidgetres
# он кладёт сюда rsrc_windows_amd64.syso и assets/svet.ico.
#
# payload/* — свежие бинарники рядом (не в git, кладём из app перед сборкой).
set -e
cd "$(dirname "$0")"

( cd ../app && go run ./tools/genwidgetres )

mkdir -p payload
cp ../app/Свет.exe        payload/Svet.exe
cp ../app/svetstat.dll    payload/svetstat.dll
cp ../app/svetalert.dll   payload/svetalert.dll
cp ../app/svetguard.dll   payload/svetguard.dll
cp ../app/svetprotect.dll payload/svetprotect.dll
cp ../app/Монітор.exe     payload/Monitor.exe

go build -trimpath -ldflags "-H windowsgui -s -w" -o "Свет-Setup.exe" .
echo "готово: Свет-Setup.exe"
