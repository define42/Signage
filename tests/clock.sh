#!/bin/sh
# Exercise the early clock policy without touching the host clock or network.
set -eu
cd "$(dirname "$0")/.."
# shellcheck source=ramfs/kiosk
. ./ramfs/kiosk

panic() { echo "$*" >&2; exit 1; }
date() {
    [ "$*" = '+%s' ] || panic "Unexpected clock query"
    echo "$clock"
}
busybox() {
    case $1 in
        date)
            [ "$2" = -s ] || panic "Expected a clock step"
            clock=${3#@} ;;
        timeout)
            [ "$*" = 'timeout -s KILL 8 kiosk-rdate -4 -n -s -o 123 clock.test' ] ||
                panic "Unexpected SNTP command"
            [ "$clock" -ge 100 ] || panic "Clock below build time before NTP"
            attempted=yes
            [ "$reply" != unavailable ] || return 1
            clock=$reply ;;
        *) panic "Unexpected BusyBox command" ;;
    esac
}

check() {
    clock=$1
    reply=$2
    attempted=no
    kiosk_sync_clock clock.test 100
    if [ "$attempted" != yes ] || [ "$clock" != "$3" ]; then
        panic "Initial clock $1, reply $2, expected $3, got $clock"
    fi
}
check 0 120 120
check 0 unavailable 100
check 150 unavailable 150
check 150 90 150
check 0 90 100
check 150 120 120
echo 'PASS: NTP success, blocked server and stale replies.'
