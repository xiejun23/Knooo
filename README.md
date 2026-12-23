<div align="center">
  <img src="ui/src/assets/eagle.png" width="100" height="100" alt="Knooo">
  <h1>Knooo</h1>
  <p><strong>让知识成为一种可以被看见的回声</strong></p>
  <p>为开发者打造的本地 AI Agent 会话搜索与工作回顾桌面应用</p>
  <p>
    <a href="https://github.com/xiejun23/Knooo/actions/workflows/checks.yml"><img src="https://github.com/xiejun23/Knooo/actions/workflows/checks.yml/badge.svg" alt="Build and test"></a>
    <a href="https://github.com/xiejun23/Knooo/releases/latest"><img src="https://img.shields.io/github/v/release/xiejun23/Knooo" alt="Latest release"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License"></a>
  </p>
  <p>
    <a href="https://github.com/xiejun23/Knooo/releases/latest/download/Knooo-Setup-windows-x64.exe"><img src="docs/assets/windows-download.svg" width="224" height="44" alt="下载 Windows x64 安装版"></a>
  </p>
  <p>
    <a href="https://knooo.xebron.top/">官网下载</a> ·
    <a href="https://github.com/xiejun23/Knooo/releases/latest/download/Knooo-macOS-universal.dmg">下载 macOS 通用版</a> ·
    <a href="https://github.com/xiejun23/Knooo/releases/latest">便携版与其他下载</a> ·
    <a href="CHANGELOG.md">版本记录</a>
  </p>
</div>

## 快速开始

1. **安装 Knooo。** Windows x64 用户运行 `Knooo-Setup-windows-x64.exe`。macOS 13 及以上用户打开 `Knooo-macOS-universal.dmg`，将 Knooo 拖入「应用程序」。Apple 芯片和 Intel Mac 使用同一个文件。
2. **打开「会话」。** 从 Windows 开始菜单或 Mac 的「应用程序」启动 Knooo。应用会自动读取本机支持的 Agent 会话。若没看到某段历史，可点「扫描来源」查看读取状态。
3. **搜一段旧对话。** 在「搜索」输入记得的关键词，从结果直接跳到命中的原文。浏览和搜索无需配置模型。

想生成第一份工作回顾，可以在「本机设置 → 供应商」添加或导入连接，再到「工作回顾」右上角选择回顾模型并启用。可以跟随供应商默认模型，也可以固定某个已选模型。保存后，对一条会话点击「立即提炼」。

## 你可以用 Knooo 做什么

- **找回上下文。** 在 Codex、Claude Code、Antigravity、Gemini CLI 等 Agent 的会话里搜索关键词，也可在 Windows 查看运行中的 WSL 发行版里的会话。
- **回顾项目进展。** 按项目查看做过哪些事、采用了什么方法、结果如何，并点开原文核对。值得复用的经验可以存入知识库。
- **整理工作报告。** 用已有回顾生成日报、周报、月报或自选日期报告。可从「报告历史」查找成稿或从断点继续生成。重新生成会保留已保存的编辑稿，Markdown 保存目录可在「本机设置 → 系统设置」中选择。
- **核对模型费用。** 「用量」统计当前 Knooo 工作区发起的工作回顾、AI 记忆、会话提炼、报告生成和连接测试。可按时间查看 Token 和请求次数趋势，并按连接和模型核对费用。供应商返回金额时优先使用该金额，其余请求自动按网关目录价、已收录的官方价或模型公开参考价估算，历史用量也可补算。人民币和美元分别汇总，有协议价时可选填自定义单价。无法计价的请求会显示为「费用未知」。

会话原文和工作记录保存在本机。使用模型提炼时，所选会话内容会发送给你配置的模型服务。报告使用模型综合时，发送的是回顾摘要。

## 独立的模型与额度

「工作回顾」和「AI 记忆」都可以单独启用。两者各自从会话提炼内容，分别保存进度，允许使用不同供应商或同一供应商下的不同模型。固定的模型被移除后，需要重新选择。

