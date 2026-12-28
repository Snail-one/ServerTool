# ServerTool

ServerTool 是一个面向 Linux 服务器的交互式管理工具，提供 SSH 配置、容器管理、Go 和 Node.js 多版本管理和常用系统工具安装。使用 Go 编写，由原 `snail_tool.sh` 重写而来，保留中文交互菜单，并按功能模块组织代码。

支持 Linux **amd64 / arm64**。安装后的命令为 `snail`，通过 `sudo snail` 进入菜单。

## 快速开始

### 安装并启动

安装或更新到最新正式版：

```bash
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh
```

安装指定版本（以下以 `v1.2.0` 为例，请替换为需要的 Release 标签）：

```bash
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh -s -- v1.2.0
```

系统没有 curl 时：

```bash
wget -qO- https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh
```

安装脚本会自动识别架构，校验 Release 提供的 SHA-256，并安装到 `/usr/local/sbin/snail`。

启动交互菜单：

```bash
sudo snail
```

### 独立 SSH 管理脚本

无法安装主程序或主程序未提供二进制的平台，可以直接远程执行独立 SSH 管理脚本（提供 SSH 公钥、安全策略、查看生效配置、Root 登录策略及清理功能）：

```bash
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/ssh.sh | sudo sh
```

系统没有 curl 时：

```bash
wget -qO- https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/ssh.sh | sudo sh
```

Termux 中无需 root，安装 OpenSSH 后直接执行：

```bash
pkg install openssh
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/ssh.sh | sh
```

### 使用要求

- 交互菜单、安装、更新和卸载需要 root 权限；帮助和版本查询无需 root。
- 通过 `sudo` 启动时，写入用户目录的功能以 `SUDO_USER` 为目标用户。
- 菜单输入 `0/q` 返回上一级，在主菜单输入则退出，也支持 `exit`。等待输入时按 `Ctrl+C` 会退出整个会话并恢复终端。外部命令保留自身的中断处理。
- 字母快捷键在当前页面内生效，常用约定为 `v` 查看、`e` 编辑/启用/设置、`c` 清理/清除/清空、`d` 删除、`r` 刷新/重启/还原、`s` 保存/启停、`a` 添加/全部；完整约定见 [开发规范](docs/DEVELOPMENT.md)。
- 在系统 Nginx 菜单确认保存后，按 `Ctrl+C` 会等本次保存或回滚结束再退出。已确认的变更仍可能生效。
- 工具持久数据统一使用 `/var/lib/snailtool/`，防火墙、SSH、Docker、Nginx 和 UPS 的备份分别归入 `backups/` 下对应模块目录，并保留来源路径。目录按需创建；备份和恢复仅使用新位置，不迁移旧备份。旧位置备份可通过“清理备份 → 清理旧备份”查看完整清单，确认后删除。系统服务配置仍保留在各自原位置。
- 防火墙、SSH、Docker 对每个来源配置文件保留最近 10 份历史备份，新备份保存成功后自动淘汰超额旧备份；UPS 首次备份单独保留。

```bash
snail --help
snail --version
```

## 功能概览

