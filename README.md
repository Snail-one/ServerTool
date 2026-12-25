# ServerTool

ServerTool 是一个面向 Linux 服务器的交互式管理工具，提供 SSH 配置、容器管理、Go 多版本管理和常用系统工具安装。使用 Go 编写，由原 `snail_tool.sh` 重写而来，保留中文交互菜单，并按功能模块组织代码。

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
- 菜单使用 `0/q` 返回或退出，同时兼容 `exit`。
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
| 配置管理 | 管理 Bash、Bash 自动补全、Vim、tmux 状态栏和用户 HTTP/HTTPS 代理，按 `m` 预览并批量升级旧配置标记 |
| 系统工具 | 单独或批量安装常用命令行工具，管理软件包自动更新、Swap 和 UPS（NUT），查看本次启动信息 |
| 开发环境 | 主菜单第 8 项，安装、更新、切换、修复和卸载 Go 官方稳定版本并管理用户 PATH |
| 网络管理 | 安装 WireGuard 工具，新建和编辑配置，管理对端、接口启停和开机自启，查看握手和流量 |
| 容器管理 | 管理 Docker/Podman 容器和 Compose 项目，配置或单独移除 Docker 服务代理、构建与容器代理及日志轮转，清理资源 |
| [Nginx 管理](docs/USAGE.md#nginx-管理) | 主菜单第 7 项，分为系统 Nginx 和容器内 Nginx 两种管理方式；管理站点、反向代理、静态网站、acme.sh 证书签发、自动续签及按证书重载服务和容器、TCP/UDP 转发、全局配置和日志，支持系统与容器共用统一 SSL 证书库、acme.sh 证书申请、证书导入与按站点应用、容器端口选择、容器安装及 Compose 管理、容器配置检查与重载、批量编辑、配置检查及失败回滚 |
| 清理配置 | 按项或全部清理 SSH、Vim、Bash、代理、tmux、防火墙、UPS、Docker、Nginx、Go 环境配置，支持备份清理和独立卸载 VS Code Server |

详细操作与行为说明见 [使用指南](docs/USAGE.md)。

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

“清理全部本工具配置”涵盖 SSH、Vim、Bash、代理、tmux、防火墙、UPS、Docker、Nginx 和 Go 环境配置。确认页面展示服务与网络影响；配置清理全部成功后才删除整个 `/var/lib/snailtool`，包括备份、首次快照、锁文件、隐藏文件和子目录；配置清理失败时保留软件数据。软件、Go 安装版本和容器数据使用各自独立的卸载或清理入口；旧位置备份需查看清单并单独确认。

“清理配置 → 13 删除软件数据目录”可在确认后直接删除整个 `/var/lib/snailtool`，包含备份、首次快照、锁文件、隐藏文件和子目录。现有系统配置、主程序和其他软件保持原状；需要恢复配置时应先执行配置清理。

更多安装方式、环境变量和退出状态见 [CLI 参数说明](docs/CLI.md)。

## 使用说明

- **容器运行时**：在容器管理页选择 Docker 或 Podman 后进入对应菜单。已安装任一运行时时，工具会提示先卸载当前运行时再安装另一种。资源清理逐次确认，数据卷需单独选择清理并确认永久删除卷内数据；完全卸载运行时并删除数据需要强确认。Docker 完全卸载会删除 docker 用户组及成员关系，保留用户账号、containerd 软件包及 `/var/lib/containerd`。仅卸载 Docker 运行时时也会保留 docker 用户组。
- **Go 环境**：各版本保存在 `/opt/go/goX.Y.Z`，由 `/opt/go/current` 指向当前版本，旧版本会保留。安装或切换后需重新登录或执行 `source ~/.bashrc`；命令软链接可在 Go 菜单中手动创建。
- **状态检测**：启动检测仅执行一次，首页的 SSH 和容器状态使用启动时结果，WireGuard 安装状态在网络管理菜单中刷新。“系统工具 → 查看本次启动信息”可查看检测结果与耗时；工具安装页面提供独立的安装状态刷新。

Go 迁移、PATH、软链接、工具安装状态及无色输出等细节见 [使用指南](docs/USAGE.md)。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [使用指南](docs/USAGE.md) | 功能细节、菜单交互、启动检测、Go 环境与下载行为 |
| [CLI 参数说明](docs/CLI.md) | 命令、安装脚本参数、环境变量、权限和退出状态 |
| [安装更新规范](docs/INSTALL_UPDATE_STANDARD.md) | 安装更新流程、命名、安全要求和验收清单 |
| [CI/CD 规范](docs/CICD_STANDARD.md) | Job 依赖、版本注入、构建矩阵、发布权限和失败恢复 |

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

也可在 GitHub Actions 页面手动触发，填写 `tag_name` 发布。发布说明将直接推送的提交整理为 Markdown 列表，并结合 GitHub 自动生成的 PR、贡献者与完整变更链接。完整流程见 [CI/CD 规范](docs/CICD_STANDARD.md)。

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
    golang/               Go 环境管理
    unattended/           软件包自动更新
    swap/                 Swap 管理
    ups/                  NUT 安装、配置、服务及备份恢复
    startupinfo/          查看本次启动信息
  network/                网络管理菜单
    wireguard/            WireGuard 管理
      interfaces/         接口菜单、运行状态及对端管理
        peers/quickconfig/ 对端快速配置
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
docs/                     使用说明与开发规范
```

独立子菜单在父菜单目录下有对应的 Go 包。参数输入、确认和列表详情由所属页面处理。访问与转发规则共用草稿编辑器及防火墙配置存储，清理菜单调用各模块的清理入口。测试和模板位于其所验证的实现旁。

`internal/firewall/` 根包提供防火墙菜单和供其他模块使用的入口。主菜单和服务组装位于 `internal/firewall/internal/manager/`。配置模板和文件存储位于 `internal/firewall/configuration/`，规则、转发和常用设置的实现及测试分别位于对应子包。

### 开发计划

[首页“常用”与服务器体检方案](docs/SERVER_HEALTH_DEVELOPMENT.md)为待开发设计，不代表当前已实现的功能。
