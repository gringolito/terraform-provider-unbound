#!/bin/sh
set -eu

dir=/run/unbound-manager
install -d -o unbound-manager -m 700 "$dir"
printf '%s' "$TLS_CERT" >"$dir/tls.crt"
printf '%s' "$TLS_KEY" >"$dir/tls.key"
printf '%s' "$TOKEN_KEY" >"$dir/token.pub"
chown unbound-manager "$dir"/*

unbound -d &
until unbound-control status >/dev/null 2>&1; do
    kill -0 $!
    sleep 0.1
done

exec setpriv --reuid=unbound-manager --regid=unbound-manager --init-groups \
    unbound-manager -tls-cert="$dir/tls.crt" -tls-key="$dir/tls.key" -token-key="$dir/token.pub"
