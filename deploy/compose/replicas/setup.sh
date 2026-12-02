#!/bin/sh
# Prepares ./secrets for the Compose reference with three replicas: what ../setup.sh makes (database
# passwords, the vault's key-encryption key, a self-signed TLS certificate that names the services of this
# project) plus the counter store's password and its ACL file. Run once from this directory. Needs sh, head,
# base64, tr, sed and openssl. Never overwrites a file that exists. Guide: docs/operations/replicas.md.
set -eu
umask 077
dir=${PANDOKOS_COMPOSE_SECRETS:-./secrets}
command -v openssl >/dev/null 2>&1 || { echo "setup.sh: openssl is required to create the TLS certificate" >&2; exit 1; }
mkdir -p "$dir"
random() { head -c 32 /dev/urandom | base64 | tr -d '\n'; }
for name in db_superuser db_owner db_gateway db_admin db_worker pandokos_kek valkey_password; do
  if [ ! -e "$dir/$name" ]; then
    random > "$dir/$name"
    echo >> "$dir/$name"
  fi
done
if [ ! -e "$dir/tls_cert" ]; then
  # One certificate for every listener of the project: the load balancer's two entry points, the replicas',
  # PostgreSQL's and the counter store's. It is its own certificate authority.
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 365 \
    -subj "/CN=pandokos-compose" \
    -addext "subjectAltName=DNS:localhost,DNS:lb,DNS:haproxy,DNS:traefik,DNS:pandokos,DNS:pandokos-1,DNS:pandokos-2,DNS:pandokos-3,DNS:postgres,DNS:valkey,IP:127.0.0.1,IP:::1" \
    -addext "basicConstraints=critical,CA:TRUE" \
    -keyout "$dir/tls_key" -out "$dir/tls_cert" 2>/dev/null
fi
# The ACL file of the counter store holds the SHA-256 of the password, not the password. The user may touch
# the keys of the installation's prefix (pandokos, the default of limits.store.valkey.key_prefix) and only the
# commands the counters use; the default user is off.
if [ ! -e "$dir/valkey_acl" ]; then
  hash=$(printf '%s' "$(cat "$dir/valkey_password")" | openssl dgst -sha256 | sed 's/^.* //')
  {
    echo "user default off"
    echo "user pandokos on #$hash ~pandokos:* resetchannels -@all +evalsha +eval +script|load +time +info +ping +hello +auth +client|setinfo +client|setname +get +exists +ttl +pttl +set +del +unlink +expire +pexpire +pexpireat +hget +hmget +hgetall +hset +hdel +hlen +hincrby +zadd +zrem +zcard +zrange +zrangebyscore +zremrangebyscore +zscore +sadd +srem +scard +smembers +sismember +rpush +lpop +blpop +llen"
  } > "$dir/valkey_acl"
fi
# The containers run as other users (postgres 70, valkey 999, pandokos 65532, the load balancers) and read the
# files through bind mounts, so the files are readable by everyone and the directory by its owner only.
chmod 0700 "$dir"
chmod 0444 "$dir"/*
echo "secrets ready in $dir; the TLS certificate to trust is $dir/tls_cert"
