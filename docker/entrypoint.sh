#!/bin/sh
# Started as root (the default), this makes the data directories belong to
# PUID:PGID and then runs Meerkat as that user, so a fresh `docker compose up`
# works even though Docker creates missing bind-mount directories as root.
# Started as any other user (`--user`, Kubernetes `runAsUser`), it runs Meerkat
# as is: that user must be able to write to both directories already.
set -e

if [ "$(id -u)" = "0" ]; then
    PUID="${PUID:-1001}"
    PGID="${PGID:-1001}"
    for dir in "$(dirname "$SQLITE_DB_PATH")" "$PROFILE_PHOTO_DIR"; do
        mkdir -p "$dir"
        [ "$(stat -c %u:%g "$dir")" = "$PUID:$PGID" ] || chown -R "$PUID:$PGID" "$dir"
    done
    exec su-exec "$PUID:$PGID" "$@"
fi

exec "$@"
