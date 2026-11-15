#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ -e .env ]; then
  echo '.env already exists; edit it directly. Nothing was overwritten.'
  exit 0
fi
command -v openssl >/dev/null 2>&1 || { echo 'Install openssl first.'; exit 1; }
umask 077
cp .env.example .env
sed -i "s/^POSTGRES_PASSWORD=$/POSTGRES_PASSWORD=$(openssl rand -hex 24)/" .env
sed -i "s/^APP_PASSWORD=$/APP_PASSWORD=$(openssl rand -hex 12)/" .env
sed -i "s/^SESSION_SECRET=$/SESSION_SECRET=$(openssl rand -hex 32)/" .env
echo 'Created .env with random secrets. Save APP_PASSWORD in your password manager.'
echo 'For hosted chat, edit LLM_PROVIDER and the API settings before starting.'
echo 'Start locally: docker compose up -d --build'
