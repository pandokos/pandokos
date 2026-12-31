#!/bin/sh
# Starts one recognizer and waits until it is ready: serve.sh ENGINE PORT LOG. Prints its process ID.
# PY: the python of the engine's packages. MODEL: the folder of the model. NAMES: the lists (see lists.py), or empty.
here=$(cd "$(dirname "$0")/.." && pwd)
RECOGNIZER_ENGINE=$1 RECOGNIZER_ADDRESS=127.0.0.1:$2 RECOGNIZER_HEALTH_ADDRESS=127.0.0.1:$(($2 + 1)) \
RECOGNIZER_THREADS=${THREADS:-2} RECOGNIZER_MODEL_DIR=$MODEL RECOGNIZER_LISTS_DIR=${NAMES:-} PYTHONDONTWRITEBYTECODE=1 \
  "${PY:-python3}" "$here/recognizer/server.py" > "$3" 2>&1 &
pid=$!
until python3 -c "import urllib.request as u; u.urlopen('http://127.0.0.1:$(($2 + 1))/readyz')" 2>/dev/null; do
  kill -0 $pid 2>/dev/null || { echo "did not start, see $3" >&2; exit 1; }
  sleep 0.2
done
echo $pid
