# note.sh [TEXT]: open the notes app in a console on this machine, add TEXT
# when it is given, print the app's answer and stop the console.
set -u
log=$HOME/note-console.log
for port in $((20000 + RANDOM % 20000)) $((20000 + RANDOM % 20000)) $((20000 + RANDOM % 20000)); do
  bashy app serve --port "$port" > "$log" 2>&1 &
  console=$!
  trap 'kill $console 2>/dev/null' EXIT
  url=http://127.0.0.1:$port/shape-notes/api/note
  for _ in $(seq 1 100); do
    kill -0 $console 2>/dev/null || break
    if curl -fsS -o /dev/null "http://127.0.0.1:$port/shape-notes/" 2>/dev/null; then
      if [ $# -gt 0 ]; then curl -fsS --data-binary "$1" "$url"; else curl -fsS "$url"; fi
      exit
    fi
    sleep 0.1
  done
  kill $console 2>/dev/null
  wait $console 2>/dev/null
done
echo "note.sh: no console answered for the app shape-notes; its log follows" >&2
cat "$log" >&2
exit 1
