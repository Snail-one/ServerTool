# ServerTool 项目架构、目录、外部程序与清理范围

本文面向维护者，说明代码结构、运行时读写的目录、调用的外部程序，以及各入口会清理、恢复或删除哪些内容。开发与快捷键约定见 [开发规范](DEVELOPMENT.md)，命令行参数见 [CLI 参数说明](CLI.md)，安装与构建见 [README](../README.md)。

## 1. 项目架构

ServerTool 是单个 Linux Go 程序（`CGO_ENABLED=0`），交互菜单和命令行命令共用同一入口；安装、卸载由独立的 `scripts/install.sh` 完成。配置和服务修改集中在 Go 包内，通过原子写入、备份和校验后生效。

### 1.1 入口与脚本

| 路径 | 作用 |
| --- | --- |
| `main.go` | 进程入口；无参数时检查 root 并启动交互菜单，有参数时交给命令行解析 |
| `commands.go` | 解析 `help`、`version`、`update`、`uninstall`、`clean-backups`、`clean-data`、`sync-docker-forward` |
| `scripts/install.sh` | 下载、校验并原子替换程序；`--uninstall` 删除程序并可选择是否删除数据目录 |
| `scripts/ssh.sh` | 不依赖主程序的独立 SSH 管理脚本，支持普通 Linux 和 Termux，使用独立的 `/var/lib/snailtool`（Termux 默认 `~/.snailtool`） |
| `scripts/build_linux.sh` | 本地构建 Linux 二进制到 `dist/snail`，注入版本、提交和构建时间 |
| `scripts/generate_release_notes.sh` | 根据 Git 提交和标签生成发布说明 |
| `.github/workflows/ci.yml`、`release.yml` | 格式、`go vet`、单元测试、防火墙集成测试及 Release 发布 |

### 1.2 Go 包结构

| 目录 | 职责 |
| --- | --- |
| `internal/app` | 主菜单、启动检测；`startup/` 保存本次启动耗时和结果，`status/` 探测用户环境、SSH、UPS、容器、Go 和 Node.js 状态 |
| `internal/ui`、`internal/input`、`internal/log` | 终端界面、颜色与进度、输入校验、日志输出 |
| `internal/shared/` | 跨业务模块复用的功能组件。`timezone/` 为 APT 自动更新、SSL 自动续签和 acme.sh 自动更新提供时区查询、校验、模糊搜索和分页选择 |
| `internal/system` | root 检查、`SUDO_USER` 目标用户解析、命令封装；`packagemanager/` 识别并查询 apt/dnf/yum/pacman/zypper/apk |
| `internal/storage` | `/var/lib/snailtool` 路径、原子文件写入、符号链接和挂载点检查、备份与保留策略、托管文件哈希、配置区块标记 |
| `internal/tempguard` | 临时文件保护锁，避免并发安装/清理与中断残留清理冲突 |
| `internal/selfupdate` | 下载并执行仓库中的安装脚本，处理更新和卸载 |
| `internal/firewall` | 防火墙菜单和配置；`internal/manager/` 组装环境，`configuration/` 管理 `/etc/nftables.conf`、生成、校验、同步、编辑和首次快照恢复，`access/`、`forward/`、`portmapping/` 管理规则，`settings/` 管理自启、Ping、计数器、内核转发、SSH 访问，`portpolicy/`、`listeners/`、`loadedrules/`、`traffic/` 负责状态和查看 |
| `internal/ssh` | `keys/` 管理 `authorized_keys`，`security/` 管理 `sshd_config.d/99-custom.conf` 并同步防火墙，`rootlogin/` 管理 Root 登录策略，`status/` 展示 `sshd -T` |
| `internal/configuration` | `bash/`、`completion/`、`vim/`、`tmux/`、`proxy/` 配置目标用户环境；`markerupgrade/` 批量升级旧配置标记 |
| `internal/tools` | `commands/` 常用命令行工具；`unattended/` APT 自动更新；`swap/`、`ups/` 分别管理 Swap、NUT；`startupinfo/` 展示启动信息 |
| `internal/container` | 运行时检测；`docker/`、`podman/` 包含安装、卸载、容器列表、Compose 和资源清理；`compose/update/` 为两者共用的 Compose 命令封装；`docker/dockerconfig/` 管理服务代理、客户端代理和日志轮转 |
| `internal/nginx` | `system/` 管理系统 Nginx、站点、证书部署和事务回滚；`container/` 管理容器 Nginx 和 Compose；`ssl/` 管理统一证书库、acme.sh 和续签，`ssl/diagnostics/` 管理独立的 Staging 测试证书和 TLS 模拟重载；`config/` 提供原生 Nginx 词法/语法解析、语法树查询和指令级局部修改；`common/` 提供共用站点识别、配置来源判断、编辑操作、表单和公共配置管理；`templates/` 嵌入反代站点模板与默认参数 |
| `internal/network` | 网络管理菜单；`wireguard/` 管理 WireGuard 工具、接口配置、对端、运行状态和快速配置；`tcpdump/`、`tshark/` 管理抓包工具，`vnstat/` 管理 vnStat，`nettool/` 提供共用的安装、状态与抓包界面 |
| `internal/cleanup` | 清理菜单；`backups/` 清理备份和旧备份，`softwaredata/` 删除数据目录，`temps/` 清理中断残留 |
| `internal/development` | 开发环境菜单；`golang/` 管理 Go，`nodejs/` 管理 Node.js，`internal/versionmanager/` 共用版本列表、命令链接、归档校验及解压逻辑，`buildtools/` 管理 C/C++ 编译工具，`assemblytools/` 管理 NASM、GNU Binutils、GDB、交叉工具链和 QEMU 用户态模拟，`vscodeserver/` 彻底删除 VS Code Server |
| `internal/version` | 构建版本、提交、日期和平台信息 |

### 1.3 一致性与安全机制

- 交互菜单需要 root；需要写入用户目录时以 `SUDO_USER` 为目标用户，否则取当前用户。
- 配置写入前通常先校验、备份并检查文件未变化；写入使用同目录临时文件同步后原子替换。Nginx 批量配置和防火墙规则在失败时执行相应的回滚或保留提示。
- 原生配置使用带 `SNAIL` 标记的托管区块，Vim 使用双引号注释；Docker 和 UPS 另外在备份目录保存 `.managed.sha256`，内容与写入记录不符时拒绝清理。
- 默认兜底配置首行带 `# ServerTool default fallback sha256:<摘要>` 标记，摘要由模板正文自动计算，模板内容变化时自动更新，无需手动维护版本号。恢复默认模板前展示差异并确认、备份后通过事务写入，校验或重载失败时回滚；未标记或正文与摘要不符的同名文件视为需核对的自定义配置，不会静默覆盖。系统 Nginx 的 `.conf.off` 停用兜底恢复模板后仍保持停用，需单独启用。创建或恢复生效兜底时如检测到外部 `default_server` 冲突，会确认后随事务停用冲突配置：软链接仅移除启用链接并保留目标文件，普通文件移至 `snailtool/disabled/`，失败时恢复原状。
- 删除路径前检查软链接、非普通文件、公共系统目录和挂载点；清理备份会核对文件身份和修改时间。
- Go 程序直接使用标准库处理 HTTP 下载、SHA-256、gzip/tar 解包和证书校验；不调用 `curl`、`wget`、`tar` 或 `openssl` 完成这些工作。
- 交互菜单、字母快捷键、配置写入、错误处理和测试文档约定见 [开发规范](DEVELOPMENT.md)。

