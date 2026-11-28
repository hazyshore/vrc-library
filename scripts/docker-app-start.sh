#!/bin/sh
set -eu

root=/data/.app-update
base=/usr/local/bin/vrc-library
manual=/opt/vrc-app/current/vrc-library

read_state() {
    state=
    if [ -f "$root/$1" ]; then
        IFS= read -r state < "$root/$1" || true
    fi
    case "$state" in
        ''|.*|-*|*[!0-9.-]*) return 0 ;;
    esac
    case "$state" in *-*) printf '%s' "$state" ;; esac
}

write_state() {
    tmp="$root/.$1-$$"
    printf '%s\n' "$2" > "$tmp" && mv -f "$tmp" "$root/$1"
}

run_current() {
    current=$(read_state current)
    if [ -n "$current" ] && [ -x "$root/releases/$current/vrc-library" ]; then
        exec "$root/releases/$current/vrc-library" "$@"
    fi
    if [ -x "$manual" ]; then
        exec "$manual" "$@"
    fi
    exec "$base" "$@"
}

target=$(read_state pending)
if [ -z "$target" ]; then
    run_current "$@"
fi
if [ "$target" = "$(read_state current)" ]; then
    rm -f "$root/pending" "$root/attempt" "$root/failed"
    run_current "$@"
fi

reject_trial() {
    printf '%s\n' "VRC Library update $target failed its startup check. Restoring the previous application." >&2
    write_state failed "$target" || true
    rm -f "$root/pending" "$root/attempt"
}

app="$root/releases/$target/vrc-library"
if [ "$target" = "$(read_state attempt)" ] || [ ! -x "$app" ] || \
    [ "$(timeout -k 2 5 "$app" -print-version 2>/dev/null || true)" != "${target%-*}" ]; then
    reject_trial
    run_current "$@"
fi

if ! write_state attempt "$target"; then
    reject_trial
    run_current "$@"
fi
"$app" "$@" &
child=$!
stop_trial() {
    kill -TERM "$child" 2>/dev/null || true
    wait "$child" || true
    exit 0
}
trap stop_trial TERM INT

deadline=$(( $(date +%s) + 45 ))
healthy=0
while kill -0 "$child" 2>/dev/null && [ "$(date +%s)" -lt "$deadline" ]; do
    if "$base" -healthcheck -listen "${VRC_DOCKER_UPDATE_HEALTH:-127.0.0.1:18891}"; then
        healthy=$((healthy + 1))
        if [ "$healthy" -ge 2 ] && write_state current "$target"; then
            rm -f "$root/pending" "$root/attempt" "$root/failed"
            printf '%s\n' "VRC Library update ${target%-*} is ready."
            wait "$child"
            exit $?
        fi
    else
        healthy=0
    fi
    sleep 1
done

kill -TERM "$child" 2>/dev/null || true
for delay in 1 2 3 4 5; do
    kill -0 "$child" 2>/dev/null || break
    sleep 1
done
kill -KILL "$child" 2>/dev/null || true
wait "$child" || true
reject_trial
run_current "$@"
