#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

version="v$(tr -d '[:space:]' < VERSION)"
website=website

if [[ ! -f "$website/index.html" || ! -f "$website/release.yaml" ]]; then
  echo "未找到本地官网目录 $website，官网源码不进入主仓库。" >&2
  exit 1
fi

for name in review memory search usage providers; do
  test -s "$website/assets/$version/$name.png" || {
    echo "缺少官网截图 $website/assets/$version/$name.png，请先运行 packaging/capture-site-screenshots.sh。" >&2
    exit 1
  }
done

mkdir -p "$website/downloads/$version"
gh release download "$version" \
  --repo xiejun23/Knooo \
  --dir "$website/downloads/$version" \
  --pattern 'Knooo-Setup-windows-x64.exe' \
  --pattern 'Knooo-macOS-universal.dmg' \
  --pattern 'SHA256SUMS.txt' \
  --clobber

(
  cd "$website/downloads/$version"
  grep -E 'Knooo-(Setup-windows-x64\.exe|macOS-universal\.dmg)$' SHA256SUMS.txt |
    sha256sum --check --status -
  rm -f SHA256SUMS.txt
)

python3 - "$website" "$version" <<'PY'
import hashlib
import re
import sys
from pathlib import Path

website = Path(sys.argv[1])
version = sys.argv[2]
index_path = website / "index.html"
release_path = website / "release.yaml"

index = index_path.read_text(encoding="utf-8")
index = re.sub(
    r"assets/v[^/]+/(review|memory|search|usage|providers)\.(?:webp|png)",
    rf"assets/{version}/\1.png",
    index,
)
index = re.sub(r"downloads/v[^/]+/", f"downloads/{version}/", index)
index = re.sub(
    r"https://github\.com/xiejun23/Knooo/releases/tag/v[0-9A-Za-z.+-]+",
    f"https://github.com/xiejun23/Knooo/releases/tag/{version}",
    index,
)
index = re.sub(r">v\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?<", f">{version}<", index)

for name in ("review", "memory", "search", "usage", "providers"):
    digest = hashlib.sha256((website / "assets" / version / f"{name}.png").read_bytes()).hexdigest()[:10]
    index = re.sub(
        rf"(assets/{re.escape(version)}/{name}\.png)\?v=[0-9a-f]+",
        rf"\1?v={digest}",
        index,
    )

index_path.write_text(index, encoding="utf-8")

release = release_path.read_text(encoding="utf-8")
release, count = re.subn(
    r"(?m)^version:\s*v\S+",
    f"version: {version}",
    release,
    count=1,
)
if count != 1:
    raise SystemExit("release.yaml 缺少 version 字段")
release_path.write_text(release, encoding="utf-8")
PY

find "$website/assets" -mindepth 1 -maxdepth 1 -type d -name 'v*' ! -name "$version" -exec rm -rf {} +
find "$website/downloads" -mindepth 1 -maxdepth 1 -type d -name 'v*' ! -name "$version" -exec rm -rf {} +
rm -f "$website/assets/review.webp" "$website/assets/search.webp"
chmod 644 "$website/index.html" "$website/release.yaml"

echo "官网已准备为 $version，旧版本截图和安装包已从本地站点目录移除。"
