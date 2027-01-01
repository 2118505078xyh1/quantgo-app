#!/usr/bin/env bash
# 推送告警文本到 webhook（企业微信/飞书机器人）；未配置 WEBHOOK_URL 时静默退出。
# 用法：scripts/notify.sh <消息文件>
set -euo pipefail
FILE="${1:?message file required}"
if [ -z "${WEBHOOK_URL:-}" ]; then echo "WEBHOOK_URL 未配置，跳过推送"; exit 0; fi
if [ ! -s "$FILE" ]; then exit 0; fi
CONTENT="$(cat "$FILE")"
TITLE="QuantGo 提醒 $(date -u +%F)"
if echo "$WEBHOOK_URL" | grep -qiE "feishu|larksuite"; then
  BODY=$(python3 - "$TITLE" "$CONTENT" <<'PY'
import json,sys
print(json.dumps({"msg_type":"text","content":{"text":sys.argv[1]+"\n"+sys.argv[2]}},ensure_ascii=False))
PY
)
else
  BODY=$(python3 - "$CONTENT" <<'PY'
import json,sys
print(json.dumps({"msgtype":"text","text":{"content":sys.argv[1]}},ensure_ascii=False))
PY
)
fi
curl -fsS -m 15 -H 'Content-Type: application/json' -d "$BODY" "$WEBHOOK_URL" >/dev/null && echo "webhook 推送成功" || echo "webhook 推送失败"
