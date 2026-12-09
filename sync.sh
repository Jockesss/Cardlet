#!/bin/bash
# Sync Obsidian words to the Cardlet database on the VPS.
# Usage: ./sync.sh [path-to-obsidian-folder]
set -e

WORDS="${1:-$HOME/Desktop/my_library/English/Words to learn.md}"
SERVER="root@92.38.167.92"
PORT=5450  # high port to avoid conflicts with local postgres / Docker
POSTGRES_IP="10.43.215.144"  # k3s ClusterIP of postgres service
DB="postgres://cardlet:cardlet123@localhost:$PORT/cardlet?sslmode=disable"

if [ ! -e "$WORDS" ]; then
  echo "❌ Не найдено: $WORDS"
  exit 1
fi

# --- build binaries if missing or stale ---
cd "$(dirname "$0")"
go build -o /tmp/cardlet-sync  ./cmd/cardlet/ 2>/dev/null || true
go build -o /tmp/populate-sync ./cmd/populate/ 2>/dev/null || true

# --- open SSH tunnel (use ClusterIP since VPS DNS doesn't resolve k8s names) ---
ssh -f -N -L "$PORT:$POSTGRES_IP:5432" "$SERVER" 2>/dev/null || true
# wait for tunnel to be ready
for i in $(seq 1 10); do
  nc -z localhost $PORT 2>/dev/null && break
  sleep 0.3
done

# close tunnel on exit
cleanup() { pkill -f "ssh.*$PORT:postgres:5432" 2>/dev/null || true; }
trap cleanup EXIT

echo "📂 Слова: $WORDS"
echo ""

# --- import new words ---
echo "➕ Импорт новых слов..."
/tmp/cardlet-sync -db "$DB" -import "$WORDS"

# --- fill missing transcriptions / pronunciations ---
echo ""
echo "🔤 Обновление транскрипций..."
/tmp/populate-sync -db "$DB" -words "$WORDS" 2>&1 | grep -v "^$"

echo ""
echo "✅ Синхронизация завершена"
