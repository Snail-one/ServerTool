# ServerTool

[![GitHub Release](https://img.shields.io/github/v/release/Snail-one/ServerTool)](https://github.com/Snail-one/ServerTool/releases/latest)
[![CI](https://github.com/Snail-one/ServerTool/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Snail-one/ServerTool/actions/workflows/ci.yml)
![Linux](https://img.shields.io/badge/Linux-amd64%20%7C%20arm64-276749)
[![Go](https://img.shields.io/github/go-mod/go-version/Snail-one/ServerTool)](go.mod)

ServerTool 是一款用 Go 编写的 Linux 服务器管理工具。运行 `sudo snail`，即可在中文交互菜单中配置 SSH 和防火墙、管理容器、部署 Nginx 站点与证书，或切换 Go 和 Node.js 版本。

[快速开始](#快速开始) · [功能概览](#功能概览) · [使用指南](docs/USAGE.md) · [版本下载](https://github.com/Snail-one/ServerTool/releases) · [反馈问题](https://github.com/Snail-one/ServerTool/issues)

## 快速开始

支持 **Linux amd64（x86_64）和 arm64（aarch64）**。安装脚本需要 `curl` 或 `wget`，以及 `sha256sum` 或 `shasum`。安装和交互管理需要 root 权限。

### 安装并启动

```bash
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh
sudo snail
```

[安装脚本](scripts/install.sh) 会识别系统架构，从 [最新正式版](https://github.com/Snail-one/ServerTool/releases/latest) 下载二进制文件，按 `checksums.txt` 校验 SHA-256 后安装到 `/usr/local/sbin/snail`。

进入菜单后，按页面提示输入编号或字母。输入 `0` 或 `q` 返回上一级，在主菜单输入则退出。通过 `sudo` 启动时，涉及用户目录的操作默认作用于 `SUDO_USER` 指定的用户。

<details>
<summary>使用 wget 或安装指定版本</summary>

使用 wget 安装最新正式版。

```bash
wget -qO- https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh
```

安装指定版本时，将示例中的 `v1.1.1` 替换为 [Releases](https://github.com/Snail-one/ServerTool/releases) 中的目标标签。

```bash
curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/install.sh | sudo sh -s -- v1.1.1
```

</details>

<details>
<summary>仅使用独立 SSH 管理脚本（含 Termux）</summary>

无需安装主程序即可运行 [SSH 管理脚本](scripts/ssh.sh)，管理公钥、登录策略和生效配置。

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

</details>

## 功能概览

| 菜单 | 常用操作 |
| --- | --- |
| 防火墙管理 | 编辑 nftables 访问与转发规则，设置端口映射、SNAT 和 Ping 策略，查看实时流量，恢复首次快照 |
| SSH 管理 | 管理公钥，调整 SSH 端口、密码登录和 root 登录策略，查看生效配置 |
| 应用服务 → Containers（容器管理） | 管理 Docker、Podman 和 Compose 项目，配置 Docker 代理与日志轮转，清理资源 |
| 应用服务 → Nginx | 部署反向代理、静态站点和 TCP/UDP 转发，管理系统与容器 Nginx，申请、导入和自动续签证书 |
| 配置管理 | 配置 Bash、自动补全、Vim、tmux 和用户 HTTP/HTTPS 代理 |
| 系统工具 | 批量安装命令行工具，管理软件包自动更新、Swap 和 UPS（NUT） |
| 网络管理 | 管理 WireGuard，用 tcpdump 或 TShark 抓包，通过 vnStat 查看流量 |
| 开发环境 | 安装、切换和修复 Go 与 Node.js 版本，安装 C/C++ 和汇编工具，移除 VS Code Server |
| 清理配置 | 按模块清理托管配置，管理备份、临时文件和程序数据 |

> [!WARNING]
> 远程修改 SSH 或防火墙前，请保留当前连接。更改后先从另一个终端验证新连接，再关闭原会话。重建防火墙规则时，未转换的旧规则不会保留。

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `sudo snail` | 打开交互菜单 |
| `snail --help` | 查看命令帮助 |
| `snail --version` | 查看版本、提交和构建信息 |
| `sudo snail update` | 更新到最新正式版 |
| `sudo snail uninstall` | 卸载主程序，默认保留数据和备份 |

### 卸载与数据保留

卸载主程序会保留已生效的系统和用户配置。如需恢复配置，请先进入「清理配置」，按模块核对影响并完成清理，再卸载程序。

> [!CAUTION]
> 卸载时选择删除数据，或成功执行「清理全部本工具配置」，都会删除整个 `/var/lib/snailtool/`，包括备份、首次快照和抓包文件。请提前将需要保留的文件复制到其他目录。详见[卸载与清理](docs/USAGE.md#卸载与清理)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [使用指南](docs/USAGE.md) | 菜单与备份、容器、开发环境、Nginx 站点和证书操作 |
| [CLI 参数说明](docs/CLI.md) | 命令、安装选项、环境变量、权限和退出状态 |
| [架构与清理说明](docs/ARCHITECTURE.md) | 项目结构、数据路径、外部程序和各模块清理范围 |
| [Nginx 配置与证书管理](docs/NGINX.md) | 配置解析、站点变更、证书库、续签机制与验收 |
| [开发规范](docs/DEVELOPMENT.md) | 代码组织、交互约定、配置写入和测试要求 |

## 开发与构建

在仓库根目录使用 **Go 1.27.4 或更高版本** 构建。

```bash
go build -o dist/snail .
./dist/snail --version
sudo ./dist/snail
```

也可执行 `bash ./scripts/build_linux.sh` 构建当前架构的 Linux 版本，输出路径同为 `dist/snail`。

<details>
<summary>本地检查与集成测试</summary>

```bash
gofmt -l ./*.go internal
go vet ./...
go test ./...
```

格式检查通过时，`gofmt` 不输出文件名。

防火墙集成测试使用临时网络命名空间、虚拟网卡和实际 nftables 规则检查 Docker 网桥的转发方向、拒绝优先级与连接标记。Linux 环境安装 `nftables`、`iproute2`、`iputils-ping` 和 `procps` 后，可运行下列命令。也可省略 `-exec 'sudo -n'`，由支持非特权用户和网络命名空间的系统运行。

```bash
go test -tags=integration -exec 'sudo -n' ./internal/firewall/forward -run '^TestNftablesForwardingIntegration$' -count=1
```

</details>

推送 `v*` 标签或手动触发[发布工作流](.github/workflows/release.yml) 后，项目会先运行 [CI 检查](.github/workflows/ci.yml)，通过后将 Linux amd64、arm64 二进制文件和 `checksums.txt` 发布到 [GitHub Releases](https://github.com/Snail-one/ServerTool/releases)。