| 模块 | 主要能力 |
| --- | --- |
| 防火墙管理 | 统一管理 nftables 访问规则：公网 / 内网端口、IPv4 / IPv6 内网 IP 范围及规则配置（来源、目标、网卡、端口，放行或拒绝），支持批量编辑、排序、精确删除、草稿预览及一次保存加载，合并相同策略摘要并兼容旧任意来源规则转换，重建时未转换的旧规则不保留；控制外部 ICMP / ICMPv6 回显请求（Ping）；实时查看完整规则及流量计数，支持切换规则表；支持开关规则中的数据包及字节统计；汇总已加载端口及规则配置；自动联动 SSH 端口放行；一键移除本工具规则并恢复首次快照中的配置和开机自启 |
| SSH 管理 | 查看、添加和删除公钥，配置随机端口、禁用密码登录，单独管理 Root SSH 登录策略，查看生效配置 |
| 配置管理 | 管理 Bash、Bash 自动补全、Vim、tmux 状态栏和用户 HTTP/HTTPS 代理，写入或重新写入托管配置前显示当前状态并确认，按 `m` 预览并批量升级旧配置标记 |
| 系统工具 | 单独或批量安装常用命令行工具，管理软件包自动更新、Swap 和 UPS（NUT），查看本次启动信息 |
| 开发环境 | 主菜单第 7 项，管理 Go 和 Node.js 官方版本，支持安装、更新、切换、环境修复和卸载，支持安装 C/C++ 编译工具（gcc / g++ / make）、汇编开发工具（NASM / GNU Binutils / GDB / 交叉工具链 / QEMU），以及彻底删除 VS Code Server |
| 网络管理 | 安装和管理 WireGuard，通过系统软件源安装 tcpdump、TShark、vnStat，支持基础抓包、保存抓包文件和查看 vnStat 网络流量 |
| 容器管理 | 主菜单第 3 项“应用服务”中的容器管理，管理 Docker/Podman 容器和 Compose 项目，配置或单独移除 Docker 服务代理、构建与容器代理及日志轮转，清理资源 |
| Nginx 管理 | 主菜单第 3 项“应用服务”中的 Nginx，分为系统 Nginx 和容器内 Nginx 两种管理方式；管理站点、反向代理、静态网站、acme.sh 证书签发、自动续签及按证书重载服务和容器、TCP/UDP 转发、全局配置和日志，支持系统与容器共用统一 SSL 证书库、acme.sh 证书申请（可选择 Let's Encrypt、ZeroSSL、Google Trust Services、Buypass、SSL.com 或自定义 ACME 目录；DNS 验证支持 Cloudflare、NameSilo、阿里云、腾讯云 DNSPod、AWS Route 53，并提供 acme.sh DNS API 文档链接）、证书导入与证书管理、容器端口选择、容器安装及 Compose 管理、容器配置检查与重载、批量编辑、配置检查及失败回滚 |
| 清理配置 | 按项或全部清理 SSH、Vim、Bash、代理、tmux、防火墙、UPS、Docker、Nginx、Go 和 Node.js 环境配置，支持备份清理 |

项目架构、读写目录、调用的外部程序及清理范围见 [架构与清理说明](docs/ARCHITECTURE.md)。

### 系统 Nginx 默认兜底

系统 Nginx 信息卡会显示监听端口，按端口和协议列出并合并重复的 IPv4/IPv6 通配地址；读取 `nginx -T` 失败时显示检测失败提示。

在「系统 Nginx → 站点与转发」输入 `a` 可选择添加反向代理、静态网站、stream 转发，或创建/恢复默认兜底配置。添加反向代理、静态网站或导入 HTTP 站点时，工具也会检查兜底文件，缺失时随站点一起预览和保存。单独添加 Stream 转发不会创建兜底。

- 默认路径为 `/etc/nginx/snailtool/http/00-default.conf`，实际位置跟随主配置目录。兜底状态单独显示，不参与站点批量启停。
- 兜底监听 IPv4 和 IPv6 的 80、443 端口。未匹配的 HTTP 请求会被直接关闭，未知或缺失 SNI 的 TLS 握手会被拒绝。兜底无需证书，业务站点仍需自行配置 HTTPS 和相应的监听地址。
- 模板需要 IPv6、SSL、HTTP/2 和 `http2 on` 指令支持。创建或恢复默认兜底时如果检测到其他生效配置也声明了 `default_server`，会在确认前列出冲突配置并一并停用：`sites-enabled` 中的软链接只移除启用链接、保留原文件；普通配置文件移出启用目录到 `<配置目录>/snailtool/disabled/`。校验或重载失败会恢复被停用的配置并回滚整批变更。

### 容器 Nginx 站点端口

在「站点管理」添加静态网站或反向代理时，可以分别填写 HTTP 和 HTTPS 监听端口，默认值为 80 和 443。已有站点从「站点详情 → 站点设置」修改端口或切换强制 HTTPS。多个域名可以共用同协议端口。

- Host 模式直接监听宿主机端口。默认兜底仍占用 HTTP 80 和 HTTPS 443，自定义端口不会自动增加兜底规则。
- Bridge 模式下输入容器端口，或用 `#1` 等序号选择已发布的 TCP 映射。未映射的端口可用于容器网络内访问。以宿主机 `8443 → 443` 为例，Nginx 监听 443，强制 HTTPS 时浏览器跳转到 `https://域名:8443`。
- 在「服务管理 → 端口映射管理」按列表管理映射：输入序号后选择 1 修改或 2 删除，按 `a` 添加 TCP 映射。页面顶部会显示当前是 Host 网络还是端口映射、网络名称、映射列表和监听地址。此功能只改写本工具生成或旧版本生成且与当前实例匹配的单服务 Compose 配置。端口向所有接口发布，确认差异后会备份配置、重建 Nginx 容器并检查映射。重建会短暂中断服务，失败时会尝试恢复原配置并重建。
- Compose 含自定义内容或与运行中容器不一致时，可在「服务管理 → 重置配置」确认后备份并重置为标准单服务模板；保留容器名称、镜像、当前 TCP 映射和网络模式，移除额外服务、环境变量、自定义挂载等配置，重建并校验容器。指定监听地址会改为所有接口发布，重置前会展示差异并确认。
- HTTP-01 验证需要公网 80 端口能访问验证入口。仅修改站点监听端口不会调整防火墙或外部转发规则。