## 2. 程序运行使用的目录

本节列出程序运行时会读取、创建、修改或删除的目录，以及生成的配置所引用的目录。`<用户>` 表示 `SUDO_USER` 或当前用户，`<域名>` 表示证书或站点域名；`backups/` 下的子目录按源文件的绝对路径还原层级（去掉开头的 `/`），例如 `/etc/nftables.conf` 对应 `backups/firewall/etc/nftables.conf.*`。

### 2.1 运行目录树

```text
/
├── etc/                                     系统配置和数据
│   ├── apt/
│   │   ├── apt.conf.d/                      自动更新策略、更新范围、软件包白名单
│   │   ├── keyrings/                        docker.asc（安装写入，卸载删除）
│   │   └── sources.list.d/                  docker.sources / docker.list
│   ├── cron.d/                              snailtool-nginx-acme 续签任务、snailtool-acme-update 自动更新任务
│   ├── docker/                              daemon.json（日志轮转）
│   ├── nginx/                               系统 Nginx 主配置目录（以 nginx -V 为准）
│   │   ├── snailtool/
│   │   │   ├── common/                      系统实例独立的反代公共配置及按需创建的 acme.conf
│   │   │   ├── disabled/                    因默认监听冲突停用的外部配置文件（按原相对路径保存）
│   │   │   ├── http/                        托管 HTTP 站点配置
│   │   │   │   └── 00-default.conf          默认兜底（首行带模板内容摘要），单独创建或随首个 HTTP 站点创建
│   │   │   └── stream/                      托管 TCP/UDP 转发配置
│   │   ├── conf.d/                          读取已有 Nginx 配置（可导入）
│   │   ├── sites-enabled/                   读取已有站点配置
│   │   ├── sites-available/                 读取已有站点配置
│   │   └── http.d/                          读取已有 HTTP 配置
│   ├── nut/                                 NUT 六份配置文件和首次备份来源
│   ├── pki/
│   │   ├── rpm-gpg/                         docker-ce.asc（RPM 系 Docker 安装）
│   │   └── tls/certs/                       系统 CA 证书包（只读）
│   ├── ssh/
│   │   ├── sshd_config                      SSH INCLUDE 托管区块
│   │   └── sshd_config.d/                   99-custom.conf 及其他 *.conf（读取端口）
│   ├── ssl/                                 系统 CA 证书包（只读）
│   ├── sysctl.d/                            99-snail-forwarding.conf
│   ├── systemd/system/
│   │   ├── snail-docker-forward.service     Docker 放行标记同步服务
│   │   ├── docker.service、docker.socket   Docker 卸载处理
│   │   ├── docker.service.d/                http-proxy.conf 服务代理
│   │   ├── apt-daily.timer.d/               90-servertool-schedule.conf
│   │   └── apt-daily-upgrade.timer.d/       90-servertool-schedule.conf
│   ├── wireguard/                           <接口名>.conf
│   ├── vnstat.conf                          vnStat 软件包默认配置（工具不修改）
│   └── yum.repos.d/                         docker-ce.repo（RPM 系 Docker 安装）
├── home/
│   └── <用户>/                              目标用户主目录；root 时为 /root/
│       ├── .ssh/                            authorized_keys
│       ├── .docker/                         config.json（构建与容器代理）
│       ├── .config/containers/              Podman rootless 配置
│       ├── .vscode-server/                  可被彻底删除
│       ├── .vscode-server-insiders/         可被彻底删除
│       └── .vscode-remote/                  旧版目录，可被彻底删除
├── root/
│   └── .config/containers/                  Podman rootful 配置
├── opt/
│   ├── nodejs/                              Node.js 版本目录与 current 软链接
│   └── go/                                  Go 版本管理根目录
│       ├── goX.Y.Z/
│       │   ├── bin/                         go、gofmt
│       │   └── .servertool-managed          工具托管标记
│       └── current -> goX.Y.Z               当前版本软链接
├── usr/
│   ├── local/
│   │   ├── bin/                             go、gofmt、node、npm、npx 命令软链接
│   │   ├── go/                              官方 Go 安装目录（检测/确认后迁移删除）
│   │   └── sbin/                            默认安装 snail、ups-onbatt-actions.sh、暂存文件
│   ├── sbin/                                sshd、upsd（检测或执行）
│   ├── bin/                                 upsc（检测或执行）
│   ├── lib/
│   │   ├── nut/                             usbhid-ups 检测
│   │   └── os-release                       系统发行版信息回退（只读）
│   ├── libexec/nut/                         usbhid-ups 检测
│   └── share/
│       ├── bash-completion/                 bash-completion 检测
│       └── nginx/html/                      默认静态站点根目录
├── lib/
│   └── nut/                                 usbhid-ups 检测
├── var/
│   ├── lib/
│   │   ├── snailtool-acme/                  acme.sh 和独立账户的 state/ 目录
│   │   ├── snailtool-acme-webroot/          HTTP-01 验证目录
│   │   ├── snailtool/                       工具持久数据根目录
│   │   │   ├── backups/
│   │   │   │   ├── firewall/
│   │   │   │   │   ├── state.original.json  防火墙接入前配置和自启状态
│   │   │   │   │   └── etc/                 nftables.conf.bak.*、.original.json、备份锁
│   │   │   │   ├── ssh/...                  按源路径保存 sshd 配置备份
│   │   │   │   ├── docker/...               按源路径保存 Docker 配置备份与 .managed.sha256
│   │   │   │   ├── ups/...                  按源路径保存 NUT 首次/历史备份与 .managed.sha256
│   │   │   │   ├── nginx/...                系统配置按批次首个源文件路径保存 JSON 快照；容器配置按源路径保存 .bak.* 快照
│   │   │   │   └── wireguard/etc/wireguard/ WireGuard 配置历史备份
│   │   │   ├── cert-diagnostics/            测试库，独立目录锁
│   │   │   │   ├── state.json               测试证书、私钥和最近 30 次操作
│   │   │   │   └── fullchain.pem、privkey.pem  模拟部署期间的临时副本
│   │   │   ├── certs/
│   │   │   │   └── <域名>/                  fullchain.pem、privkey.pem、meta.json、deployment.json、after-install.sh
│   │   │   ├── acme-update.json             上次自动更新 acme.sh 的时间、方式、版本及失败原因
│   │   │   ├── nginx/                       容器 Nginx 数据
│   │   │   │   ├── docker-compose.yml       Compose 配置
│   │   │   │   ├── conf.d/                  容器站点配置
│   │   │   │   └── html/                    容器静态网站目录
│   │   │   ├── captures/                    tcpdump / TShark 抓包输出（pcap / pcapng）
│   │   │   └── tmp/                         配置编辑副本
│   │   ├── docker/                          Docker 运行时数据（完全卸载时删除）
│   │   ├── containerd/                      containerd 数据（Docker 卸载时保留）
│   │   └── vnstat/                          vnStat 软件包流量数据库（vnstat.service 维护，不属本工具数据目录）
│   ├── log/
│   │   ├── nginx/                           Nginx 日志（读取）
│   │   └── unattended-upgrades/             APT 自动更新日志（读取）
│   ├── cache/                               Nginx 缓存路径（由生成的配置引用）
│   ├── www/                                 静态网站默认路径前缀 /var/www/<域名>
│   └── run/docker.sock                      Docker 本机套接字路径
├── run/
│   ├── nut/                                 NUT 配置引用的 pipe/lock 运行时路径
│   └── user/<UID>/                          Podman rootless 运行时目录（检查并作为环境变量传入）
├── tmp/                                     临时文件和锁
│   ├── .servertool-temps-<UID>.lock         临时文件保护锁
│   ├── .servertool-docker-forward-<UID>.lock Docker 放行标记同步锁
│   ├── servertool-install.*                 安装脚本临时目录
│   ├── servertool-action-*.sh               更新/卸载临时脚本
│   └── servertool-docker-gpg-* 等           其他可识别残留（详见 4.4）
├── proc/                                    只读虚拟文件系统
│   ├── swaps                                活动 Swap 信息
│   ├── self/mountinfo                       删除前挂载点检查
│   ├── <pid>/                               进程 status、cmdline、exe、cwd、fd
│   ├── <ppid>/environ                       调用方代理环境检测
│   └── sys/net/...                          内核 IPv4/IPv6 转发状态
└── dev/zero                                 Swap 分配回退写入来源
```

