#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "用法: $0 <Knooo 演示地址> <输出目录>" >&2
  exit 1
fi

command -v ego-browser >/dev/null 2>&1 || {
  echo "需要先安装 ego-browser，才能抓取官网截图。" >&2
  exit 1
}

demo_url=$1
output_dir=$2
mkdir -p "$output_dir"

if command -v wslpath >/dev/null 2>&1; then
  output_path=$(wslpath -w "$output_dir" | tr '\\' '/')
else
  output_path=$output_dir
fi

ego-browser nodejs <<EOF
const task = await createTaskSpace("Knooo site screenshots " + Date.now());
let failure;

try {
  const page = task.page("p1");
  await page.goto("$demo_url");
  await page.cdp("Emulation.setDeviceMetricsOverride", {
    width: 1920,
    height: 1230,
    deviceScaleFactor: 1,
    mobile: false,
  });

  await page.waitForSelector("loc=role:heading[name='工作回顾']");
  await page.screenshot({ path: "$output_path/review.png" });

  await page.click("loc=role:button[name='AI 记忆']");
  await page.waitForSelector("loc=role:heading[name='AI 记忆']");
  await page.waitForTimeout(300);
  await page.screenshot({ path: "$output_path/memory.png" });

  await page.click("loc=role:button[name='搜索']");
  await page.waitForSelector("loc=role:textbox[name='搜索关键字']");
  await page.fill("loc=role:textbox[name='搜索关键字']", "Webhook");
  await page.press("loc=role:textbox[name='搜索关键字']", "Enter");
  await page.waitForSelector("text=梳理 Webhook 失败重试和观测");
  await page.waitForTimeout(300);
  await page.screenshot({ path: "$output_path/search.png" });

  await page.click("loc=role:button[name='用量']");
  await page.waitForSelector("loc=role:heading[name='用量']");
  await page.waitForTimeout(300);
  await page.screenshot({ path: "$output_path/usage.png" });

  await page.click("loc=role:button[name='本机设置']");
  await page.waitForSelector("loc=role:button[name='供应商']");
  await page.click("loc=role:button[name='供应商']");
  await page.waitForSelector("text=已添加的供应商");
  await page.waitForTimeout(300);
  await page.screenshot({ path: "$output_path/providers.png" });
} catch (error) {
  failure = error;
}

await task.finish({ keep: [] });
if (failure) throw failure;
EOF

for name in review memory search usage providers; do
  test -s "$output_dir/$name.png" || {
    echo "未生成截图: $output_dir/$name.png" >&2
    exit 1
  }
  chmod 644 "$output_dir/$name.png"
done

echo "官网截图已生成到 $output_dir"