### 容器 Nginx 默认兜底

Docker 和 Podman 新安装时默认创建同一份兜底，启动前用所选镜像执行 `nginx -t`。宿主机文件 `/var/lib/snailtool/nginx/conf.d/default.conf` 映射到容器内的 `/etc/nginx/conf.d/default.conf`。桥接网络下，只有已发布的端口才对外提供相应的监听。

已有容器可在「站点管理」输入 `d`，或在配置 HTTPS 站点时一起创建。工具会核对配置目录挂载，确认后可替换原版 ServerTool 欢迎页配置，保留静态首页文件。遇到自定义 `default.conf` 时会停止写入。运行中的容器检查或重载失败时会尝试恢复本次修改的文件。

### 新建反向代理

新建反向代理时可选择“公共配置”或“独立配置”：公共配置引用当前实例的公共文件，独立配置把代理参数直接写入站点文件（启用 WebSocket 时仍共用 WebSocket 映射）。系统和容器各自保存一套公共文件，修改时只检查和重载当前实例；新建站点只补齐缺失的公共文件，保留已编辑的内容。已有反代可在站点详情中选择“改为独立配置”或“改为共享配置”切换模式。

- HTTPS 反代默认使用 IPv4 和 IPv6、HTTP/2、TLS 1.2/1.3。HTTP 请求用 308 跳转并保留路径和查询参数，HTTP-01 验证入口在申请证书时按需添加。系统启用 HTTPS 时优先按域名自动匹配统一证书库中的证书（精确域名优先，其次直接上级泛域名）；未匹配到时仍可手动填写已部署的证书链和私钥路径，也可先创建 HTTP 站点，申请或导入证书后再修改启用 HTTPS。
- 容器使用只读挂载的统一证书库。服务域名没有同名证书时，可填写覆盖该域名的证书名称，如 `*.example.com`。
- 请求体上限默认 1G，后端连接超时 10 秒，读写超时 300 秒。默认开启 WebSocket，关闭请求和响应缓冲，支持 SSE 和流式传输。
- HTTPS 模板启用一年 HSTS。权限策略会限制摄像头、麦克风等功能，跨源策略可能影响第三方嵌入和登录弹窗。部署前请核对应用需求。

### 证书验证方式

进入「Nginx → 3 SSL 证书管理」，按 `a` 申请 acme.sh 证书，选择证书提供商后选择验证方式。

- **DNS API 验证**。选择实际托管域名解析的 DNS 服务商，输入 `*.example.com` 和对应的 API 凭据。程序会同时申请 `example.com`。证书可用于 `app.example.com`，更深一级的 `api.app.example.com` 需要单独申请。无需创建 HTTP 站点或开放 80 端口。
- **HTTP-01 验证**。先创建与申请域名匹配的 HTTP 站点，确保域名解析正确，公网 TCP 80 可达。程序会查找运行中的系统 Nginx 和受管理的容器。多个实例匹配时需选择实际对外提供服务的实例。确认差异后，程序按需创建 `common/acme.conf` 并在对应 HTTP 虚拟主机中引用，校验和重载成功后才调用 acme.sh。已有验证入口可以复用。

新建站点不再预置验证块。请保留 HTTP-01 验证入口供自动续签使用。DNS 签发不会修改现有站点或删除以前的验证入口。

在「SSL 证书管理 → 更多配置」更新 acme.sh 时，方式选择页显示当前版本、程序路径和目标目录；确认后执行期间会输出 git 命令或源码归档下载/解压进度，完成后显示新版本。证书列表显示域名、来源、提供商、密钥类型和有效期。剩余不超过 30 天、14 天、7 天时分别显示“即将到期”“需要关注”“紧急”，导入证书也会提示，但不参与自动续签。

「更多配置」按程序与账户（1–2）和定时任务（3–5）分组。证书代理与程序更新代理分别在对应的任务菜单内配置。第 5 项在缺少 cron 时提供安装入口，已安装时显示调度服务状态、证书续签和程序更新任务详情。