说明：`/etc` 下若干目录还会被“清理中断临时文件”直接扫描；`/etc/os-release`、`/etc/timezone`、`/etc/localtime`、`/etc/fstab`、`/etc/nginx/nginx.conf` 等文件位于上述目录中，按需读取或修改。备份目录中的 `...` 表示由源文件绝对路径生成的嵌套子目录，并非固定目录名。

### 2.2 数据根目录 `/var/lib/snailtool/`

| 目录 | 说明 |
| --- | --- |
| `/var/lib/snailtool/` | 工具持久数据根目录，按需创建并设置为 `0700`；“清理全部配置”“删除软件数据目录”和卸载确认删除时整体删除 |
| `/var/lib/snailtool/backups/` | 所有模块备份的父目录 |
| `/var/lib/snailtool/backups/firewall/` | 防火墙备份目录；按来源路径创建 `etc/`，保存 `/etc/nftables.conf` 历史备份、`etc/nftables.conf.original.json`、`.snailtool-backup.lock`，并保存首次状态 `state.original.json` |
| `/var/lib/snailtool/backups/ssh/` | SSH 备份目录；按来源路径创建 `etc/ssh/`、`etc/ssh/sshd_config.d/` 等子目录 |
| `/var/lib/snailtool/backups/docker/` | Docker 备份目录；按来源路径创建 `etc/docker/`、`etc/systemd/system/docker.service.d/`、`home/<用户>/.docker/`（或 `DOCKER_CONFIG` 对应路径）等子目录，并保存 `.managed.sha256` |
| `/var/lib/snailtool/backups/ups/` | UPS 备份目录；按来源路径创建 `etc/nut/`、`/usr/local/sbin/` 对应子目录，保存 `*.original.json`、历史备份和 `.managed.sha256` |
| `/var/lib/snailtool/backups/nginx/` | Nginx 备份目录；系统配置按批次首个源文件路径创建子目录（通常为 `etc/nginx/`），保存整批变更的 JSON 快照；容器配置按源路径保存 `*.bak.*` 历史快照 |
| `/var/lib/snailtool/backups/wireguard/` | WireGuard 备份目录；按来源路径创建 `etc/wireguard/`，保存接口配置历史备份 |
| `/var/lib/snailtool/cert-diagnostics/` | 目录 0700，文件 0600。原子写入 `state.json`，模拟部署在目录锁内写入并加载 `fullchain.pem` 和 `privkey.pem`，结束后移除副本。测试申请和续签使用独立的 acme.sh 配置 |
| `/var/lib/snailtool/certs/` | 统一证书库根目录 |
| `/var/lib/snailtool/certs/<域名>/` | 单个域名的 `fullchain.pem`、`privkey.pem`、`meta.json`、`deployment.json`、`after-install.sh`；泛域名目录名把 `*.` 转为 `_wildcard.`；`meta.json` 记录来源、证书提供商和续签检查时间、确认续签时间、失败标记、连续失败次数及错误摘要 |
| `/var/lib/snailtool/certs/renewals.json` | 最近 30 次续签检查的完成时间和错误摘要，包含手动执行，权限 0600 |
| `/var/lib/snailtool/acme-update-proxy.json` | 权限 0600。「更多配置 → 4 → 4」管理自动更新代理、直连模式与源码归档重试。「更多配置 → 3 → 4」独立管理证书代理，`certificate_url` 缺省时关闭，启用时仅为 `--issue` 和 `--cron` 及其 DNS 插件注入 HTTP/HTTPS 代理环境变量 |
| `/var/lib/snailtool/acme-update.json` | 记录上次自动更新 acme.sh 的时间、方式、版本和失败原因；随 `/var/lib/snailtool/` 整体删除 |
| `/var/lib/snailtool-acme/` | root 安装的 acme.sh 与插件。独立系统账户 `snail-acme` 管理 `state/` 下的账户、DNS 凭据及待部署文件。测试申请在 staging-1/ 和 staging-2/ 间轮换，成功后删除旧测试目录 |
| `/var/lib/snailtool-acme-webroot/` | 系统和容器 Nginx 的 HTTP-01 验证目录，容器内只读挂载为 `/var/lib/nginx/snail-acme` |
| `/var/lib/snailtool/nginx/` | 容器 Nginx 数据目录，包含 `docker-compose.yml`、站点配置和网站文件 |
| `/var/lib/snailtool/nginx/conf.d/` | 容器 Nginx 站点配置，挂载到容器 `/etc/nginx/conf.d`；`default.conf` 为默认兜底（首行带模板内容摘要），业务站点配置命名为 `snail-*.conf` |
| `/var/lib/snailtool/nginx/conf.d/common/` | 容器独立的反代公共配置，随配置目录挂载到 `/etc/nginx/conf.d/common/` |
| `/var/lib/snailtool/nginx/html/` | 容器 Nginx 静态网站目录，挂载到容器 `/usr/share/nginx/html`；首次创建写入默认首页 |
| `/var/lib/snailtool/captures/` | tcpdump / TShark 抓包输出目录，仅保存用户填写的 pcap / pcapng 文件名；随 `/var/lib/snailtool/` 整体删除，不提供单独清理入口 |
| `/var/lib/snailtool/tmp/` | 配置编辑副本目录，保存 `.snail-nftables-edit-*.conf`、`.wireguard-edit-*.conf` |

### 2.3 用户主目录 `<用户主目录>/`

目标用户由 `SUDO_USER` 或当前用户决定；以 root 运行时上述路径落在 `/root/`。

| 目录 | 说明 |
| --- | --- |
| `<用户主目录>/` | 用户配置文件和用户级工具目录的父目录 |
| `<用户主目录>/.ssh/` | 保存 `authorized_keys`，管理 SSH 公钥托管区块 |
| `<用户主目录>/.docker/` | 保存 Docker 客户端 `config.json`；设置 `DOCKER_CONFIG` 时改用该环境变量目录，不再使用此目录 |
| `<用户主目录>/.config/containers/` | Podman rootless 用户配置；Podman 完全卸载时删除，rootful 对应 `/root/.config/containers/` |
| `<用户主目录>/.vscode-server/`、`<用户主目录>/.vscode-server-insiders/`、`<用户主目录>/.vscode-remote/` | VS Code Server 安装目录；仅在“开发环境 → 彻底删除 VS Code Server”时删除 |

