#!/bin/sh
# run.sh CONFIG PORT [gunicorn arguments]. APP_DIR holds app.py and logging.ini of the service; VENV the environment.
conf=$(realpath "$1"); port=$2; shift 2
here=$(realpath "$(dirname "$0")")
cd "$APP_DIR" || exit 1
ANALYZER_CONF_FILE=$conf PYTHONPATH=$here/local HF_HUB_OFFLINE=1 \
  exec "$VENV/bin/gunicorn" -w "${WORKERS:-1}" -b "127.0.0.1:$port" "$@" "app:create_app()"