在各自页面右上角设定每日或每月费用上限和币种，也可在「用量 → 额度与汇率」统一管理。上限填 0 表示不限。顶部两个圆环分别显示当前周期用量，切换模型、供应商或筛选时间不会重置账本。

- 费用按发起请求的功能入账。自动和手动回顾使用工作回顾额度，自动和手动观察使用 AI 记忆额度。其余单次会话提炼、报告生成和连接测试可在「其他调用」中查看。
- 达到上限只暂停对应功能的付费请求。单次费用在请求结束后才可得知，最后一次可能超出余额。费用未知的记录保留请求数，不计入已用金额。汇率与模型单价由两项共用。
- 旧版账单保留为「旧版未分类」，不重复扣入新额度。原来只配 AI 记忆时由它继承原上限，其他情况由工作回顾继承。若原先两者都配置了且有总上限，AI 记忆使用付费模型前需单独设置上限或明确选择「不限」。

## AI 记忆

在「AI 记忆」右上角或「本机设置 → 供应商 → AI 记忆」选择观察模型。可以从供应商的已选模型中单独指定一个成本较低的模型，不影响供应商默认模型或工作回顾。自动观察默认关闭。

1. 打开「观察进度」，在任一会话旁点「输入预览」。本地规则会过滤系统包装、私密标记、寒暄和重复过程，遮盖常见凭据，预览最多显示 8 条有效消息。预览不调用模型。
2. 点「立即提炼」把过滤后的对话发送给选定的供应商。可选开启自动观察，Knooo 运行时按最后活跃时间筛选指定范围内所有项目的未归档会话，在静默两小时后处理。首次可能读取整段历史，之后按进度增量提炼，必要时带上相邻问答。敏感内容可能无法全部识别，请在启用前先归档不希望处理的会话。
3. 在「记忆库」查看决策、做法、结果和经验，点击消息编号核对原文。每条观察须引用用户和助手的消息，仍可能存在模型误判。隐藏会将该条观察从索引移除，可随时恢复。原会话、工作回顾和知识库条目独立保留。
4. 在「质量检查」按项目、Agent 和日期筛选。依据失效或缺少有效结论的观察不进入索引。同一项目在相同问题上采用不同做法时，可展开两条记忆对照原文。观察模型按生成时记录的模型名分组，处理的样本可能不同，不能直接按数量判断模型优劣。
5. 在「召回预览」选择项目，输入问题后展开排序分，查看文本、来源、状态、项目和时间各自的贡献。「自动接续」按当前路径、索引和篇幅生成启动预览，实际注入需要客户端启用钩子。项目摘要优先人工知识，最多附上 3 条 AI 观察。超过 14 天没有更新的待跟进观察仍可主动检索，但不再进入摘要。
6. 从项目摘要或检索结果点「加入测试」，以这条记忆为目标，写下你实际会问的问题。打开「召回测试」或点「重新测试」，即可对比首次和当前的前五排名。目标隐藏、归档、移除或内容改变后会排除该样本。统计只代表你选定的问题。

质量检查、召回预览和复测均在本机运行，不调用模型。只有主动保存的测试问题会进入测试集，每个项目最多 30 条。请勿填写敏感信息，可随时移除测试。观察记录、进度、设置和测试集保存在本机工作区，当前成果备份不包含这些数据。

## Agent 接入与工作回顾

「本机设置 → 系统设置」只列出检测到的 MCP 客户端。点击图标可写入或移除 Knooo 的配置。工作回顾按有会话记录的来源显示图标，可多选，点「全部」清除筛选。悬停或用键盘聚焦图标可查看环境、会话数量和最近项目。Windows 下的 WSL 客户端共用一个标签，各发行版独立接入。