首次申请证书时，若没有续签任务文件，会尝试配置每日 03:23 的续签任务。「自动续签配置」第 2 项可以更改每日检查时间，第 3 项选择时区。实际是否续签仍由 acme.sh 判断。在「更多配置 → 3 自动续签配置 → 1」手动关闭后，再次申请证书会保留关闭状态。任务卡片显示配置状态和最近执行结果，cron 一栏单独显示服务运行及开机自启状态。非 systemd 环境会尝试检查 cron 进程，自启状态可能未知。每日任务超过 36 小时、每周任务超过 8 天无执行记录时，已配置的任务会显示提醒，重新配置后从任务文件修改时间重新计时。

「自动续签配置 → 5」立即执行一次续签检查，等同于 `sudo snail renew-certificates`，会处理待执行的部署和重载动作。「自动续签配置 → 6」显示最近 30 次检查结果，包含手动检查。元数据异常的证书会单独报告，其余可用证书继续处理。证书详情显示上次检查、上次确认续签时间、连续失败次数和最近失败摘要。详情选项 5 通过本机 `127.0.0.1:443` 和站点域名核对实际返回的叶证书，泛域名需填写具体站点名。此检查仅覆盖本机该端口。

「更多配置 → 4 自动更新配置」中，1 切换 acme.sh 程序自动更新，2 设置执行时间，3 选择时区，4 配置更新代理，5 立即检查并更新。默认每周日 04:17，支持每天或每周指定一天执行。建议与证书续签错开，避免争用同一把锁。

两项任务独立设置，默认跟随服务器时区。时区列表与 APT 自动更新共用同一套读取和搜索逻辑。优先查询 `timedatectl list-timezones`，命令不可用、执行失败或没有有效结果时，自动读取服务器的 `/usr/share/zoneinfo`。输入 `shangai`、`asia sh` 或 `new york` 可模糊搜索，回车选首条，数字选择当前页条目，`n/p` 翻页，`c` 清除搜索。搜索“跟随”可恢复默认。切换时区会保留原定钟点，不修改系统时区。保存计划不会开启任务，关闭后保留计划。首次申请前若已保存停用的续签计划，需要手动开启。

跟随服务器时直接按 cron 表达式执行。指定时区时，cron 每分钟调用一次系统 `date` 核对当地时间和星期，匹配后才启动 ServerTool，无常驻进程。夏令时切换时，跳过的钟点不会补跑，重复的钟点可能执行两次。建议避开切换时段。

开启后写入 `/etc/cron.d/snailtool-acme-update`，以 root 执行 `snail update-acme`。已有 `.git` 目录且系统有 git 时使用 git 更新，否则使用官方源码归档。每次先查询官方 master 分支的最新提交。Git 模式使用 `git ls-remote`，源码归档模式使用 GitHub API。若本地记录的提交和程序文件摘要均匹配，界面显示“已是最新”，跳过源码下载和替换。旧安装缺少记录时会完整更新一次。需要更新时按该提交下载到临时目录，替换失败会尝试恢复旧版本。远程提交查询失败时保留当前程序并记录错误。自动更新不修改 `AUTO_UPGRADE` 配置，也不启用 acme.sh 自带的自动升级任务，结果记录在 `/var/lib/snailtool/acme-update.json` 并显示在证书管理卡片中。关闭任务可在同一菜单操作，也可手动执行 `sudo rm -f /etc/cron.d/snailtool-acme-update`。

「更多配置 → 4 自动更新配置 → 4 自动更新代理配置」可选择跟随现有配置（默认）、设置专用 HTTP/HTTPS 代理或仅直连，也可切换源码归档的直连重试。专用代理优先于环境变量，仅用于定时任务、立即检查和 `snail update-acme`。它不改变全局代理、手动安装或证书续签。切回跟随模式或选择仅直连会清除专用地址。

「更多配置 → 3 自动续签配置 → 4 证书代理配置」默认关闭，统一控制证书申请、自动和手动续签及 DNS API 验证。开启时可复用当前更新代理地址或输入新的 HTTP/HTTPS 代理地址，确认后独立保存。修改程序更新代理不会改变已保存的证书代理。关闭会清除证书代理地址。ServerTool 仅向 `--issue` 和 `--cron` 子进程传入代理环境变量，代理失败时不主动直连重试。此设置仅影响支持代理环境变量的出站 HTTP/HTTPS 请求，HTTP-01 仍需公网可访问。

