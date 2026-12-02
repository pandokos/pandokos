#!/bin/sh
# Starts the test Valkey and writes local/testvalkey/env. PANDOKOS_TEST_VALKEY picks the major (ADR 0080):
# latest (the default, test/valkey/compose.yaml alone), floor (test/valkey/floor/compose.yaml over it) or the
# number of an intermediate major that has a directory test/valkey/valkeyN.
# The passwords are generated here and never leave the git-ignored directory local/.
set -eu
cd "$(dirname "$0")/../.."
dir=local/testvalkey
mkdir -p "$dir"
gen() {
    if [ ! -s "$dir/$1" ]; then
        (umask 077 && od -An -N24 -tx1 /dev/urandom | tr -d ' \n' > "$dir/$1")
    fi
}
gen password
gen admin_password
go run ./test/testcert/cmd/testcert -dir "$dir/tls" -dns pandokos-test-valkey,localhost -ip 127.0.0.1 -days 30
# The ACL file holds the SHA-256 of each password, not the password. It must be readable by the server in
# the container. The key pattern is ~* in this test server so that every test prefix works; the guide's ACL
# (docs/operations/replicas.md) narrows it to the installation's prefix, and a test narrows it with
# ACL SETUSER through test-admin, which exists only here.
pwhash() { printf '%s' "$(cat "$dir/$1")" | sha256sum | cut -d' ' -f1; }
(umask 022 && {
    printf 'user default off\n'
    printf 'user pandokos on #%s ~* resetchannels -@all %s\n' "$(pwhash password)" \
        '+evalsha +eval +script|load +time +info +ping +hello +auth +client|setinfo +client|setname +get +exists +ttl +pttl +set +del +unlink +expire +pexpire +pexpireat +hget +hmget +hgetall +hset +hdel +hlen +hincrby +zadd +zrem +zcard +zrange +zrangebyscore +zremrangebyscore +zscore +sadd +srem +scard +smembers +sismember +rpush +lpop +blpop +llen'
    printf 'user test-admin on #%s ~* &* +@all\n' "$(pwhash admin_password)"
} > "$dir/users.acl")
files="-f test/valkey/compose.yaml"
case "${PANDOKOS_TEST_VALKEY:-latest}" in
    latest) ;;
    floor) files="$files -f test/valkey/floor/compose.yaml" ;;
    *[!0-9]*) echo "up.sh: PANDOKOS_TEST_VALKEY must be latest, floor or an intermediate major (test/valkey/valkeyN)" >&2; exit 2 ;;
    *)
        if [ ! -f "test/valkey/valkey$PANDOKOS_TEST_VALKEY/compose.yaml" ]; then
            echo "up.sh: PANDOKOS_TEST_VALKEY=$PANDOKOS_TEST_VALKEY: no test/valkey/valkey$PANDOKOS_TEST_VALKEY/compose.yaml (latest, floor or an intermediate major)" >&2
            exit 2
        fi
        files="$files -f test/valkey/valkey$PANDOKOS_TEST_VALKEY/compose.yaml"
        ;;
esac
# shellcheck disable=SC2086
docker compose $files up -d --force-recreate --wait
(umask 077 && {
    printf 'PANDOKOS_TEST_VALKEY_ADDR=127.0.0.1:56379\n'
    printf 'PANDOKOS_TEST_VALKEY_CA_FILE=%s/%s/tls/ca.pem\n' "$(pwd)" "$dir"
    printf 'PANDOKOS_TEST_VALKEY_USER=pandokos\n'
    printf 'PANDOKOS_TEST_VALKEY_PASSWORD_FILE=%s/%s/password\n' "$(pwd)" "$dir"
    printf 'PANDOKOS_TEST_VALKEY_ADMIN_PASSWORD_FILE=%s/%s/admin_password\n' "$(pwd)" "$dir"
} > "$dir/env")
echo "test valkey is up; settings are in $dir/env"
