#!/usr/bin/env bash
# install.sh — установка Hysteria2 Web Panel на Linux VPS.
# При конфликте портов предлагает свободный порт через /dev/tty.
#
# Переменные окружения (все опциональны для главной панели):
#   PANEL_ROLE           — роль: main_node1 / node1 / node2 / main  (по умолч.: main_node1)
#   PANEL_HTTP_ADDR      — адрес HTTP панели                         (по умолч.: 127.0.0.1:8080)
#   PANEL_PUBLIC_IP      — публичный IP сервера                      (авто-определяется)
#   PANEL_HY2_PORT       — UDP-порт Hysteria2                        (по умолч.: 443)
#   PANEL_STATS_PORT     — локальная статистика (TCP 9999)
#   PANEL_SOCKS_PORT     — локальный SOCKS5 каскада (TCP 1080)
#   PANEL_PUBLIC_URL     — https://домен:порт для подписок
#   PANEL_FIREWALL      — auto (по умолчанию) или off для ручного управления
#   PANEL_TIME_SYNC      — auto (по умолчанию) или off для внешней синхронизации
#   PANEL_DATA_DIR       — директория данных                         (по умолч.: /var/lib/hysteria2-panel)
#   PANEL_DB_DSN         — PostgreSQL DSN (если пусто — используется встроенный SQLite)
#   PANEL_MAIN_URL       — URL главной панели    (обязателен для node1/node2)
#   PANEL_NODE_TOKEN     — Node Token            (обязателен для node1/node2)
#   PANEL_CASCADE_TARGET — hostname node2 для каскада (только node1, необязательно)
set -euo pipefail
umask 077

REPO="LI-SeNyA-vE/Hysteria2_Web"
INSTALL_DIR="/opt/hysteria2-panel"
SERVICE_FILE="/etc/systemd/system/hysteria2-panel.service"
CONFIG_FILE="$INSTALL_DIR/panel.yaml"
BINARY="$INSTALL_DIR/panel"

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; NC='\033[0m'
info()  { echo -e "${GREEN}[INFO]${NC}  $*"; }
warn()  { echo -e "${YELLOW}[WARN]${NC}  $*"; }
error() { echo -e "${RED}[ERROR]${NC} $*" >&2; exit 1; }

# ── Предварительные проверки ─────────────────────────────────────────────────
[[ $EUID -eq 0 ]] || error "Запускайте от root: sudo bash install.sh"
[[ "$(uname -s)" == "Linux" ]] || error "Поддерживается только Linux"

ARCH=$(uname -m)
case "$ARCH" in
  x86_64)  GOARCH="amd64" ;;
  aarch64) GOARCH="arm64" ;;
  *)       error "Неподдерживаемая архитектура: $ARCH" ;;
esac

for tool in systemctl curl sha256sum mktemp; do
    command -v "$tool" >/dev/null || error "Установите $tool и повторите установку"
done
[[ -d /run/systemd/system ]] || error "Требуется запущенный systemd"
[[ -x /sbin/sysctl ]] || warn "Без procps служба пропустит настройку буферов UDP"
[[ -r /etc/ssl/certs/ca-certificates.crt || -r /etc/pki/tls/certs/ca-bundle.crt || -r /etc/ssl/cert.pem ]] || error "Установите ca-certificates"

ROLE="${PANEL_ROLE:-main_node1}"
if [[ "$ROLE" == node1 || "$ROLE" == node2 || -n "${PANEL_NODE_TOKEN:-}" ]]; then
    [[ ! -e "$CONFIG_FILE" && ! -e "$BINARY" && ! -e "$SERVICE_FILE" ]] || error "Панель уже установлена. Для привязки измените main.token в $CONFIG_FILE"
fi
DATA_DIR="${PANEL_DATA_DIR:-/var/lib/hysteria2-panel}"
ASSET_NAME="panel-linux-$GOARCH"
VERSION="${PANEL_VERSION:-latest}"
if [[ "$VERSION" == latest ]]; then
    RELEASE_URL="https://github.com/$REPO/releases/latest/download"
else
    RELEASE_URL="https://github.com/$REPO/releases/download/$VERSION"
fi

download() {
    curl --proto '=https' --proto-redir '=https' --connect-timeout 15 --max-time 300 -fsSL "$1" -o "$2"
}

# BEGIN PANEL_TIME_SYNC
# Use one persistent OS clock service. Do not pass enrollment secrets or
# the rest of the piped installer to package scripts.
install_time_provider() (
    umask 022
    local path=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
    if command -v apt-get >/dev/null; then
        env -i PATH="$path" DEBIAN_FRONTEND=noninteractive apt-get -y --no-remove --no-upgrade \
            --no-install-recommends install systemd-timesyncd </dev/null
    elif command -v dnf >/dev/null; then
        env -i PATH="$path" dnf -y install chrony </dev/null
    else
        return 1
    fi
)

