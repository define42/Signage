#!/usr/bin/env bash
# Create a local boot key once, preserving any existing key pair.
set -euo pipefail
cd -- "$(dirname -- "$0")"
die() { printf '%s\n' "$*" >&2; exit 1; }
umask 077
mkdir -p private
chmod 0700 private
work=$(mktemp -d private/.keys.XXXXXXXX)
trap 'rm -rf -- "$work"' EXIT
if [[ ! -e private/signing.pem ]]; then
    [[ ! -e private/public.pem ]] || die 'Restore the original private/signing.pem before rebuilding.'
    (umask 077; openssl genrsa -out private/signing.pem 2048)
fi
openssl pkey -in private/signing.pem -pubout -out "$work/public.pem"
if [[ -e private/public.pem ]]; then
    cmp "$work/public.pem" private/public.pem || die 'Signing key mismatch'
else
    install -m 0600 "$work/public.pem" private/public.pem
fi