该目录下直接读写的配置文件还包括 `~/.bashrc`、`~/.vimrc`、`~/.tmux.conf`，均只修改带 `SNAIL` 标记的托管区块（`~/.vimrc` 兼容旧版整份模板）。Bash、Vim、tmux 配置写入或重新写入前展示当前状态并确认，取消时不修改文件；Vim 未安装时也会在确认后才调用包管理器安装。

### 2.4 系统配置目录

| 目录 | 说明 |
| --- | --- |
| `/etc/` | 直接扫描其子项清理中断临时文件；读取 `/etc/os-release`、`/etc/timezone`、`/etc/localtime`、`/etc/fstab` 等文件；原子写入时在目标文件所在目录创建临时文件 |
| `/etc/ssh/` | 管理 `/etc/ssh/sshd_config` 中的 `SSH INCLUDE` 区块，并读取 `Include` 的配置 |
| `/etc/ssh/sshd_config.d/` | 管理工具生成的 `99-custom.conf`（`SSHD` 区块），并读取 `*.conf` 检查 SSH 端口；启动检测和临时文件清理也会访问 |
| `/etc/docker/` | 管理 `daemon.json` 的 Docker 日志轮转配置；Docker 安装/卸载和临时文件清理也访问此目录 |
| `/etc/systemd/system/` | 写入 `snail-docker-forward.service` 和 APT 定时器 drop-in 目录；Docker 卸载检查服务单元和 socket 文件 |
| `/etc/systemd/system/docker.service.d/` | 管理 Docker 服务代理 `http-proxy.conf`；清理时扫描临时文件 |
| `/etc/systemd/system/apt-daily.timer.d/`、`/etc/systemd/system/apt-daily-upgrade.timer.d/` | 写入 `90-servertool-schedule.conf`，调整 APT 定时器触发时间、时区、随机延迟和补跑 |
| `/etc/sysctl.d/` | 写入或删除 `99-snail-forwarding.conf`，保存 IPv4/IPv6 转发的持久配置 |
| `/etc/apt/apt.conf.d/` | 写入自动更新配置 `99-z-servertool-unattended-upgrades.conf`、`99-zz-servertool-update-scope.conf`、`99-zzz-servertool-package-whitelist.conf` |
| `/etc/apt/sources.list.d/`、`/etc/apt/keyrings/` | Docker 安装写入 `docker.sources`、`docker.asc`；卸载删除对应文件；中断临时文件清理扫描这些目录 |
| `/etc/yum.repos.d/`、`/etc/pki/rpm-gpg/` | RPM 系发行版安装 Docker 时写入 `docker-ce.repo`、`docker-ce.asc`；卸载删除；临时文件清理扫描 |
| `/etc/nut/` | 管理 `nut.conf`、`ups.conf`、`upsd.conf`、`upsd.users`、`upsmon.conf`、`upssched.conf` 的 UPS 配置和首次备份/恢复；临时文件清理扫描 |
| `/etc/cron.d/` | 写入、禁用 `snailtool-nginx-acme`（默认每天 03:23，可修改检查时间，由 root 调用已安装的 ServerTool 执行 `renew-certificates`）和 `snailtool-acme-update`（默认每周日 04:17，可按天或按周设置，由 root 执行 `update-acme`）；两者独立设置时区，默认跟随服务器。指定时区时按分钟用系统 `date` 检查目标时区的时间和星期。停用后保留计划和禁用标记 |
| `/etc/nginx/` | 系统 Nginx 配置根目录；主配置实际路径以 `nginx -V` 的 `--conf-path` 为准（默认 `/etc/nginx/nginx.conf`）；读取 `conf.d/`、`sites-enabled/`、`sites-available/`、`http.d/` 中的已有配置 |
| `<Nginx 主配置目录>/snailtool/http/`、`<Nginx 主配置目录>/snailtool/stream/` | 系统 Nginx 托管站点和 TCP/UDP 转发配置目录；停用文件以 `.conf.off` 结尾 |
| `/etc/wireguard/` | 读取/创建/编辑/删除接口配置 `<接口名>.conf`，修改前备份到数据目录；卸载工具时保留 |
| `/etc/ssl/`、`/etc/ssl/certs/`、`/etc/pki/tls/certs/` | 读取系统 CA 证书包路径，用于生成 HTTPS 上游配置 |
| `/usr/share/bash-completion/` | 检测 `/usr/share/bash-completion/bash_completion` 是否存在；兼容旧路径 `/etc/bash_completion` |

### 2.5 安装、运行时和第三方程序目录

| 目录 | 说明 |
| --- | --- |
| `/usr/local/sbin/` | 默认程序安装目录；安装包暂存 `.snail.new.<PID>`；保存 UPS 断电脚本 `ups-onbatt-actions.sh`；清理中断临时文件扫描该目录 |
| `/usr/local/bin/` | 自动创建 `go`、`gofmt`、`node`、`npm`、`npx` 软链接，遇到外部同名命令时停止切换；卸载/清理 Go 时只删除指向 `/opt/go/current/bin/` 的链接 |
| `/usr/local/go/`、`/usr/local/go/bin/` | 官方 Go 安装位置；检测到后在安装/更新或迁移时经确认删除并清理 `~/.bashrc` 中相关环境变量 |
| `/opt/nodejs/` | 按 `vX.Y.Z` 存放 Linux 官方版本。目录锁串行化安装、切换和卸载。安装时先在临时目录验证 SHA-256 和命令可用性，写入 `.servertool-managed` 版本标记后移入版本目录，原子替换 `current` 软链接 |
| `/opt/go/` | Go 版本管理根目录；保存 `goX.Y.Z/`、`current` 软链接、`.servertool-managed` 标记及下载/安装/修复临时项；临时文件清理扫描该目录 |
| `/opt/go/goX.Y.Z/`、`/opt/go/goX.Y.Z/bin/` | 单个工具管理的 Go 版本目录及其 `go`/`gofmt` 可执行文件 |
| `/usr/sbin/`、`/sbin/` | 执行 `/usr/sbin/sshd`；检测 `upsd`（`/usr/sbin/upsd`、`/sbin/upsd`） |
| `/usr/bin/` | 检测或执行 `upsc`（`/usr/bin/upsc`）等系统工具 |
| `/lib/nut/`、`/usr/lib/nut/`、`/usr/libexec/nut/` | 检测 `usbhid-ups` 驱动是否存在 |
| `/usr/lib/` | 读取 `/usr/lib/os-release` 作为 `/etc/os-release` 的回退系统信息 |
| `/usr/share/nginx/html/` | 系统/容器 Nginx 默认静态站点根目录；容器内对应 `/usr/share/nginx/html` |
| `/var/lib/docker/` | Docker 镜像、容器、卷和运行时数据；仅 Docker 完全卸载时删除，普通卸载保留 |
| `/var/lib/containerd/` | containerd 数据目录；Docker 卸载不删除，保留该目录和 containerd 软件包 |
| `/var/log/nginx/` | 读取 Nginx 日志文件并查看 `snail-<域名>.log` 最近内容 |
| `/var/log/unattended-upgrades/` | 读取 APT 自动更新日志和 dpkg 日志 |
| `/var/cache/` | Nginx 缓存路径 `/var/cache/<站点/标识>` 由生成的配置引用 |
| `/var/www/` | 添加静态网站时的默认网站目录前缀（`/var/www/<域名>`），目录不存在时会要求用户提供已有目录 |
| `/run/nut/` | 生成的 NUT 配置引用 `upssched.pipe` 和 `upssched.lock` 运行时路径 |
| `/run/user/<UID>/` | Podman rootless 完全卸载时检查并以目标用户设置 `XDG_RUNTIME_DIR` |
| `/var/run/docker.sock` | 检测 Docker 防火墙后端时连接的本机 Docker 套接字路径 |
| `/etc/vnstat.conf`、`/var/lib/vnstat/`、`/var/lib/vnstat/vnstat.db` | vnStat 软件包自带的配置与流量数据库；ServerTool 只在用户确认后启用/停用 `vnstat.service`，不修改配置、不直接读写数据库；清理全部配置不会自动停止服务或删除这些文件 |
| `/usr/lib/systemd/system/vnstat.service`、`/etc/systemd/system/multi-user.target.wants/vnstat.service` | vnStat 服务单元及 `systemctl enable vnstat` 创建的开机自启链接；可在「网络管理 → vnStat」使用 `x` 执行 `systemctl disable --now vnstat` 清理，服务停止/禁用不删除数据库 |