「配置管理 → HTTP/HTTPS 代理」只管理当前目标用户的 shell 配置。跟随现有配置时，acme.sh 程序更新优先使用调用者或进程的代理环境变量，再读取当前目标用户的 `.bashrc`。定时任务以 root 身份运行，普通用户的代理不会自动同步给它。如需指定定时更新代理，请在「更多配置 → 4 → 4」设置专用代理。专用配置仅保存在 `/var/lib/snailtool/acme-update-proxy.json`，权限为 0600。旧共享配置不会读取或迁移。

源码归档模式下，GitHub API 查询与压缩包下载分别优先使用代理。遇到连接失败、超时、传输中断、HTTP 408 或 5xx 时，当前请求会直连重试一次。即使 API 直连成功，下载仍会先走代理。代理拒绝访问、身份验证失败、限流和证书验证失败时不会自动直连。若网络要求禁用直连重试，可创建 `/var/lib/snailtool-acme/.no-direct-fallback` 空文件。此开关仅控制源码归档模式下的失败重试，仍需配置代理。

### 站点列表中的配置来源

系统和容器的站点列表都通过解析原生 `.conf` 文件识别站点，不使用独立 JSON 元数据或管理标记。「公共配置」表示引用公共反代文件且未设置覆盖项。「部分独立」表示站点显式覆盖了上传限制、读写超时或响应缓冲，详情页列出具体项目。「独立配置」包括未引用公共文件的内联反代、静态网站和 Stream 转发。「自定义配置」表示引用了其他自定义公共文件，无法可靠判断继承关系。无法识别的原文文件标为「待核对」。

手动修改配置（包括注释、自定义 location 和代理目标）后，列表和详情会自动读取最新内容。系统 Nginx 按 HTTP 站点、Stream 转发和其他配置分组。批量启停沿用相同编号。HTTPS 站点显示证书剩余有效期，容器列表显示容器内的监听端口。

### 重新生成独立配置

在系统 Nginx 的「站点与转发」或容器 Nginx 的「站点管理」按 `r`，输入站点序号（如 `1,3-5`）或按 `a` 全选。单个独立反代也可以从详情页选择「重新生成独立配置」。

重新生成会用当前程序内置的独立模板重置上传限制、代理超时、缓冲、WebSocket 和安全设置，保留域名、监听、代理目标、证书和跳转。请在确认前核对差异，原有注释和排版可能变化。额外的自定义路径、访问控制、动态目标等无法可靠处理的配置会跳过并提示原因。公共文件和引用它们的站点保持不变。更新 ServerTool 本身不会触发重新生成。

### 反代公共配置

| 实例 | 菜单入口 | 默认宿主机目录 |
| --- | --- | --- |
| 系统 Nginx | 全局配置 → 8 公共配置管理 | `/etc/nginx/snailtool/common/` |
| Docker / Podman | 站点管理 → c 公共配置管理 | `/var/lib/snailtool/nginx/conf.d/common/` |

新建反代自动使用以下三份公共文件。修改一个文件并确认保存后，当前实例中引用它的所有站点会一起更新。

| 菜单 | 文件 | 管理内容 |
| --- | --- | --- |
| 1 SSL 与安全配置 | `ssl.conf` | TLS 和通用安全响应头，HSTS 与 CSP 仅随 HTTPS 响应发送 |
| 2 反向代理配置 | `proxy.conf` | 上传限制、客户端及代理超时、请求头、流式传输与缓冲 |
| 3 WebSocket 配置 | `websocket.conf` | 升级映射，由站点目录中的 `+websocket.conf` 在 HTTP 上下文加载一次 |

已有反代选择「4 已有反代接入公共配置」，预览后确认一次。工具识别之前的内联模板和六文件模板，通过局部修改移除与公共文件重复的指令并补上 `include`，保留站点自定义内容。六文件迁移将 `security.conf` 合入 `ssl.conf`，将 `client.conf` 和 `headers.conf` 合入 `proxy.conf`，在同一批变更中移除已合并的旧文件。检查或重载失败时尝试回滚。手动修改的站点只要能够解析也会保留自定义内容后迁移；若仍引用待移除的文件则停止合并并提示核对。

系统站点在「站点设置 → 编辑高级参数」中单独指定上传限制、代理读写超时和响应缓冲。容器站点在详情中选「3 站点独立参数」。输入 `-` 恢复继承。只影响单个站点的设置在其代理路径中生效。

