#!/usr/bin/env bash
# shellcheck disable=SC2034 # The callers consume the settings below.
# Called from the project root. Only read literal values for known variables.
# The build runs as root, so do not evaluate .env as shell code.
config_error() { printf 'Configuration: %s\n' "$*" >&2; exit 1; }
if [[ -f .env ]]; then
    while IFS= read -r line || [[ -n $line ]]; do
        line=${line%$'\r'}
        [[ $line =~ ^[[:space:]]*(#|$) ]] && continue
        [[ $line =~ ^([A-Z_][A-Z_0-9]*)=(.*)$ ]] ||
            config_error 'Use unquoted NAME=value lines in .env.'
        key=${BASH_REMATCH[1]}
        value=${BASH_REMATCH[2]}
        case "$key" in
            SIGNAGE_ORIGIN|SIGNAGE_HTTP_PORT|SIGNAGE_PAGE_[12]|SIGNAGE_OUTPUT_[12]|SIGNAGE_TIMEZONE|SIGNAGE_NTP_SERVER)
                if [[ ! -v $key ]]; then printf -v "$key" '%s' "$value"; fi ;;
        esac
    done <.env
fi

[[ -n ${SIGNAGE_ORIGIN:-} ]] || config_error 'Copy .env.example to .env and set SIGNAGE_ORIGIN.'
origin=${SIGNAGE_ORIGIN%/}
origin=${origin,,}
[[ $origin =~ ^(https?)://([a-z0-9][a-z0-9.-]*)$ ]] ||
    config_error 'SIGNAGE_ORIGIN needs a scheme and a DNS name or IPv4 address, without a port or path.'
BOOT_SCHEME=${BASH_REMATCH[1]}
BOOT_HOST=${BASH_REMATCH[2]}
http_port=${SIGNAGE_HTTP_PORT:-8080}
[[ $http_port =~ ^[1-9][0-9]{0,4}$ && $http_port -le 65535 ]] ||
    config_error 'SIGNAGE_HTTP_PORT must be 1 through 65535.'
BOOT_PORT=$http_port
if [[ $BOOT_SCHEME == https ]]; then
    BOOT_PORT=443
elif [[ $http_port != 80 ]]; then
    origin+=":$http_port"
fi
BOOT_PATH=pi5
BOOT_BASE="$origin/$BOOT_PATH"
page_1=${SIGNAGE_PAGE_1:-/screen/1/}
page_2=${SIGNAGE_PAGE_2:-/screen/2/}
for page in "$page_1" "$page_2"; do
    [[ $page == /* && $page != //* && $page != *[[:space:]]* ]] ||
        config_error 'Each SIGNAGE_PAGE must be a path on this server beginning with a single slash.'
done
PAGE_1="$origin$page_1"
PAGE_2="$origin$page_2"
OUTPUT_1=${SIGNAGE_OUTPUT_1:-HDMI-1}
OUTPUT_2=${SIGNAGE_OUTPUT_2:-HDMI-2}
[[ $OUTPUT_1 != "$OUTPUT_2" && $OUTPUT_1 =~ ^[[:alnum:]-]+$ && $OUTPUT_2 =~ ^[[:alnum:]-]+$ ]] ||
    config_error 'Configure two distinct X11 output names.'
TIMEZONE=${SIGNAGE_TIMEZONE:-Etc/UTC}
[[ $TIMEZONE =~ ^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$ ]] ||
    config_error 'Invalid SIGNAGE_TIMEZONE.'
NTP_SERVER=${SIGNAGE_NTP_SERVER:-time.cloudflare.com}
label='[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?'
[[ ${#NTP_SERVER} -le 253 && $NTP_SERVER =~ ^$label(\.$label)*$ ]] ||
    config_error 'SIGNAGE_NTP_SERVER must be a hostname or IPv4 address without a port.'
