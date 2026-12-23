#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

version="v$(tr -d '[:space:]' < VERSION)"
website=website
site_host=${KNOOO_SITE_HOST:-root@121.196.108.218}
site_dir=${KNOOO_SITE_DIR:-/www/wwwroot/Knooo.xebron.top}
site_key=${KNOOO_SITE_KEY:-$HOME/.ssh/knooo_deploy_ed25519}
site_url=${KNOOO_SITE_URL:-https://knooo.xebron.top}

test -f "$site_key" || {
  echo "未找到发布密钥 $site_key。" >&2
  exit 1
}

for name in review memory search usage providers; do
  test -s "$website/assets/$version/$name.png" || {
    echo "缺少官网截图 $website/assets/$version/$name.png。" >&2
    exit 1
  }
done

for file in Knooo-Setup-windows-x64.exe Knooo-macOS-universal.dmg; do
  test -s "$website/downloads/$version/$file" || {
    echo "缺少安装包 $website/downloads/$version/$file，请先运行 packaging/prepare-site.sh。" >&2
    exit 1
  }
done

grep -qx "version: $version" "$website/release.yaml" || {
  echo "website/release.yaml 与 VERSION 不一致，请先运行 packaging/prepare-site.sh。" >&2
  exit 1
}

ssh_options=(-i "$site_key" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new)
rsync_shell="ssh -i $site_key -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new"

ssh "${ssh_options[@]}" "$site_host" "mkdir -p '$site_dir'"

rsync -az --delete --delay-updates -e "$rsync_shell" \
  "$website/assets/" "$site_host:$site_dir/assets/"
rsync -az --delete --delay-updates -e "$rsync_shell" \
  "$website/downloads/" "$site_host:$site_dir/downloads/"
rsync -az --delay-updates -e "$rsync_shell" \
  "$website/index.html" \
  "$website/styles.css" \
  "$website/experience.js" \
  "$website/release.yaml" \
  "$site_host:$site_dir/"

ssh "${ssh_options[@]}" "$site_host" \
  "rm -f '$site_dir'/knooo-website-v*.zip"

remote_versions=$(
  ssh "${ssh_options[@]}" "$site_host" \
    "find '$site_dir/assets' '$site_dir/downloads' -mindepth 1 -maxdepth 1 -type d -name 'v*' -printf '%f\n' | sort -u"
)
if [[ "$remote_versions" != "$version" ]]; then
  echo "服务器仍保留非当前版本目录:" >&2
  echo "$remote_versions" >&2
  exit 1
fi

for path in \
  "release.yaml" \
  "assets/$version/review.png" \
  "assets/$version/memory.png" \
  "assets/$version/search.png" \
  "assets/$version/usage.png" \
  "assets/$version/providers.png" \
  "downloads/$version/Knooo-Setup-windows-x64.exe" \
  "downloads/$version/Knooo-macOS-universal.dmg"; do
  curl -fsS -I --max-time 30 "$site_url/$path" >/dev/null
done

echo "官网 $version 已增量同步到 $site_url，旧版本目录和网站压缩包已清理。"
