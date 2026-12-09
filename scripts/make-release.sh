#!/bin/bash
# Arguments: version, engine, updater, private key, public key, owner/repo, output dir.
set -Eeuo pipefail
V="$1"; ENGINE="$2"; UPDATER="$3"; KEY="$4"; PUB="$5"; REPO="$6"; OUT="$7"
SCRIPTS="$(cd "$(dirname "$0")" && pwd)"
[[ "$V" =~ ^[0-9]{1,4}\.[0-9]{1,3}\.[0-9]{1,3}$ ]]
[[ "$REPO" =~ ^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$ ]]
mkdir -p "$OUT"
cp "$ENGINE" "$OUT/familyhub-engine"; chmod 755 "$OUT/familyhub-engine"
H=$(shasum -a 256 "$ENGINE" | awk '{print $1}')
U=$(shasum -a 256 "$UPDATER" | awk '{print $1}')
N=$(wc -c < "$ENGINE" | tr -d '[:space:]')
printf '{"version":"%s","sha256":"%s","size":%s,"updater_sha256":"%s"}\n' "$V" "$H" "$N" "$U" > "$OUT/hub-manifest.json"
openssl dgst -sha256 -sign "$KEY" -out "$OUT/hub-manifest.sig" "$OUT/hub-manifest.json"
openssl dgst -sha256 -verify "$PUB" -signature "$OUT/hub-manifest.sig" "$OUT/hub-manifest.json"
WORK=$(mktemp -d); trap 'rm -rf "$WORK"' EXIT
mkdir "$WORK/Hub-Setup"
cp "$OUT/"{familyhub-engine,hub-manifest.json,hub-manifest.sig} "$WORK/Hub-Setup/"
cp "$UPDATER" "$WORK/Hub-Setup/hub-updater"
cp "$PUB" "$WORK/Hub-Setup/public.pem"
printf '%s\n' "$REPO" > "$WORK/Hub-Setup/repo.txt"
cp "$SCRIPTS/Setup.command" "$WORK/Hub-Setup/"
chmod 755 "$WORK/Hub-Setup/"{Setup.command,hub-updater,familyhub-engine}
cat > "$WORK/Hub-Setup/START HERE.txt" <<'TXT'
Закройте Family Hub через Command+Q. Дождитесь окончания загрузок.
Откройте Setup.command правой кнопкой → Открыть. Не отключайте Gatekeeper.
Успех: HUB SETUP OK. Приложение откроется автоматически.
Сохраняются существующие фильмы, настройки и объекты входа (путь приложения не меняется).
Проверка релизов: каждые 20 минут (в режиме тестирования — каждые 10 секунд). В тестовом режиме установка без ожидания простоя, кроме просмотра и загрузок.
TXT
OUT=$(cd "$OUT" && pwd)
(cd "$WORK" && zip -q -r "$OUT/Hub-Setup.zip" Hub-Setup)
