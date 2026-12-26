#!/bin/sh
# Starts the services of the installation that is measured and writes local/load/env, which gives the fixtures of the
# test packages (test/dbtest, test/valkeytest) their addresses. The passwords are generated here and never leave the
# git-ignored directory local/.
set -eu
cd "$(dirname "$0")/../.."
dir=local/load
mkdir -p "$dir"
gen() {
    if [ ! -s "$dir/$1" ]; then
        (umask 077 && od -An -N24 -tx1 /dev/urandom | tr -d ' \n' > "$dir/$1")
    fi
}
gen postgres_password
gen valkey_password
gen valkey_admin_password
pw=$(cat "$dir/postgres_password")
# PgBouncer runs as a non-root user and must be able to read its user list.
(umask 022 && printf '"postgres" "%s"\n' "$pw" > "$dir/userlist.txt")
go run ./test/testcert/cmd/testcert -dir "$dir/tls" -dns pandokos-load-valkey,localhost -ip 127.0.0.1 -days 30
pwhash() { printf '%s' "$(cat "$dir/$1")" | sha256sum | cut -d' ' -f1; }
(umask 022 && {
    printf 'user default off\n'
    printf 'user pandokos on #%s ~* resetchannels +@all\n' "$(pwhash valkey_password)"
    printf 'user test-admin on #%s ~* &* +@all\n' "$(pwhash valkey_admin_password)"
} > "$dir/users.acl")
# The services get the CPUs that Pandokos does not: 2 and 3 of a host with four or more, all of them otherwise.
if [ "$(nproc)" -ge 4 ]; then LOAD_CPUSET=2,3; else LOAD_CPUSET=0-$(($(nproc) - 1)); fi
export LOAD_CPUSET
compose="docker compose -f test/load/compose.yaml"
$compose up -d --force-recreate --wait
# A figure of a database that does not wait for the disk is not a figure.
for setting in fsync synchronous_commit full_page_writes; do
    value=$($compose exec -T postgres psql -U postgres -Atc "SHOW $setting")
    if [ "$value" != on ]; then
        echo "up.sh: $setting is '$value', not on: nothing can be measured on this database" >&2
        exit 1
    fi
done
(umask 077 && {
    printf 'PANDOKOS_TEST_DATABASE_URL=postgres://postgres:%s@127.0.0.1:55532/postgres?sslmode=disable\n' "$pw"
    printf 'PANDOKOS_TEST_POOLER_ADDR=127.0.0.1:56532\n'
    printf 'PANDOKOS_TEST_VALKEY_ADDR=127.0.0.1:56479\n'
    printf 'PANDOKOS_TEST_VALKEY_CA_FILE=%s/%s/tls/ca.pem\n' "$(pwd)" "$dir"
    printf 'PANDOKOS_TEST_VALKEY_USER=pandokos\n'
    printf 'PANDOKOS_TEST_VALKEY_PASSWORD_FILE=%s/%s/valkey_password\n' "$(pwd)" "$dir"
    printf 'PANDOKOS_TEST_VALKEY_ADMIN_PASSWORD_FILE=%s/%s/valkey_admin_password\n' "$(pwd)" "$dir"
} > "$dir/env")
echo "the services of the load harness are up; settings are in $dir/env"
