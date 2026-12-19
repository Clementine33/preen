<div align="center">

<img src="frontend/web/public/favicon.svg" alt="Preen Logo" width="96" height="96" />

# Preen

**面向同人音声的自托管媒体库、在线播放器与批量整理工作台**

[![Release](https://img.shields.io/github/v/release/Clementine33/preen?style=flat-square&color=4c8bf5)](https://github.com/Clementine33/preen/releases)
[![License](https://img.shields.io/github/license/Clementine33/preen?style=flat-square)](LICENSE)
[![Docker](https://img.shields.io/badge/Docker-linux%2Famd64-2496ed?style=flat-square&logo=docker&logoColor=white)](docs/docker.md)
[![Desktop](https://img.shields.io/badge/Desktop-Windows-555?style=flat-square)](docs/desktop.md)

</div>

---

Preen 将**媒体库管理**、**多端在线播放**与**可视化批量整理**整合在一起，提供开箱即用的桌面客户端与容器化自托管部署。所有破坏性整理均遵循**先预览、再执行、默认可逆**的设计原则。

## 核心亮点

| 模块 | 能力概览 |
| :--- | :--- |
| **媒体库与元数据** | 支持多根目录（HDD / SSD / 远程库独立并发策略），自动绑定 `RJ` 目录并跳过符号链接；从 DLsite 拉取元数据与封面（默认简体中文标签、保留日文原标题与社团，支持出站代理），自动解析日语和中文原作、独立语言版本与译作，串成**多版本树与翻译链**；可用任一版本的作品号查找同组作品，按「多版在库」筛选。 |
| **自动扫描与入库整理** | 按库开关**自动扫描**（默认关闭，仅标脏并在醒盘时机补扫，绝不唤醒休眠硬盘）；开启**入库整理**后，新收录副本可无人值守自动刷新元数据并重命名，未通过项统一进入待处理清单交由工作集接管。 |
| **播放、阅读与悬浮歌词** | 在线播放音频与视频、浏览高分图与文本台本；按演绎版本独立记录进度与听完标记，跨设备同步格式偏好与默认库；自动匹配歌词，支持网页画中画与桌面端原生悬浮歌词窗（`Preen 歌词`），并针对移动端底栏与手势优化。 |
| **工作集批量整理** | **媒体库即工作台**：勾选一批作品即可在文件编辑、音频转换与目录重命名间共享复用。所有目录内改名/移动/删除自动防越界覆盖，删除与淘汰音轨默认移入同级 `Delete/` 回收目录。 |

<details>
<summary>展开查看整理工作流细节（音频转换 · 目录重命名 · 日常维护）</summary>

- **音频转换（先生成计划、审阅后再执行）**：按“无音效”路径标签与“其他版本”目录标签自动分区，分别声明目标形态（无损 `WAV`/`FLAC` 或指定码率 `MP3`/`AAC`/`Opus`）；严格以合格无损为源，提供严格模式与按可用源模式，支持全局默认、单目录覆盖与批量编辑，旧音频可选软删除至 `Delete/` 或硬删除。
- **目录重命名**：支持 `{rj}`、`{title}`、`{circle}`、`{voice_actors}`、`{language}`、`{release_date}` 模板与多声优分隔符，可选剔除 `【…】`、`~…~` / `～…～`、`《…》` 括注；支持单目录覆写，修改目标名中的 `RJ` 号可同步改绑作品。
- **筛选、个人数据与维护**：支持按社团、声优、官方/个人标签、分级、语言、评分、收藏与收听状态筛选；支持 1–10 分评分、评语、收藏夹与拖拽排序合集；设置页提供先预览后执行的手动记录清理、浏览器本地启动更新提示开关及诊断日志一键导出（**Settings → Maintenance → Diagnostic log → Export**）。

</details>

## 浏览器配套脚本

> 配套油猴脚本 [**Preen Helper**](https://github.com/Clementine33/preen-helper) 可连接 DLsite、South-Plus 与本地 Preen 媒体库，在浏览作品页或帖子时悬浮展示 Preen 收录状态、评分与封面预览，并支持版本链切换、ASMR.one 探测与 `RJ` 号快查。
>
> 安装 [Tampermonkey](https://www.tampermonkey.net/) 等脚本管理器后即可一键安装（支持自动更新）：[**jsDelivr 一键安装（推荐）**](https://cdn.jsdelivr.net/gh/Clementine33/preen-helper@release/preen-helper.user.js) ｜ [**GitHub Raw（备用）**](https://raw.githubusercontent.com/Clementine33/preen-helper/release/preen-helper.user.js)

## 快速开始

### 方式一：桌面客户端（开箱即用）

桌面客户端内置并自动托管后台服务，提供原生悬浮歌词窗（Windows 支持透明置顶与锁定鼠标穿透；Linux/Wayland 为深色背景，可配合合成器规则置顶），详见 [桌面端文档](docs/desktop.md)：

- **Windows 便携版**：从 [GitHub Releases](https://github.com/Clementine33/preen/releases) 下载 `preen-<version>-windows-amd64.zip` 与 `SHA256SUMS`，校验解压到可写目录后运行 `preen-desktop.exe`（内置 FFmpeg/FFprobe，需 Microsoft Edge WebView2 Runtime）。
- **Arch Linux**：支持本地构建并安装 pacman 包（复用系统 FFmpeg 与 GStreamer）。

<details>
<summary>在局域网浏览器中访问桌面端托管的服务</summary>

桌面端默认仅监听 `127.0.0.1` 并生成临时密钥。如需局域网访问：

1. 编辑首次启动后生成的数据目录 `config.json`：
   - **Windows 便携版**：`preen-desktop.exe` 同级的 `data/config.json`
   - **Linux 桌面版**：`${XDG_DATA_HOME:-~/.local/share}/preen/config.json`
2. 开启 `allow_lan`，配置固定非零端口与访问密钥（也可通过环境变量 `PREEN_TOKEN` 提供）：

```json
{
  "server": {
    "allow_lan": true,
    "port": 8765,
    "token": "your-strong-random-token"
  }
}
```

3. 完全退出并重启桌面端，即可通过 `http://<局域网IP>:8765` 访问并使用设置的 `token` 登录。

</details>

### 方式二：Docker 部署（自托管）

提供 `linux/amd64` 镜像 `ghcr.io/clementine33/preen:<version>`（非 root `1000:1000` 运行、只读根文件系统，内置最小编解码白名单 FFmpeg）。推荐使用仓库中的 [compose.yaml](compose.yaml) 与 [`.env.example`](.env.example)，或直接通过 `docker run` 启动：

```sh
# 1. 生成并妥善保存访问密钥（容器日志不会打印密钥）
openssl rand -hex 32

# 2. 启动容器（将 <version> 替换为具体版本如 0.3.0，<YOUR_PREEN_TOKEN> 替换为密钥）
docker run -d \
  --name preen \
  -p 127.0.0.1:8765:8765 \
  -e PREEN_TOKEN="<YOUR_PREEN_TOKEN>" \
  -v ./data:/data \
  -v /srv/media/audio:/media/audio \
  --restart unless-stopped \
  ghcr.io/clementine33/preen:<version>
```

> **提示**：Compose 部署须在 `.env` 中显式填写 `PREEN_VERSION` 与 `PREEN_TOKEN`（不建议长期依赖 `latest`）；首次启动前请确保 `./data` 对容器内 `1000:1000` 可写；如需局域网访问，将端口映射改为 `8765:8765` 或 `<宿主机局域网IP>:8765:8765`。完整说明见 [Docker 部署文档](docs/docker.md)。

## 服务端配置

支持通过 `config.json`、启动参数或环境变量配置（完整契约见 [API 文档](docs/api.md) 与 [通用约定](docs/api/common.md)）：

| 配置项 / 环境变量 | 说明 |
| :--- | :--- |
| `server.allow_lan` / `--allow-lan` | `false` 仅监听 `127.0.0.1`，`true` 允许局域网访问 `0.0.0.0` |
| `server.port` / `--port` | HTTP 监听端口（本地模式 `0` 为随机端口，局域网模式须固定） |
| `server.token` / `PREEN_TOKEN` | 网页登录与 API 共享访问密钥（局域网模式必填，环境变量优先） |
| `prune.no_effect_tags` / `prune.other_tags` | 转换任务“无音效”与“其他版本”默认分类标签 |
| `PREEN_DATA_DIR` | 数据库与 `config.json` 存储目录 |
| `PREEN_LOG_LEVEL` | 后端日志级别（`debug` / `info` / `warn` / `error`，默认 `info`） |

## 升级与回退

升级保留 **v0.2.0+** 数据。

- **升级**：完全退出 Preen 并备份整个数据目录后再替换程序或镜像。若数据库结构有变更，首次启动前会自动将旧库备份至数据目录的 `backups/`（如 `cache.db-v8-….db`），备份或迁移失败将中止启动且备份不会自动清理。
- **回退**：新版本数据库不可被旧程序直接打开。如需回退（升级后的改动将丢失），请完全退出 Preen，移走 `cache.db` / `cache.db-wal` / `cache.db-shm`，将对应旧版备份复制为 `cache.db` 后用旧版本启动。

> 数据库备份不包含媒体文件。数据目录路径与升级步骤详见 [桌面端文档](docs/desktop.md#data-and-logs) 与 [Docker 部署文档](docs/docker.md#upgrade)。

### 从 v0.2.x 升级后修复旧作品的版本关系

旧版可能把独立中文版标成原作，或只保留多语商品的部分版本。数据库升级不会联网，旧清单丢失的日语编号需要从 DLsite 重新获取。在完成全部刷新之前，部分带中文字幕的原作会暂时没有版本树，也不出现在「多版在库」结果中，这不代表数据丢失。

1. 在工作集中选择已有作品目录，建议分批覆盖所有媒体库。至少选中疑似误判的作品和已持有的其他版本，包括日语版。只按中文筛选会漏掉语言为空或标为日语的作品。
2. 在「识别」设置中将「刷新范围」改为「全部刷新」，应用设置后重新生成计划并执行。只修复元数据时可关闭封面下载。「只补缺失」会跳过已有清单，「刷新动态数据」取不到静态清单，重扫只更新库存。
3. 在执行结果中展开失败项，按作品号重试「全部刷新」。例如修复后，`RJ01018467` 的简中栏应显示自身，日语栏应显示 `RJ01018238`。若来源持续不可用或条目相互矛盾，归属可能仍无法确认。

刷新范围由所有识别记录共用。修复后可改回原来的设置。刷新保留首次收录时间、个人资料、合集、收听进度和副本绑定，不会为外部编号创建作品或重命名目录。

## 相关文档

| 文档 | 内容 |
| :--- | :--- |
| [桌面端文档](docs/desktop.md) | Windows 便携版、Arch Linux 打包、数据/日志路径、局域网访问与歌词窗 |
| [Docker 部署文档](docs/docker.md) | Compose 部署、非 root 与只读根文件系统、升级回退与本地构建 |
| [API 文档](docs/api.md) | HTTP / SSE 接口契约索引（含 [通用约定](docs/api/common.md)） |
| [领域术语表](CONTEXT.md) | 核心概念与命名约定 |

## Roadmap

- [ ] 自动解压
- [ ] 作品位置移动

## 致谢

感谢以下开源项目带来的启发：

- [Number178/kikoeru-express](https://github.com/Number178/kikoeru-express)
- [Sakyoriii/prekikoeru](https://github.com/Sakyoriii/prekikoeru)

## 免责声明与开源协议

- 本项目仅作为本地媒体库管理与整理工具，本身不包含、不分发任何受版权保护的媒体内容或违法数据，请在遵守当地法律法规的前提下仅用于管理个人合法资料。
- 默认配置下文件删除与音频淘汰均移入 `Delete/` 回收目录以保证可逆；进行批量整理或开启硬删除前请务必做好备份，开发者不对因操作不当、配置变更或环境异常导致的数据损失负责。
- 本项目基于 [GNU General Public License v3.0 (GPL-3.0)](LICENSE) 协议开源。