内置默认文件和站点模板位于 `internal/nginx/templates/`，编译后随程序发布。更新程序不会直接覆盖已部署的文件。可以对单个文件选择「恢复默认模板」，或选择「5 恢复全部默认模板」覆盖当前实例的全部公共参数。修改站点结构模板 `proxy.conf.tmpl` 本身只影响后续生成的站点。

### 系统 Nginx 全局配置

在「应用服务 → Nginx → 系统 Nginx → 3 全局配置」中，可按性能与连接、HTTP 设置、安全设置修改 14 项参数，也可以查看或编辑主配置，分别管理 HTTP 和 Stream 托管目录的接入。

- 参数列表只显示主配置中对应作用域的显式值。「未设置」时可用「查看完整配置」检查包含文件。重复指令或复杂参数请用「编辑主配置」处理。
- 输入 `0` 返回上一步。请求体大小限制和超时参数可输入 `=0` 设置零值。保存前会显示差异，确认后执行备份、检查及必要的重载，失败时尝试回滚。
- 导入已有站点请进入「站点与转发 → i 已有配置 / 导入」。恢复主配置请进入「备份与恢复」并核对整批变更。

## 更新与卸载

更新到最新正式版：

```bash
sudo snail update
```

卸载程序：

```bash
sudo snail uninstall
```

**卸载时询问是否删除整个 `/var/lib/snailtool` 数据目录，默认保留，然后删除程序文件。** 选择删除会一并移除全部备份、首次快照、锁文件、隐藏文件及子目录；目录删除失败时停止卸载并保留程序。选择保留或未收到回答时，数据及备份均不删除；输入 `0/q` 取消整个卸载。实际生效的 SSH、容器服务、用户环境和 UPS 配置保持原状。需要清理本工具写入的配置时，可先使用菜单中的“清理配置”；“清理全部本工具配置”成功后也会删除整个软件数据目录。