# On some VPS networks the distribution's fallback never answers. Leave
# explicit NTP sources (including DHCP) and administrator overrides alone.
try_timesyncd_sources() {
    local dir=/etc/systemd/timesyncd.conf.d settings config
    local file="$dir/60-hysteria2-panel.conf"
    [[ ! -e "$file" && ! -L "$file" ]] || return 1
    command -v grep >/dev/null || return 1
    settings=$(timedatectl show-timesync 2>/dev/null) || return 1
    [[ "$settings" == *FallbackNTPServers=* ]] || return 1
    if grep -Eq '^(System|Link|Runtime)NTPServers=.+' <<<"$settings"; then return 1; fi
    config=$(systemd-analyze cat-config systemd/timesyncd.conf 2>/dev/null) || return 1
    if grep -Eq '^[[:space:]]*(Fallback)?NTP[[:space:]]*=' <<<"$config"; then return 1; fi
    info "Пробуем дополнительные источники времени для systemd-timesyncd"
    (
        umask 022
        mkdir -p "$dir" || exit 1
        set -C
        printf '[Time]\nNTP=time.cloudflare.com pool.ntp.org ntp.ubuntu.com\n' >"$file"
    ) || return 1
    systemctl restart systemd-timesyncd.service || warn "Не удалось перезапустить systemd-timesyncd"
}

time_provider() {
    local unit state selected='' masked=no
    local units=(chrony.service chronyd.service ntpsec.service ntpd.service ntp.service openntpd.service systemd-timesyncd.service)
    for unit in "${units[@]}"; do
        if systemctl is-active --quiet "$unit"; then
            echo "$unit"
            return 0
        fi
    done
    for unit in "${units[@]}"; do
        state=$(systemctl show -p LoadState --value "$unit" 2>/dev/null) || continue
        if [[ "$state" == masked ]]; then masked=yes; fi
        [[ "$state" == loaded ]] || continue
        if systemctl is-enabled --quiet "$unit"; then
            echo "$unit"
            return 0
        fi
        if [[ -z "$selected" ]]; then selected="$unit"; fi
    done
    if [[ -z "$selected" && "$masked" == yes ]]; then return 1; fi
    echo "$selected"
}

configure_time_sync() {
    local unit i
    case "${PANEL_TIME_SYNC:-auto}" in
        off) return 0 ;;
        auto) ;;
        *) error "PANEL_TIME_SYNC должен быть auto или off" ;;
    esac
    if systemd-detect-virt --container --quiet 2>/dev/null; then
        warn "В контейнере проверьте синхронизацию часов на хосте"
        return 0
    fi
    info "Проверяем синхронизацию времени"
    if ! unit=$(time_provider); then
        warn "Служба NTP замаскирована. Проверьте синхронизацию времени вручную"
        return 0
    fi
    if [[ -z "$unit" ]]; then
        if ! install_time_provider || ! unit=$(time_provider) || [[ -z "$unit" ]]; then
            warn "Не удалось настроить NTP. Установите systemd-timesyncd или chrony"
            return 0
        fi
    fi
    if ! systemctl is-active --quiet "$unit"; then
        if ! systemctl enable --now "$unit"; then
            warn "Не удалось запустить $unit. Проверьте системное время"
            return 0
        fi
    elif ! systemctl is-enabled --quiet "$unit"; then
        systemctl enable "$unit" || warn "Проверьте автозапуск $unit после перезагрузки"
    fi
    for ((i=0; i<=20; i++)); do
        if [[ $(timedatectl show -p NTPSynchronized --value 2>/dev/null) == yes ]] ||
           { [[ "$unit" == chrony*.service ]] && chronyc -n waitsync 1 0.1 >/dev/null 2>&1; }; then
            info "Время синхронизировано. Дальнейшую коррекцию выполняет $unit"
            return 0
        fi
        if [[ "$unit" == systemd-timesyncd.service && $i == 5 ]]; then
            try_timesyncd_sources || :
        fi
        if ((i < 20)); then sleep 1; fi
    done
    warn "Синхронизация пока не подтверждена. Проверьте исходящий UDP 123 и journalctl -u $unit. Возможны ошибки TLS и Telegram"
}
# END PANEL_TIME_SYNC

if [[ ! -e "$CONFIG_FILE" && ! -e "$SERVICE_FILE" && ! -e "$BINARY" ]]; then
    configure_time_sync
fi