| 支持范围 | 客户端 |
| --- | --- |
| MCP 接入和会话读取 | Claude Code、Codex、Pi、WorkBuddy、DeepSeek Harness、Antigravity、Gemini CLI、GitHub Copilot CLI、Qwen Code、Cursor、Kimi Code、CodeBuddy、OpenClaw、oh-my-pi、Factory Droid、Qoder、Qoder CN、OpenCode、Hermes Agent、Cline CLI、Cline（VS Code）、Roo Code |
| 仅 MCP 接入 | Windsurf、Kiro、TRAE、TRAE CN、Claude Desktop、VS Code（已有本地 MCP 配置）、Zed |

会话读取依赖本地记录。Cursor 读取 Agent 的 JSONL 导出，OpenClaw 读取 JSONL 历史，OpenCode 读取 SQLite，Cline 和 Roo Code 扩展读取 VS Code 的本地任务记录。没有时间戳的导出优先使用会话时间，缺失时使用文件修改时间。接入 MCP 会向对应客户端开放 Knooo 记忆，与导入历史会话相互独立。

### 在 Codex 和 Claude Code 之间接续工作

在「本机设置 → 系统设置 → Agent 记忆服务」勾选 Codex CLI 或 Claude Code 主配置时，Knooo 同时安装 `SessionStart` 和 `Stop` 钩子。已接入旧版 MCP 的客户端可点「启用自动接续」。取消勾选会移除 Knooo 的服务和钩子，保留其他插件的钩子。其他客户端仍可通过 MCP 工具按需检索和写回。

- 客户端需允许运行钩子。Codex 请用 [`/hooks`](https://developers.openai.com/codex/hooks/) 核对并信任 Knooo 的两个命令，安装位置改变后可能需要重新确认。Claude Code 遵循[本机钩子设置](https://code.claude.com/docs/en/hooks)。页面的「已配置」仅说明文件已写入。
- 每轮回复结束时，在本机保留最后一段有效回复的摘录，最多 480 个字符。跳过围栏代码和标有 `<private>` 的回复，遮盖常见凭据。每个项目只有一条临时交接，24 小时后停止召回，下次同步索引时清理。摘录未经核验，不进入长期知识库。
- 新会话启动时读取同一项目物理根目录的交接和现有摘要。Git 子目录共用仓库根目录，非 Git 目录按实际路径区分。不同工作树不会自动互传临时交接。钩子不扫描全部历史，也不调用模型。匹配不到项目、索引不可用或没有可用内容时静默跳过。
- 钩子和 MCP 返回的数据会进入客户端上下文，可能随请求发送至客户端使用的模型。凭据过滤无法覆盖所有敏感内容。只在信任的客户端启用接续。
- `search_memory` 默认需要 `cwd`，`get_timeline` 也可用有效的 `anchor_id` 定位项目。跨项目查询要明确传 `scope="all"`。这是默认检索范围，已接入的客户端仍能主动请求其他项目的数据。
- `save_knowledge` 写入的内容按候选知识处理，省略状态时默认为 `observed`。可在知识库或 MCP 检索中查看，自动接续不会把它当作已核验的做法。需要持续保留的经验可从有原文依据的回顾中加入知识库。

## 为什么叫 Knooo

一次排查可能花了一下午。几周后再遇到相似的问题，你可能想找回当时试过什么、为什么选了这个方案，以及最后是怎么验证的。Knooo 让这些留在旧对话里的经验能在下一次工作中派上用场。

名字取意于 **Knowledge（知识）**、**Observer（观察者）** 和 **Orbit（轨道）**。从会话里观察工作的经过，把值得复用的知识连同依据留下来，让它在下一次需要时回到手边。

## 源码开发

```bash
make ui-install   # 安装前端依赖
make dev          # 构建前端并启动本机预览
make test         # 运行前端类型检查与全部 Go 测试
make package-win  # 交叉编译 Windows 便携版与安装包
make package-mac  # 在 macOS 构建通用磁盘映像
```

[版本记录](CHANGELOG.md) · [安全策略](SECURITY.md) · [提交反馈](https://github.com/xiejun23/Knooo/issues) · [构建与发行](packaging/README.md)