“清理全部本工具配置”涵盖 SSH、Vim、Bash、代理、tmux、防火墙、UPS、Docker、Nginx、Go 和 Node.js 环境配置。确认页面展示服务与网络影响；配置清理全部成功后才删除整个 `/var/lib/snailtool`，包括备份、首次快照、锁文件、隐藏文件和子目录；配置清理失败时保留软件数据。软件、Go 与 Node.js 安装版本、容器数据使用各自独立的卸载或清理入口；旧位置备份需查看清单并单独确认。tcpdump / TShark 抓包文件位于 `/var/lib/snailtool/captures/`，随数据目录一起删除；vnStat 服务可在 vnStat 菜单中停止并禁用，数据库 `/var/lib/vnstat/` 和已安装软件包不会被清理配置自动删除；C/C++ 编译工具、汇编开发工具、tcpdump、TShark、vnStat 等系统软件包需要时用包管理器卸载；“彻底删除 VS Code Server”单独位于开发环境菜单，不属于清理配置。详细边界见 [架构与清理说明的 4.5 节](docs/ARCHITECTURE.md#45-开发环境与网络工具清理边界)。

“清理配置 → 13 删除软件数据目录”可在确认后直接删除整个 `/var/lib/snailtool`，包含备份、首次快照、锁文件、隐藏文件和子目录。现有系统配置、主程序和其他软件保持原状；需要恢复配置时应先执行配置清理。

更多安装方式、环境变量和退出状态见 [CLI 参数说明](docs/CLI.md)。

## 使用说明

- **容器运行时**：在容器管理页选择 Docker 或 Podman 后进入对应菜单。已安装任一运行时时，工具会提示先卸载当前运行时再安装另一种。资源清理逐次确认，数据卷需单独选择清理并确认永久删除卷内数据；完全卸载运行时并删除数据需要强确认。Docker 完全卸载会删除 docker 用户组及成员关系，保留用户账号、containerd 软件包及 `/var/lib/containerd`。仅卸载 Docker 运行时时也会保留 docker 用户组。
- **Node.js 环境**：选择「7 开发环境 → 2 Node.js 环境 → 1 安装最新 LTS」。也可以安装最新正式版，或输入 `22`、`22.14`、`22.14.0`、`v22.14.0`、`lts`、`latest`。更新当前大版本会保留旧版。安装包来自 [Node.js 官方发布目录](https://nodejs.org/dist/)，通过 SHA-256 校验，并在切换前试运行 `node`、`npm` 和 `npx`。需要系统兼容相应的 Linux x64 或 arm64 官方二进制包。
  - 各版本保存在 `/opt/nodejs/vX.Y.Z`，系统命令通过 `/usr/local/bin` 下的软链接使用 `/opt/nodejs/current`。切换影响所有使用这些链接的用户，已运行的服务需重启。已有同名外部命令不会被覆盖。若使用 nvm 或 fnm，请通过 `command -v node` 和 `node -v` 检查实际生效的版本。
  - 可选的「配置 npm 全局包目录」在目标用户的 `~/.bashrc` 写入托管区块。新 Bash 终端使用托管 Node.js 时，npm 全局包按大版本存放在 `~/.local/share/nodejs/v<大版本>`。切换大版本后请重新打开终端。已有全局包不会自动迁移。
  - 「清理配置 → j」移除托管命令链接和目标用户的 npm 配置，保留版本及用户全局包。可通过「修复命令软链接」恢复命令。卸载当前版本会切换到剩余最高版本，卸载最后一个托管版本会移除托管链接。
- **Go 环境**：菜单分为安装与更新（1–3）、已安装版本管理（4–6）、维护与卸载（7–9）。各版本保存在 `/opt/go/goX.Y.Z`，由 `/opt/go/current` 指向当前版本，旧版本会保留。安装、切换和修复会自动在 `/usr/local/bin` 建立 `go`、`gofmt` 软链接，不覆盖其他来源的同名命令。该目录已在 PATH 时可直接使用。选择「更新当前次版本」只升级补丁，例如从 `go1.26.1` 升至 `go1.26.5`。跨次版本升级请选择「安装最新稳定版」或「安装指定版本」。
  - 已有安装可以使用「7 开发环境 → 1 Go 语言环境 → 5 修复命令软链接」，无需重新下载。链接生效后，工具自动移除目标用户 `~/.bashrc` 中未修改的旧版 Go PATH 区块，保留手写配置。若当前终端仍使用其他 Go，可用 `type -a go` 检查命令优先级。
  - 默认不添加 `~/go/bin`。选择「6 配置 Go 工具 PATH」并确认后，可在目标用户的 `~/.bashrc` 中添加或移除托管的工具 PATH 配置，重新登录后生效。不会设置 `GOROOT`、`GOPATH` 或 `GOBIN`。卸载 Go 保留用户工具和工具 PATH 配置，「清理配置 → 9」移除托管配置和命令链接。
- **状态检测**：启动检测仅执行一次，首页的 SSH 和容器状态使用启动时结果，WireGuard 安装状态在网络管理菜单中刷新。“系统工具 → 查看本次启动信息”可查看检测结果与耗时；工具安装页面提供独立的安装状态刷新。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [架构与清理说明](docs/ARCHITECTURE.md) | 项目架构、读写目录、外部程序、清理范围与临时文件 |
| [开发规范](docs/DEVELOPMENT.md) | 目录组织、交互菜单与字母快捷键、配置写入、错误处理、测试与文档约定 |
| [CLI 参数说明](docs/CLI.md) | 命令、安装脚本参数、环境变量、权限和退出状态 |
| [Nginx 配置、站点与证书管理方案](docs/NGINX.md) | `.conf` 单一数据源、语法树解析、指令级局部修改、证书库、HTTP-01 与自动续签/更新及验收要点 |

## 开发与构建

源码构建需要 Go 1.27.4 或更高版本。

### 本地构建

```bash
go build -o dist/snail .
sudo ./dist/snail
```

源码构建产物 `./dist/snail` 与安装后的 `snail` 使用相同参数。

### 构建脚本

```bash
bash ./scripts/build_linux.sh
sudo ./dist/snail
```

脚本使用当前 Go 环境的架构构建 Linux 二进制，固定输出为 `dist/snail`；每次构建更新同一个文件，版本信息可通过 `./dist/snail --version` 查看。

### 验证

```bash
gofmt -l ./*.go internal
go vet ./...
go test ./...
```

防火墙集成测试使用临时网络命名空间、虚拟网卡和实际 nftables 规则检查 Docker 网桥的转发方向、拒绝优先级与连接标记。Linux 环境安装 `nftables`、`iproute2`、`iputils-ping` 和 `procps` 后，可运行下列命令。也可省略 `-exec 'sudo -n'`，由支持非特权用户和网络命名空间的系统运行。

```bash
go test -tags=integration -exec 'sudo -n' ./internal/firewall/forward -run '^TestNftablesForwardingIntegration$' -count=1
```

### 自动发布

质量检查统一在 [CI 工作流](.github/workflows/ci.yml) 中，所有分支推送和 Pull Request 会自动检查 Go 格式、运行 `go vet ./...`、单元测试和防火墙集成测试，也可手动运行。`gofmt -l ./*.go internal` 应无输出。

推送 `v*` 标签后，[发布工作流](.github/workflows/release.yml) 会调用同一 CI 工作流，测试通过后再构建 Linux amd64/arm64 二进制并发布到 GitHub Releases，同时提供 `checksums.txt`。

```bash
git tag v1.0.0
git push origin v1.0.0
```

也可在 GitHub Actions 页面手动触发，填写 `tag_name` 发布。发布说明将直接推送的提交整理为 Markdown 列表，并结合 GitHub 自动生成的 PR、贡献者与完整变更链接。

### 项目结构

```text
main.go                   CLI 入口与交互菜单启动
commands.go               命令行参数解析与分发
internal/
  app/                    主菜单，含 startup/ 启动报告和 status/ 状态检测
  firewall/               防火墙管理
    access/               访问端口名单、规则摘要和旧规则迁移
    configuration/        查看、编辑和加载配置，含 generate/ 生成与 restore/ 清理恢复
    forward/              转发规则管理，含 dockerbridge/ 流量放行和 dockermark/ 放行标记
    portmapping/          端口映射与 SNAT 设置、校验及规则生成
    portpolicy/           查看端口策略、解析规则和识别 Docker 发布端口
    loadedrules/          查看全部已加载规则
    settings/             常用功能设置，含自启、Ping、计数、内核转发和 SSH 访问
    internal/rules/       访问与转发共用的规则编辑、校验和配置渲染
    traffic/              实时查看规则
  ssh/                    SSH 管理
    keys/                 SSH 公钥
    security/             SSH 安全策略
    status/               查看生效配置
    rootlogin/            Root SSH 登录策略
  configuration/          Bash、补全、Vim、tmux、用户代理和配置标记升级
  tools/                  系统工具菜单
    commands/             常用命令行工具
    unattended/           软件包自动更新
    swap/                 Swap 管理
    ups/                  NUT 安装、配置、服务及备份恢复
    startupinfo/          查看本次启动信息
  development/            开发环境菜单
    internal/versionmanager/  Go 和 Node.js 共用的下载校验、解压、版本列表和命令链接
    golang/               Go 环境管理
    nodejs/               Node.js 环境管理
    buildtools/           C/C++ 编译工具
    assemblytools/        汇编开发工具（NASM、Binutils、GDB、交叉工具链、QEMU）
    vscodeserver/         彻底删除 VS Code Server
  network/                网络管理菜单
    wireguard/            WireGuard 管理
      interfaces/         接口菜单、运行状态及对端管理
        peers/quickconfig/ 对端快速配置
    tcpdump/              tcpdump 管理与抓包
    tshark/               TShark 管理与抓包
    vnstat/               vnStat 网络流量监控
    nettool/              tcpdump/TShark 共用的状态、安装与抓包界面
  container/              Docker / Podman 检测和选择菜单
    docker/               Docker 安装、卸载和配置
    podman/               Podman 安装和卸载
    各运行时目录下的 list/、compose/、cleanup/ 分别管理容器、Compose 和资源清理
  cleanup/                跨模块清理菜单
    backups/              清理备份
    softwaredata/         删除软件数据目录
    temps/                清理中断临时文件
  selfupdate/             程序更新与卸载
  storage/                数据路径、备份、原子文件操作和托管配置块
  system/                 系统命令、用户、端口和包管理器
  ui/、input/、log/        终端界面、输入校验和日志
  tempguard/、version/    临时资源锁和构建版本
scripts/                  安装、卸载、构建与发布说明脚本
docs/                     架构与清理说明、开发规范、CLI 与 Nginx 解析文档
```

独立子菜单在父菜单目录下有对应的 Go 包。参数输入、确认和列表详情由所属页面处理。访问与转发规则共用草稿编辑器及防火墙配置存储，清理菜单调用各模块的清理入口。测试和模板位于其所验证的实现旁。

`internal/firewall/` 根包提供防火墙菜单和供其他模块使用的入口。主菜单和服务组装位于 `internal/firewall/internal/manager/`。配置模板和文件存储位于 `internal/firewall/configuration/`，规则、转发和常用设置的实现及测试分别位于对应子包。
