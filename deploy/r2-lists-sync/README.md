# Self-Hosted Daily Blocklist Sync to Cloudflare R2 (Raspberry Pi)

Runs `scripts/sync-lists-r2.sh` once per day on your Raspberry Pi at `03:15` using `rclone` (zero Node.js required, $0/month).

## 1. Create a Scoped Cloudflare R2 API Token
1. In Cloudflare Dashboard → **R2 Object Storage** → **Manage R2 API Tokens** → **Create API token**:
   - Permissions: **Object Read & Write**
   - Specify bucket: **`blockerd-downloads`**
2. Save the **Access Key ID**, **Secret Access Key**, and your **Cloudflare Account ID**.

## 2. Configure `rclone` on Your Raspberry Pi
```bash
sudo apt-get update && sudo apt-get install -y rclone curl
sudo rclone config create r2 s3 \
  provider Cloudflare \
  access_key_id "<R2_ACCESS_KEY_ID>" \
  secret_access_key "<R2_SECRET_ACCESS_KEY>" \
  endpoint "https://<CLOUDFLARE_ACCOUNT_ID>.r2.cloudflarestorage.com" \
  acl private
```

## 3. Install the Script & Daily Systemd Timer
From your Mac (inside `blocker-1`):
```bash
scp -r scripts/sync-lists-r2.sh \
    internal/blocklist/catalog.json \
    deploy/curated-lists \
    deploy/r2-lists-sync/blockerd-lists-sync.service \
    deploy/r2-lists-sync/blockerd-lists-sync.timer \
    pi@raspi-400.local:/tmp/
```

On your Raspberry Pi:
```bash
sudo install -m 755 /tmp/sync-lists-r2.sh /usr/local/bin/sync-lists-r2.sh
sudo mkdir -p /usr/local/internal/blocklist /usr/local/deploy
sudo install -m 644 /tmp/catalog.json /usr/local/internal/blocklist/catalog.json
sudo cp -r /tmp/curated-lists /usr/local/deploy/curated-lists
sudo install -m 644 /tmp/blockerd-lists-sync.service /etc/systemd/system/
sudo install -m 644 /tmp/blockerd-lists-sync.timer /etc/systemd/system/

sudo systemctl daemon-reload
sudo systemctl enable --now blockerd-lists-sync.timer

# Run an immediate first sync and watch logs:
sudo systemctl start blockerd-lists-sync.service
sudo journalctl -u blockerd-lists-sync.service -n 50 --no-pager
```

Verify live on Cloudflare R2:
```bash
curl -fsSI https://downloads.blockerd.app/lists/default.txt
curl -fsSL https://downloads.blockerd.app/lists/catalog.json | head -n 20
```
