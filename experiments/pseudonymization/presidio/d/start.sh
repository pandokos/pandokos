# source me: start NAME CONF PORT [args] ; stop NAME
start() { n=$1; shift; t0=$(date +%s.%N); "$D/run.sh" "$@" >"$LOG/$n.log" 2>&1 & echo $! >"$LOG/$n.pid"
  for i in $(seq 300); do curl -sf --noproxy '*' "127.0.0.1:$2/health" >/dev/null 2>&1 && break
    kill -0 "$(cat "$LOG/$n.pid")" 2>/dev/null || { echo "$n failed to start"; return 1; }; sleep 0.1; done
  echo "$n up in $(echo "$(date +%s.%N) - $t0" | bc) s"; }
stop() { kill "$(cat "$LOG/$1.pid")" 2>/dev/null; sleep 1; }
rss() { p=$(cat "$LOG/$1.pid"); ps -o pid=,rss= -p "$p" --ppid "$p"; }