mkdir -p "$INSTALL_DIR"
stage=$(mktemp -d "$INSTALL_DIR/.install.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
info "Загружаем панель для $GOARCH"
download "$RELEASE_URL/$ASSET_NAME" "$stage/$ASSET_NAME"
download "$RELEASE_URL/$ASSET_NAME.sha256" "$stage/checksum"
read -r digest _ < "$stage/checksum"
[[ "$digest" =~ ^[0-9a-f]{64}$ ]] || error "Некорректная контрольная сумма"
printf '%s  %s\n' "$digest" "$stage/$ASSET_NAME" | sha256sum -c - || error "Ошибка проверки панели"
chmod 700 "$stage/$ASSET_NAME"

if [[ -f "$CONFIG_FILE" ]]; then
    [[ -f "$SERVICE_FILE" ]] || error "Найдена конфигурация без службы. Проверьте $CONFIG_FILE"
    info "Обновляем бинарник с текущими настройками $CONFIG_FILE"
    chmod 600 "$CONFIG_FILE"
    mv -f "$stage/$ASSET_NAME" "$BINARY"
    systemctl restart hysteria2-panel
    sleep 2
    systemctl is-active --quiet hysteria2-panel || error "Проверьте journalctl -u hysteria2-panel"
    exit 0
fi
[[ ! -e "$SERVICE_FILE" && ! -e "$BINARY" ]] || error "Найдена другая установка hysteria2-panel. Проверьте каталог и службу."
[[ "$DATA_DIR" == /* ]] || error "Укажите абсолютный PANEL_DATA_DIR"
export PANEL_DATA_DIR="$DATA_DIR"
export PANEL_HTTP_ADDR="${PANEL_HTTP_ADDR:-127.0.0.1:8080}"
if [[ -z "${PANEL_PUBLIC_IP:-}" ]]; then
    PANEL_PUBLIC_IP=$(curl -fsS --max-time 10 https://api.ipify.org || curl -fsS --max-time 10 https://ifconfig.me/ip) ||
        error "Задайте PANEL_PUBLIC_IP вручную"
    [[ "$PANEL_PUBLIC_IP" =~ ^[0-9a-fA-F:.]+$ ]] || error "Задайте PANEL_PUBLIC_IP вручную"
    export PANEL_PUBLIC_IP
fi
"$stage/$ASSET_NAME" -config /dev/null -prepare-install > "$stage/panel.yaml"
case "${PANEL_FIREWALL:-auto}" in
    auto|off) ;;
    *) error "PANEL_FIREWALL должен быть auto или off" ;;
esac
mkdir -p "$DATA_DIR"

if [[ "$ROLE" != main ]]; then
    info "Проверяем установку Hysteria2"
    "$stage/$ASSET_NAME" -config "$stage/panel.yaml" -install-hysteria
fi

# Use the final selected ports without overriding them from the original environment.
if [[ "${PANEL_FIREWALL:-auto}" == auto ]]; then
    info "Проверяем локальный фаервол"
    env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C \
        "$stage/$ASSET_NAME" -config "$stage/panel.yaml" -configure-firewall ||
        error "Проверьте правила фаервола. Для ручной настройки используйте PANEL_FIREWALL=off"
fi

mv -f "$stage/$ASSET_NAME" "$BINARY"
mv "$stage/panel.yaml" "$CONFIG_FILE"
info "Конфиг записан в $CONFIG_FILE"

# ── systemd юнит ─────────────────────────────────────────────────────────────
cat > "$SERVICE_FILE" <<UNIT
[Unit]
Description=Hysteria2 Web Panel
After=network.target
Wants=network.target

[Service]
Type=simple
User=root
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ExecStart=$BINARY -config $CONFIG_FILE
WorkingDirectory=$INSTALL_DIR
Restart=always
RestartSec=5
LimitNOFILE=65536

# QUIC / UDP буферы
ExecStartPre=-/sbin/sysctl -w net.core.rmem_max=7500000
ExecStartPre=-/sbin/sysctl -w net.core.wmem_max=7500000

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable hysteria2-panel
systemctl restart hysteria2-panel

sleep 2
if systemctl is-active --quiet hysteria2-panel; then
    info "Служба hysteria2-panel запущена успешно!"
else
    error "Служба не запустилась, проверьте: journalctl -u hysteria2-panel -n 50"
fi

echo ""
echo "╔══════════════════════════════════════════╗"
echo "║          Установка завершена             ║"
echo "╠══════════════════════════════════════════╣"
echo "║  Логи:   journalctl -u hysteria2-panel  ║"
echo "╚══════════════════════════════════════════╝"
echo ""
if [[ "$ROLE" == "main" || "$ROLE" == "main_node1" ]]; then
    echo "  Адрес и порты указаны выше и в $CONFIG_FILE. Для 127.0.0.1 используйте SSH-туннель."
    if ( : </dev/tty ) 2>/dev/null; then
        "$BINARY" -config "$CONFIG_FILE" -init-admin-password </dev/tty ||
            warn "Для настройки пароля выполните sudo $BINARY -config $CONFIG_FILE -init-admin-password"
    else
        info "Задайте пароль по SSH: sudo $BINARY -config $CONFIG_FILE -init-admin-password"
    fi
else
    echo "  Роль '$ROLE' — нода управляется главной панелью."
    echo "  Отдельного пароля нет. Нода появится в разделе «Серверы»"
    echo "  на главной панели автоматически через ~30 сек."
    echo ""
fi
