#!/usr/bin/env bash
# Обновить встроенный интерфейс: scripts/update-site.sh <Wed_Star_Typing_Version> <New_MyLingoStar> [My_Lab_Star_GO]
# Третья папка пересобирает мобильное радио, проигрыватель, читалку и справочник по курсам; без неё берутся готовые из первой.
# Нужны Node.js и установленные зависимости (npm ci) в папках.
set -euo pipefail
web=$(cd "$1" && pwd); app=$(cd "$2" && pwd); here=$(cd "$(dirname "$0")/.." && pwd)
module="$web/frontend/public/mobile-module"
rm -rf "$module"
(cd "$app" && MSYS_NO_PATHCONV=1 MYLINGO_MODULE_BASE_URL=/mobile-module EXPO_PUBLIC_API_URL=/ CI=1 npx expo export --platform web --output-dir dist-module)
cp -r "$app/dist-module" "$module"
if [ -n "${3:-}" ]; then bash "$3/build-modules.sh" "$web/frontend/public"; fi
(cd "$web/frontend" && npm run build)
rm -rf "$here/internal/site/dist"
cp -r "$web/frontend/dist" "$here/internal/site/dist"