### 2.6 临时目录、锁和虚拟文件系统

| 目录/路径 | 说明 |
| --- | --- |
| `/tmp/`、`${TMPDIR:-/tmp}/` | 存放临时文件和保护锁。Go 程序使用系统临时目录，安装脚本优先使用 `TMPDIR`（默认 `/tmp`） |
| `/tmp/.servertool-temps-<UID>.lock` | 临时文件保护锁，Go 程序和安装脚本共用；进程退出后保留空锁文件，不随数据目录删除 |
| `/tmp/.servertool-docker-forward-<UID>.lock` | Docker 放行标记同步服务运行时的锁 |
| `/tmp/` 及 `/etc` 等目录中的 `servertool-*`、`.servertool-*`、`.snail-*`、`snail-ssh-key-*`、`snail-sshd-*` 等 | 安装、更新、Docker 安装、SSH 校验、原子写入和防火墙校验使用的临时文件；具体匹配规则和清理范围见 4.4 |
| `/opt/go/`、`/` 下的临时项 | `/opt/go/` 中的 Go 下载/安装/修复/切换/备份残留；根目录 `/` 下的 `.servertool-swap-*`、`.servertool-swap-backup-*` Swap 残留 |
| `/proc/` | 只读虚拟文件系统：读取 `/proc/swaps`（活动 Swap）、`/proc/self/mountinfo`（挂载点检查）、进程的 `status`/`cmdline`/`exe`/`cwd`/`fd`、父进程 `environ`（代理环境检测）和 Nginx worker 的 `task/<pid>/children`；临时文件清理通过 `/proc` 判断文件是否仍被使用 |
| `/proc/sys/` | 读取 `/proc/sys/net/ipv4/ip_forward` 和 `/proc/sys/net/ipv6/conf/all/forwarding` 显示内核转发状态 |
| `/dev/zero` | 仅作 Swap 分配失败时的回退零写入来源 |

## 3. 调用的外部程序

Go 程序通过 PATH 查找以下命令（`/usr/sbin/sshd` 使用固定路径）；缺少可选命令时会提示或回退。包管理器按可用性选择，不会同时调用多种。

| 功能/模块 | 调用的程序 | 主要用途 |
| --- | --- | --- |
| 账户与通用 | `getent`、`groups`、`systemctl`、`journalctl`、`sh`、`/bin/sh`、`bash`、`runuser`、`groupdel`、`stty`、`uname` | 读取用户和用户组、服务/定时器/套接字管理、执行脚本和证书动作、以目标用户执行 Podman、删除 docker 组、终端宽度、识别平台和架构 |
| 软件包管理 | `apt`、`apt-get`、`dnf`、`yum`、`pacman`、`zypper`、`apk`；`dpkg-query`、`rpm` | 安装/卸载工具、nftables、Docker、Podman、Nginx、NUT、WireGuard、vim、bash-completion、unattended-upgrades，并查询已安装状态 |
| Docker 安装 | `gpg`、`dpkg`、`uname`、`journalctl` | 校验 Docker 仓库密钥指纹、获取 dpkg 架构、读取安装失败日志 |
| 防火墙 | `nft`、`unshare`、`systemctl`、`sysctl`、`/usr/sbin/sshd`、`ss`、`iptables`、`ip6tables`、`docker`、`dockerd`、`vim`/`vi`/`nano` | 校验/加载/查询/删除规则，隔离比较配置，自启和内核转发，识别 SSH 端口和监听端口，Docker 放行标记同步，编辑配置 |
| SSH | `/usr/sbin/sshd`、`ssh-keygen`、`systemctl`、`nft`、`ss`、`vim`/`vi`/`nano` | 读取/校验生效配置，验证公钥，重载 ssh/sshd，切换端口时更新防火墙，查看和编辑 `authorized_keys` |
| 配置管理 | `vim`/`vi`/`nano`、`bash`、包管理器 | 编辑公钥文件，校验 `~/.bashrc` 中的代理环境变量，安装 bash-completion 和 vim |
| 常用工具 | 系统包管理器 | 安装 curl、wget、tmux、btop、unzip、jq、ripgrep、tree 等；开发环境另可安装 gcc / g++ / make 编译工具 |
| 共享时区选择 | `timedatectl`（可选） | `zones.go` 优先调用 `list-timezones`，失败或无有效结果时遍历 `/usr/share/zoneinfo`。两条路径均校验名称和 TZif 文件头。`system.go` 依次查询 `timedatectl show`、`/etc/localtime` 链接和 `/etc/timezone`。仅查询，不修改系统时区 |
| APT 自动更新 | `apt-config`、`apt-get`、`unattended-upgrade`、`systemctl`、`systemd-analyze`、`python3` | 读取/校验 APT 策略、安装自动更新包、启动定时器、读取时区和校验日历表达式及包名正则 |
| Swap | `fallocate`、`mkswap`、`swapon`、`swapoff`、`blkid`、`chattr` | 分配、格式化、启用/停用、识别 Swap；btrfs 上设置 `+C` |
| UPS（NUT） | 包管理器、`dpkg-query`、`rpm`、`pacman`、`systemctl`、`lsusb`、`upsc` | 安装 NUT、管理 `nut-driver@ups`/`nut-server`/`nut-monitor`、列出 USB 设备、验证 UPS 通信 |
| 容器管理 | `docker`、`dockerd`、`podman`、`docker compose`/`docker-compose`、`podman compose`/`podman-compose`、`systemctl`、`journalctl`、`gpg`、`dpkg`、`uname`、`runuser`、`groupdel`、`sh` | 容器、镜像、网络、卷、Compose 项目、日志和资源清理；Docker 官方脚本安装通过 `sh` 执行下载脚本；Podman 完全卸载通过 `runuser` 清理用户数据 |
| 证书测试与诊断 | acme.sh、Go TLS | 官方测试申请和续签固定使用 Let’s Encrypt Staging，复用正式验证参数和证书管理锁。健康检查可直连目标域名。代理测试经确认后发起 HTTPS GET，目标为 `acme-staging-v02.api.letsencrypt.org/directory` 或 `api.github.com/repos/acmesh-official/acme.sh`，超时 10 秒，不跟随重定向、不回退直连 |
| Nginx（系统与证书） | `nginx`、`systemctl`、`journalctl`、`tail`、`diff`、`vim`/`vi`/`nano`、`acme.sh`（`/var/lib/snailtool-acme/acme.sh`）、`/bin/sh` | 检测配置路径、测试/加载/查看配置、管理服务、查看日志、生成差异预览、编辑配置、申请/续签证书和执行证书动作 |
| Nginx（容器） | `docker`、`podman`、对应 Compose 命令、`systemctl`（证书动作）、`diff` | 查询/管理 Nginx 容器、执行容器内 `nginx -t`/`nginx -s reload`、生成配置差异预览、Compose 拉取和启动、重启/删除容器 |
| WireGuard | `wg`、`wg-quick`、`systemctl`、`ip`、包管理器、`vim`/`vi`/`nano` | 生成密钥、查看接口/对端/握手流量、启停接口、设置自启、编辑配置、安装/卸载 `wireguard-tools` |
| 抓包工具 | `tcpdump`、`tshark`、包管理器 | 读取网络接口及 IP 地址，安装 `tcpdump` / `tshark`（RPM、Arch 为 `wireshark-cli`），执行抓包并可选保存 pcap/pcapng 到 `/var/lib/snailtool/captures/` |
| vnStat | `vnstat`、`systemctl`、包管理器 | 安装 `vnstat`，查看网络流量概览；确认后启用或停止/禁用 `vnstat.service` |
| 汇编开发工具 | `nasm`、`as`、`ld`、`objdump`、`readelf`、`nm`、`objcopy`、`gdb`、ARM/AArch64/RISC-V 交叉 `as`/`ld`、`qemu-*`、包管理器 | 安装 NASM、GNU Binutils、GDB，可选安装 ARM/AArch64/RISC-V 交叉 binutils 和 QEMU 用户态模拟；不写入配置文件 |
| 清理与卸载 | `systemctl`、`nft`、包管理器、`groupdel`、`runuser`、`snail` | 清理防火墙/NUT/Docker/Podman/Nginx/WireGuard/Go；卸载时调用已安装程序自身的 `clean-data --yes` |

