#!/usr/bin/env bash
# Uploads BlockerD Portal Documentation (deploy/docs-site/index.html) to Cloudflare R2.
#
# Public URL (via existing blockerd-downloads custom domain):
#   https://downloads.blockerd.app/docs/index.html
# (Or set R2_BUCKET=blockerd-docs R2_KEY=index.html if attaching a dedicated docs.blockerd.app domain.)
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
R2_BUCKET="${R2_BUCKET:-blockerd-downloads}"
R2_KEY="${R2_KEY:-docs/index.html}"
DOCS_HTML="$REPO_ROOT/deploy/docs-site/index.html"

if [ ! -f "$DOCS_HTML" ]; then
    echo "error: docs file not found: $DOCS_HTML" >&2
    exit 1
fi

echo "=== Uploading BlockerD Portal Documentation to r2://${R2_BUCKET}/${R2_KEY} ==="
npx --yes wrangler r2 object put "${R2_BUCKET}/${R2_KEY}" \
    --file "$DOCS_HTML" \
    --content-type "text/html; charset=utf-8" \
    --remote

echo
echo "Done! Live URL: https://downloads.blockerd.app/${R2_KEY}"
