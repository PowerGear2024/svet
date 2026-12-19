#!/usr/bin/env bash
# Сборка виджета-монитора «Світло». Пример: ./build.sh "Монітор.exe"
set -e
cd "$(dirname "$0")"
out="${1:-Монітор.exe}"
go vet ./... 2>&1 | grep -v "possible misuse of unsafe.Pointer\|^#" || true
go build -trimpath -ldflags "-H windowsgui -s -w" -o "$out" .
echo "собрано: $out"