`scripts/install.sh` 另需 `awk`、`chmod`、`flock`、`install`、`mktemp`、`mv`、`sed`、`stat`、`uname`、`curl` 或 `wget`、`sha256sum` 或 `shasum`、`id`、`rm`、`sleep`、`stty`。独立脚本 `scripts/ssh.sh` 使用 `awk`、`sed`、`stat`、`cp`、`chmod`、`chown`、`mv` 以及 `sshd`、`nft` 和系统服务管理命令。

## 4. 会清理哪些内容

### 4.1 “清理配置”菜单（主菜单 `c`）

| 选项 | 清理对象与行为 |
| --- | --- |
| 1 SSH 公钥 | 移除 `~/.ssh/authorized_keys` 中 `SSH AUTHORIZED KEYS` 托管区块，保留其他公钥、注释和内容 |
| 2 SSH 安全策略 | 移除 `/etc/ssh/sshd_config` 中 `SSH INCLUDE` 区块和工具生成的 `99-custom.conf` 中 `SSHD` 区块；非工具生成的配置跳过；有变化时重载 ssh/sshd |
| 3 Vim | 移除 `~/.vimrc` 中 `VIM` 托管区块；旧版整份模板会清空该文件 |
| 4 Bash | 移除 `~/.bashrc` 中当前 `BASH` 区块及旧版 `BASH ALIASES`、`COMMAND` 区块 |
| 5 tmux | 移除 `~/.tmux.conf` 中 `TMUX` 区块；不改变已有 tmux 会话 |
| 6 HTTP/HTTPS 代理 | 移除 `~/.bashrc` 中 `PROXY` 区块，并在当前进程中取消代理变量 |
| 7 UPS | 停止并禁用存在的 `nut-monitor.service`、`nut-server.service`、`nut-driver@ups.service`；有 `.original.json` 时恢复原内容、权限和属主；无首次备份时仅移除可识别的工具配置和原样生成的断电脚本，记录缺失或配置被手动修改时保留并报错 |
| 8 Docker 配置 | 核对 `.managed.sha256` 后，移除 `/etc/docker/daemon.json` 的 `log-driver`/`log-opts`、`http-proxy.conf` 中的 `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`（文件仅剩空壳时删除），以及目标用户 `config.json` 中工具写入的 `httpProxy`/`httpsProxy`/`noProxy`；保留其他设置和凭据。服务配置有变化时执行 `systemctl daemon-reload`，存在 Docker 服务时 `try-restart docker.service` |
| 9 Go 环境 | 移除目标用户 `.bashrc` 的 `GO` 和 `GO TOOLS` 托管区块，以及仍指向 `/opt/go/current/bin/` 的 `/usr/local/bin/go`、`gofmt` 软链接；保留已安装 Go 版本 |
| 10 防火墙 | 删除内核中的 `inet snail` 表；有首次快照时恢复接入前 `/etc/nftables.conf`、权限、属主和 `nftables.service` 自启状态；无快照时只移除以 `SNAIL` 标记识别的区块并仅在无其他配置时关闭自启；不执行全局 `flush ruleset`，保留其他表。单独执行此入口时会先另存当前配置备份 |
| `j` Node.js 环境 | 移除目标用户 Bash 的 `NODEJS` 配置区块和仍指向 `/opt/nodejs/current/bin/` 对应命令的系统链接，保留已安装版本和用户全局包 |
| `n` Nginx | 移除系统 Nginx 主配置中工具管理的 `http`/`stream` 加载入口并重载；保留托管站点、证书、网站内容、全局配置和备份 |
| 11 清理备份 | 按模块清理或清理全部备份；支持防火墙、SSH、Docker、UPS、WireGuard、Nginx，另外提供清理旧位置备份 |
| 12 清理全部本工具配置 | 依次执行 1–10、Nginx 和 Node.js 清理；全部成功后才删除整个 `/var/lib/snailtool/`（含全部备份、快照、锁文件、隐藏文件、子目录及 `/var/lib/snailtool/captures/` 抓包文件）；任一步失败即停止并保留数据目录。不卸载已安装的软件包，也不清理用户主目录中的 VS Code Server 目录 |
| 13 删除软件数据目录 | 单独删除整个 `/var/lib/snailtool/`（含 `captures/` 抓包文件）；不修改现有系统配置、用户配置和已安装程序 |
| 14 清理中断临时文件 | 只清理下方 4.4 列出的可识别残留 |

> “彻底删除 VS Code Server”已移至「开发环境 → 4 彻底删除 VS Code Server」：停止当前配置用户的 VS Code Server 进程，并删除 `~/.vscode-server`、`~/.vscode-server-insiders`、`~/.vscode-remote`；当前终端若由 VS Code Server 启动会拒绝操作。该操作不属于清理配置的 1–14 项，也不包含在“清理全部本工具配置”中。

### 4.2 备份清理与旧备份

- 备份库存位于 `/var/lib/snailtool/backups/`，只列出符合 `*.bak.YYYYMMDD_HHMMSS-*` 或 `*.original.json` 的普通文件；删除前再次确认文件身份、大小、时间和非软链接状态，确认后新增的文件不会删除。
- 清理备份包含 UPS 首次备份和防火墙首次快照；删除后无法再通过这些快照恢复接入前状态。`.managed.sha256`、`.snailtool-backup.lock`、隐藏文件和正在写入的文件不在清理清单中。
- “清理旧备份”只扫描旧版本的固定位置和命名：`/etc/nftables.conf.bak.*`、`/etc/ssh/sshd_config.bak.*`、`/etc/ssh/sshd_config.d/*.conf.bak.*`、`/etc/docker/daemon.json.bak.*`、`/etc/nut/nut.conf.bak`、`ups.conf.bak`、`upsd.conf.bak`、`upsd.users.bak`、`upsmon.conf.bak`、`upssched.conf.bak` 和 `/usr/local/sbin/ups-onbatt-actions.sh.bak`；按时间戳和清单确认后删除，不泛扫其他 `.bak` 文件。

