#!/usr/bin/env bash
# Установка и обновление на Ubuntu 24.04 и новее. Запуск от root:
#   DOMAIN=star.example.com bash install.sh
# Повторный запуск обновляет: берёт свежий код, делает копию базы, собирает и перезапускает.
# WEB_REF, STAMINA_REF, SERVER_REF — ветка или метка, если нужна не основная.
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "Нужны права root"; exit 1; }
HOME_DIR=/opt/startyping
GITHUB=https://github.com/Teslyar75

apt-get update -q
apt-get install -yq git curl ca-certificates python3-venv
id startyping >/dev/null 2>&1 || useradd --system --home "$HOME_DIR" --shell /usr/sbin/nologin startyping
mkdir -p "$HOME_DIR/data"

fetch() { # папка, репозиторий, ветка
  [ -d "$1/.git" ] || git clone -q --depth 1 "$GITHUB/$2.git" "$1"
  git -C "$1" fetch -q --depth 1 origin "${3:-HEAD}"
  git -C "$1" checkout -q --detach FETCH_HEAD
}
fetch "$HOME_DIR/server" Go_Web_Star_Typing "${SERVER_REF:-}"
fetch "$HOME_DIR/web" Wed_Star_Typing_Version "${WEB_REF:-}"
fetch "$HOME_DIR/stamina" My_Stamina "${STAMINA_REF:-}"

# Go и Node нужны только для сборки: берём с официальных сайтов в папку tools
arch=$(dpkg --print-architecture)
go_version=$(awk '$1=="go"{print $2}' "$HOME_DIR/server/go.mod")
if [ ! -x "$HOME_DIR/tools/go$go_version/bin/go" ]; then
  mkdir -p "$HOME_DIR/tools/go$go_version"
  curl -fsSL "https://go.dev/dl/go$go_version.linux-$arch.tar.gz" | tar -xz -C "$HOME_DIR/tools/go$go_version" --strip-components=1
fi
node_version=v22.12.0
if [ ! -x "$HOME_DIR/tools/node/bin/node" ]; then
  mkdir -p "$HOME_DIR/tools/node"
  curl -fsSL "https://nodejs.org/dist/$node_version/node-$node_version-linux-${arch/amd64/x64}.tar.gz" | tar -xz -C "$HOME_DIR/tools/node" --strip-components=1
fi
export PATH="$HOME_DIR/tools/go$go_version/bin:$HOME_DIR/tools/node/bin:$PATH"

(cd "$HOME_DIR/server" && CGO_ENABLED=0 go build -trimpath -o "$HOME_DIR/startyping.new" ./cmd/startyping)
[ -d "$HOME_DIR/web/backend/.venv" ] || python3 -m venv "$HOME_DIR/web/backend/.venv"
"$HOME_DIR/web/backend/.venv/bin/pip" install -q -r "$HOME_DIR/web/backend/requirements.txt"
(cd "$HOME_DIR/web/frontend" && npm ci --no-audit --no-fund && npm run build)

if [ ! -f "$HOME_DIR/startyping.env" ]; then
  { cat "$HOME_DIR/server/startyping.env.example"; echo; echo "DOMAIN=${DOMAIN:-}"; } > "$HOME_DIR/startyping.env"
fi
chown root:startyping "$HOME_DIR/startyping.env"
chmod 640 "$HOME_DIR/startyping.env" # здесь бывает пароль почты
chown -R startyping:startyping "$HOME_DIR/data"

mv "$HOME_DIR/startyping.new" "$HOME_DIR/startyping"
if [ -f "$HOME_DIR/data/star_typing.db" ]; then
  (cd "$HOME_DIR" && runuser -u startyping -- ./startyping backup)
fi
install -m 644 "$HOME_DIR/server/deploy/linux/startyping.service" /etc/systemd/system/startyping.service
systemctl daemon-reload
systemctl enable -q startyping
systemctl restart startyping
echo "Готово. Журнал: journalctl -u startyping -f"
