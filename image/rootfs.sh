#!/bin/bash
# Finish the essential Debian setup without running target package scripts.
set -euo pipefail
root=${1:?missing ARM64 root}
[[ $root == /* && $root != / && -d $root/usr/lib/aarch64-linux-gnu ]] || exit 1
cd "$root"
install -m 0644 usr/share/base-passwd/passwd.master etc/passwd
install -m 0644 usr/share/base-passwd/group.master etc/group
# Share the stock, generated Trixie policy. The target package ships templates.
install -m 0644 /etc/pam.d/common-* etc/pam.d/
install -m 0644 /etc/nsswitch.conf etc/nsswitch.conf
install -Dm0644 /etc/ssl/certs/ca-certificates.crt etc/ssl/certs/ca-certificates.crt
ln -sf mawk usr/bin/awk
rmdir var/run var/lock
ln -s /run var/run
ln -s /run/lock var/lock
mkdir -p etc/sysusers.d
cat >etc/sysusers.d/kiosk.conf <<'USERS'
u kiosk 1000 "Kiosk" /home/kiosk /usr/sbin/nologin
m kiosk video
m kiosk render
USERS
systemd-sysusers --root="$root"
install -d -o 1000 -g 1000 -m 0700 home/kiosk
glib-compile-schemas usr/share/glib-2.0/schemas