### 4.3 其他删除、卸载和回滚入口

| 入口 | 删除/恢复范围 |
| --- | --- |
| SSL 证书管理 → t 测试与诊断 → 7 清理测试数据 | 确认后删除 acme.sh 下的 staging-1/ 和 staging-2/ 两个测试目录，并移除 `cert-diagnostics/` 内的 `state.json`、`fullchain.pem` 和 `privkey.pem`，保留目录和其他文件，不影响生产证书及代理配置 |
| `snail update` / `scripts/install.sh` | 原子替换安装目录中的程序文件；旧程序被替换，不删除数据目录 |
| `snail uninstall` / `snail --uninstall` / `scripts/install.sh --uninstall` | 默认只删除程序文件；询问后若输入 `y`，先调用 `snail clean-data --yes` 删除整个 `/var/lib/snailtool/`，再删除程序。系统配置和用户配置保持原状 |
| `snail clean-backups [--yes]` | 直接清理当前数据目录中全部模块备份；`--yes` 跳过确认 |
| `snail clean-data --yes` | 删除整个 `/var/lib/snailtool/`，同样校验数据目录身份和锁 |
| 容器资源清理 | Docker 选项 1–10：构建缓存、悬空/未使用镜像、未使用网络、停止容器、未使用数据卷（7 含命名卷，10 深度清理保留命名卷但包含匿名卷）、系统清理；Podman 选项 3–10：镜像、网络、停止容器、系统清理（7/8，保留卷）、未使用数据卷（10）。均通过运行时 `prune` 命令永久删除 |
| Docker 配置中的移除操作 | 移除服务代理（备份后删除代理行/空 drop-in，daemon-reload，必要时 try-restart）、移除构建与容器代理（备份后移除三个默认代理键，不重启服务）、移除日志轮转（备份后移除 `log-driver`/`log-opts`，必要时 try-restart） |
| Nginx 删除站点/容器站点 | 删除托管站点配置或容器 `snail-*.conf`；不删除网站目录、统一证书库中的证书和手动内容 |
| 容器 Nginx 重置配置 | 仅对挂载本工具配置目录的运行中容器执行；备份现有 `docker-compose.yml` 后按当前标准模板重写，保留容器名称、镜像、TCP 端口映射和 host/默认网络模式，移除其他自定义项；重建容器并校验 `nginx -t` 和映射，失败时恢复原 Compose 并重建；指定监听地址改为所有接口发布前需单独确认 |
| Nginx 删除证书 | 无系统/容器引用时删除统一证书库中的证书、私钥、`meta.json`、`deployment.json`、`after-install.sh`，并在目录为空时移除域名目录。移除库内副本不会停止 acme.sh 的续签记录 |
| 系统 Nginx 卸载 | 停止 `nginx.service` 并由包管理器移除 `nginx` 包；保留 `/etc/nginx` 配置、统一证书库、acme.sh、stream 模块和容器数据 |
| 容器 Nginx 卸载 | 执行运行时 `rm -f` 删除选中的 Nginx 容器；可选择删除 `/var/lib/snailtool/nginx/`（Compose、站点配置、网站目录），统一证书库和 acme 数据不在此目录 |
| Docker 卸载（保留数据） | 删除 `snail-docker-forward.service` 辅助服务，停止并禁用 `docker.service`/`docker.socket`，包管理器卸载 Docker 包，删除 Docker 软件源和密钥文件；保留 `/var/lib/docker`、`/etc/docker`、systemd 配置和 `docker` 组 |
| Docker 完全卸载 | 在保留数据模式基础上，额外删除 `/var/lib/docker`、`/etc/docker`、`/etc/systemd/system/docker.service.d`、`docker.service`、`docker.socket`，并在确认后删除 `docker` 组及成员关系；保留 containerd 软件包和 `/var/lib/containerd` |
| Podman 卸载 | 包管理器移除/清除 Podman 相关包；完全卸载时执行 `podman system reset --force`（rootless 通过 `runuser` 对目标用户执行），并删除 `/root/.config/containers` 和目标用户 `~/.config/containers` |
| WireGuard 卸载工具 | 停止运行中的接口、关闭对应的 `wg-quick@<接口>.service` 开机自启，然后由包管理器卸载 `wireguard-tools`（apk 兼容拆分包）；保留 `/etc/wireguard` 配置 |
| Go 卸载 | 删除选中的 `/opt/go/goX.Y.Z/`；删除当前版本前先切换到剩余最高版本；删除最后一个工具管理的版本时移除本工具创建的 `go`/`gofmt` 链接。迁移时经确认可删除 `/usr/local/go` 并清理 `~/.bashrc` 中可安全识别的 Go PATH/GOROOT 赋值 |
| Swap 删除/调整 | 删除 `/swapfile` 和 `/etc/fstab` 中的对应条目；调整或删除前把旧文件移入临时回滚目录 `.servertool-swap-backup-*`，成功后删除，失败时尝试恢复 |
| 防火墙功能设置 | `Ping` 的移除操作删除 `SNAIL PING CONFIG` 区块；关闭数据包统计移除匿名 `counter`；内核转发的“恢复默认/仅删除配置文件”删除 `/etc/sysctl.d/99-snail-forwarding.conf`（恢复默认还会关闭当前 IPv4/IPv6 转发） |
| Nginx 事务 | 批量修改前的备份恢复、配置检查或重载失败时尝试还原整批文件；删除证书前检查系统与容器配置引用 |
| Nginx 默认兜底模板 | 系统 `00-default.conf` 与容器 `default.conf` 使用共享的带自动内容摘要标记的模板；旧版模板、默认欢迎页或同名自定义文件仅在展示差异并确认后备份覆盖，恢复系统停用（`.conf.off`）模板时保持停用；系统未接入 HTTP 托管入口时提供单独接入操作；生成或恢复生效兜底时如与外部 `default_server` 冲突，确认后停用冲突配置（软链接只删除启用链接，原文件保留）并纳入事务回滚 |

### 4.4 中断临时文件清理的精确范围

“清理配置 → 14”扫描以下目录的**直接子项**：`os.TempDir()`、`/tmp`、`/etc`、`/etc/ssh`、`/etc/ssh/sshd_config.d`、`/etc/docker`、`/etc/systemd/system/docker.service.d`、`/etc/nut`、`/etc/apt/sources.list.d`、`/etc/apt/keyrings`、`/etc/yum.repos.d`、`/etc/pki/rpm-gpg`、`/var/lib/snailtool/tmp`、`/var/lib/snailtool/backups/firewall`、`/usr/local/sbin`、`/opt/go` 和根目录 `/`（仅 Swap 残留）。只匹配以下名称：

