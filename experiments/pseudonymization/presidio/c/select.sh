#!/bin/sh
# The stock service (../d) with the module and Italy's own codes: which recognizers does each language run?
#   APP_DIR=... VENV=... LOG=... sh select.sh BASE.yaml MODULE.yaml PORT
here=$(realpath "$(dirname "$0")"); conf=$LOG/select.yaml
{ cat "$1"; printf '    - {name: ItFiscalCodeRecognizer, type: predefined, supported_languages: [it, it-IT, en-IT]}\n'; cat "$2"; } > "$conf"
GUNICORN_CMD_ARGS="-c $here/gunicorn.conf.py" "$here/../d/run.sh" "$conf" "$3" > "$LOG/select.log" 2>&1 &
pid=$!
until curl -sf --noproxy '*' "127.0.0.1:$3/health" > /dev/null; do kill -0 $pid || exit 1; sleep 0.2; done
for code in it it-IT en-IT en en-GB pt; do
  echo "$code  $(curl -s --noproxy '*' "127.0.0.1:$3/recognizers?language=$code" | tr -d '\n')"
  curl -s --noproxy '*' "127.0.0.1:$3/analyze" -H 'Content-Type: application/json' -d "{\"language\": \"$code\",
    \"text\": \"Grazia Bruni lives in via Garibaldi 12, tax code RSSMRA80A01H501U\"}" |
    python3 -c 'import json,sys; r=json.load(sys.stdin); print("     ", [(x["entity_type"], x["start"], x["end"]) for x in r] if isinstance(r, list) else r)'
done
kill $pid
