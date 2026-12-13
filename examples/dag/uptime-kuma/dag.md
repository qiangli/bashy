---
name: uptime-kuma
type: dag
default: build
---

# [louislam/uptime-kuma](https://github.com/louislam/uptime-kuma/tree/428b5080dc39d20b55eb9655aad92dbc93969740)

Copy this file to the pinned checkout root. Local SQLite dashboard on port 38601. The first start creates admin and stores the generated password in data/bashy-demo/admin-password.

## Tasks

### build
Web build
Timeout: 5m

```bash
npm ci --no-audit --no-fund && npm run build
```

### run
Requires: build

```bash
set -eu
umask 077
export DATA_DIR="$PWD/data/bashy-demo"
mkdir -p "$DATA_DIR"
if [ ! -e "$DATA_DIR/admin-password" ]; then
  node -e 'require("fs").writeFileSync(process.env.DATA_DIR+"/admin-password",require("crypto").randomBytes(24).toString("hex"),{flag:"wx",mode:0o600})'
fi
export UK_INITIAL_ADMIN_USERNAME=admin
export UK_INITIAL_ADMIN_PASSWORD="$(cat "$DATA_DIR/admin-password")"
export UPTIME_KUMA_HOST=127.0.0.1 UPTIME_KUMA_PORT=38601 UPTIME_KUMA_DB_TYPE=sqlite
npm start
```