- 临时目录：`servertool-action-<数字>.sh`、`servertool-docker-gpg-<数字>`、`servertool-get-docker-<数字>.sh`、`snail-ssh-key-<数字>.pub`、`snail-sshd-<数字>.conf`、`servertool-install.<6位字母数字>` 目录。
- `/etc` 等配置目录：`.servertool-atomic-<数字>`、`.snail-nftables-<数字>.conf`、`.snail-ssh-ports-<数字>.nft`。
- 数据临时目录：`.snail-nftables-edit-<数字>.conf`、`.wireguard-edit-<数字>.conf`。
- 安装目录：`.snail.new.<PID>`。
- 防火墙备份目录：`.firewall-original-<数字>`。
- `/opt/go`：`.install-<数字>`、`.repair-<数字>`、`.current-<数字>`、`.current.tmp`、`.download-<数字>.tar.gz`、`.backup-goX.Y.Z-<数字>`（必须仍带托管标记）；会校验软链接/目录类型和归属。
- 根目录 Swap：`.servertool-swap-<数字>`（普通文件、权限 `0600`、非活动 Swap）、`.servertool-swap-backup-<数字>` 目录（权限 `0700`，仅含 0 或 1 个 `swapfile` 且满足恢复条件时清理）。

清理前会读取 `/proc` 中进程的当前目录和已打开文件；仍被使用、被用作工作目录或可能用于活动 Swap 恢复的项会单独列出并保留。扫描或删除期间持有 `/tmp/.servertool-temps-<UID>.lock` 独占锁，安装、更新和其他写入临时文件的操作持有共享锁。只有确认后才删除；删除前再次核对身份、类型、软链接和挂载点，任何一项变化都会停止。

### 4.5 开发环境与网络工具清理边界

- **Node.js 环境**：仅对标记与目录版本匹配的托管版本提供卸载。删除当前版本前先启用剩余最高版本，若无剩余版本则移除 `current` 及托管的 `node`、`npm`、`npx` 链接。用户可选的 `~/.bashrc` 配置由清理菜单单独移除，保留 `~/.local/share/nodejs/`。
- **Go 环境**：仅在「6 配置 Go 工具 PATH」确认后添加或移除目标用户的 `GO TOOLS` 区块，默认不追加 `~/go/bin`。清理配置第 9 项只移除工具写入的 `~/.bashrc` `GO`、`GO TOOLS` 区块和 `/usr/local/bin` 中指向 `/opt/go/current/bin/` 的 `go`、`gofmt` 软链接，保留 `/opt/go/` 下已安装版本；删除版本使用 Go 菜单中的“卸载 Go 版本”，官方位置 `/usr/local/go` 的迁移删除需要单独确认。
- **C/C++ 编译工具**：仅通过系统包管理器安装 `build-essential`、`gcc`、`gcc-c++`、`make`、`base-devel` 或 `build-base`，ServerTool 不写入配置文件；清理配置不自动卸载软件包，需要时使用系统包管理器移除。
- **汇编开发工具**：仅通过系统包管理器安装 NASM、GNU Binutils、GDB，以及可选的 ARM / AArch64 / RISC-V 交叉 binutils 和 QEMU 用户态模拟（如 apt 的 `qemu-user`）；ServerTool 不写入配置文件，也不修改用户环境；清理配置不自动卸载软件包，需要时使用系统包管理器移除。
- **VS Code Server**：不属于“清理配置”的 1–14 项和数据目录删除范围；只通过「开发环境 → 4 彻底删除 VS Code Server」停止进程并删除 `~/.vscode-server`、`~/.vscode-server-insiders`、`~/.vscode-remote`，`~/.vscode` 等其他目录不受影响。
- **tcpdump / TShark**：安装的软件包及抓包程序由系统包管理器管理；抓包输出只允许写入 `/var/lib/snailtool/captures/`，由“清理全部本工具配置”“删除软件数据目录”、`snail clean-data --yes` 或卸载时删除数据目录一并清除。清理配置不单独删除抓包文件，也不自动卸载已安装的 `tcpdump`、`tshark` 或 `wireshark-cli`。
- **vnStat**：安装软件包后由用户确认执行 `systemctl enable --now vnstat`，或在工具页按 `x` 执行 `systemctl disable --now vnstat` 停止并禁用服务；两种操作都不修改 `/etc/vnstat.conf`，也不会创建或删除 `/var/lib/vnstat/vnstat.db`。`x` 只解除 ServerTool 启用的服务和开机自启，保留流量数据库；清理全部本工具配置不会自动停止 vnStat 服务。如需彻底移除，先执行 `sudo systemctl disable --now vnstat`，再用系统包管理器卸载 `vnstat`，确认后再删除 `/var/lib/vnstat/`。

### 证书部署和续签后动作

- 在 SSL 证书管理中安装 acme.sh 时，ServerTool 使用 `useradd` 创建禁止登录的系统账户 `snail-acme`。签发和续签子进程清空附加组，不需要 sudo 或 Docker 权限。程序目录与账户状态目录分别通过 `--home` 和 `--config-home` 指定。
- `sudo snail renew-certificates` 运行一次正常续签检查。每轮调用一次 `acme.sh --cron`，由 acme.sh 决定续签时机。ServerTool 对比部署前后叶证书指纹，变化时记录续签时间。仅调整下次续签时间不会被判定为失败。整批执行错误写入检查记录，能定位到域名的部署或重载失败另记入证书详情。定时任务使用启用时的 ServerTool 绝对路径，移动程序后需重新启用。服务器需运行 cron 或 crond。手动调用外部 acme.sh 不会触发 ServerTool 的部署流程。
- `sudo snail update-acme` 在证书管理锁内执行一次受控程序更新：有 `.git` 且系统有 git 时使用 git 仓库，否则下载官方源码归档；先查询 master 的提交 SHA，与 `/var/lib/snailtool-acme/.snailtool-revision` 中的安装记录比对，同时核对本地程序和插件的 SHA-256 摘要。两项均匹配则跳过下载和替换。缺少安装记录或内容不匹配时，按查询到的提交获取源码并暂存，校验后替换程序文件，失败时尝试恢复旧版本和安装记录。账户和证书状态目录不计入摘要。更新过程优先使用专用代理或仅直连设置。跟随现有配置时读取调用者或进程代理环境变量，其次读取目标用户的 `.bashrc`。源码归档的提交查询和下载各自选择代理，网络故障时每步最多直连重试一次，重试使用独立的 HTTP Transport，不修改环境变量。存在 `/var/lib/snailtool-acme/.no-direct-fallback` 时禁止直连重试。结果写入 `/var/lib/snailtool/acme-update.json`。自动更新由 `/etc/cron.d/snailtool-acme-update` 按所选时间调用，默认每周日 04:17，不使用 `AUTO_UPGRADE` 或 acme.sh 自带升级；关闭自动更新可在“更多配置”操作，或手动删除该 cron 文件。清理全部配置不会自动删除 `/etc/cron.d/snailtool-acme-update`，但会随数据目录删除 `acme-update.json`。
- root 只从工作目录读取已登记域名的暂存证书和私钥。先校验域名和密钥，再更新统一证书库和一组可选的宿主机部署路径。证书详情按 `p` 配置路径，切换路径会保留旧文件。导入证书仅在手动更新时部署。
- 每轮部署完成后，按启用的配置中直接引用的证书路径识别系统 Nginx 和挂载托管配置及证书库的运行中容器。默认先检查配置，再平滑重载。外部服务可在证书续签后动作菜单中添加。自定义脚本和命令以 root 执行，只应填写管理员控制的内容。
- 以服务名或容器引擎和名称去重，显式重启优先。自定义脚本与命令按各证书分别执行。发生写入错误时尝试回滚该证书的文件。动作失败时保留已部署证书和 `pending.json`，下一轮跳过已经成功的动作。无变化且无待处理动作时跳过重载。
