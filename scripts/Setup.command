#!/bin/bash
set -Eeuo pipefail
cd "$(dirname "$0")"
ROOT="$PWD"
APP='/Applications/Family Hub.app'
BASE="$HOME/Library/Application Support/Family Hub"
DIR="$BASE/updater"
AGENT="$HOME/Library/LaunchAgents/local.hub.updater.plist"
DOMAIN="gui/$(id -u)"
LOG="$HOME/Library/Logs/Hub-setup.log"
mkdir -p "$(dirname "$LOG")"
exec > >(tee "$LOG") 2>&1
trap 'rc=$?; echo "Ошибка настройки (строка $LINENO, код $rc). Журнал: $LOG"; exit "$rc"' ERR
[[ "$(uname -s)" == Darwin && "$(uname -m)" == x86_64 ]] || { echo 'Этот установщик предназначен для MacBook Intel.'; exit 1; }
[[ -f "$APP/Contents/MacOS/FamilyHub" && -f "$APP/Contents/MacOS/familyhub-engine" ]] || { echo 'Не найдена ранее установленная рабочая версия Family Hub в Программах.'; exit 1; }
for f in familyhub-engine hub-updater hub-manifest.json hub-manifest.sig public.pem repo.txt; do [[ -f "$ROOT/$f" ]] || { echo "Отсутствует $f"; exit 1; }; done
# Trust-on-first-use: bootstrap must come from the user's own published release or their M4.
/usr/bin/openssl dgst -sha256 -verify "$ROOT/public.pem" -signature "$ROOT/hub-manifest.sig" "$ROOT/hub-manifest.json"
expected="$(/usr/bin/sed -n 's/.*"updater_sha256":"\([0-9a-f]*\)".*/\1/p' "$ROOT/hub-manifest.json")"
actual="$(/usr/bin/shasum -a 256 "$ROOT/hub-updater" | awk '{print $1}')"
[[ ${#expected} == 64 && "$expected" == "$actual" ]] || { echo 'Проверка службы обновлений не пройдена.'; exit 1; }
repo="$(cat "$ROOT/repo.txt")"
[[ "$repo" =~ ^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$ ]] || { echo 'Некорректный репозиторий.'; exit 1; }
mkdir -p "$DIR" "$HOME/Library/LaunchAgents"
chmod 700 "$DIR"
if [[ -f "$DIR/public.pem" ]]; then cmp -s "$ROOT/public.pem" "$DIR/public.pem" || { echo 'Ключ обновлений изменился. Установка остановлена.'; exit 1; }; fi
if [[ -f "$DIR/repo.txt" ]]; then cmp -s "$ROOT/repo.txt" "$DIR/repo.txt" || { echo 'Репозиторий обновлений изменился. Установка остановлена.'; exit 1; }; fi
if /usr/bin/pgrep -f '^/Applications/Family Hub[.]app/Contents/MacOS/(FamilyHub|familyhub-engine)( |$)' >/dev/null; then echo 'Закройте Family Hub (Cmd+Q). Если скачиваются фильмы, дождитесь завершения. Затем повторите запуск Setup.command.'; exit 1; fi
/bin/launchctl bootout "$DOMAIN/local.hub.updater" >/dev/null 2>&1 || true
/bin/cp -X "$ROOT/public.pem" "$DIR/public.pem"
/bin/cp -X "$ROOT/repo.txt" "$DIR/repo.txt"
/bin/cp -X "$ROOT/hub-updater" "$DIR/hub-updater.new"
chmod 700 "$DIR/hub-updater.new"
/usr/bin/codesign --force --sign - "$DIR/hub-updater.new"
/usr/bin/codesign --verify --strict "$DIR/hub-updater.new"
/bin/mv -f "$DIR/hub-updater.new" "$DIR/hub-updater"
"$DIR/hub-updater" --install-local "$ROOT"
printf '%s\n' '1.2.18' > "$DIR/quiet-updater-v1.2.18"
chmod 600 "$DIR/quiet-updater-v1.2.18"
# Generate a plist using PlistBuddy rather than interpolating unescaped XML paths.
TMP="$(mktemp "$HOME/Library/LaunchAgents/.hub-updater.XXXXXX")"
trap 'rm -f "$TMP"' EXIT
printf '%s\n' '<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict/></plist>' > "$TMP"
/usr/libexec/PlistBuddy -c 'Add :Label string local.hub.updater' -c 'Add :ProgramArguments array' -c "Add :ProgramArguments:0 string $DIR/hub-updater" -c 'Add :RunAtLoad bool true' -c 'Add :StartInterval integer 10' -c "Add :StandardOutPath string $DIR/updater.log" -c "Add :StandardErrorPath string $DIR/updater.log" "$TMP"
/usr/bin/plutil -lint "$TMP"
/bin/mv "$TMP" "$AGENT"
/bin/launchctl bootstrap "$DOMAIN" "$AGENT"
/bin/launchctl print "$DOMAIN/local.hub.updater" >/dev/null
echo 'HUB SETUP OK — приложение и автоматические обновления настроены.'
/usr/bin/open -n -a "$APP"
