#!/bin/sh
# ServerTool SSH 管理独立脚本
# 供无法安装主程序或主程序未提供二进制的平台使用。

set -u

TERMUX_MODE=0
case "${SNAIL_SSH_TERMUX:-auto}" in
	1|true|yes|on) TERMUX_MODE=1 ;;
	0|false|no|off) TERMUX_MODE=0 ;;
	*)
		if [ -n "${TERMUX_VERSION:-}" ] || [ "${PREFIX:-}" = "/data/data/com.termux/files/usr" ]; then
			TERMUX_MODE=1
		fi
		;;
esac
TERMUX_PREFIX="${PREFIX:-/data/data/com.termux/files/usr}"

if [ "$TERMUX_MODE" = "1" ]; then
	TERMUX_DEFAULT_HOME="${HOME:-${TERMUX_PREFIX%/usr}/home}"
	DATA_DIR="${SNAILTOOL_DATA_DIR:-${TERMUX_DEFAULT_HOME}/.snailtool}"
	SSHD_CONFIG="${SNAIL_SSHD_CONFIG:-${TERMUX_PREFIX}/etc/ssh/sshd_config}"
	SSHD_CONFIG_DIR="${SNAIL_SSHD_CONFIG_DIR:-${TERMUX_PREFIX}/etc/ssh/sshd_config.d}"
	CUSTOM_SSHD_CONFIG="${SNAIL_SSHD_CUSTOM_CONFIG:-${SSHD_CONFIG_DIR}/99-custom.conf}"
	NFTABLES_CONFIG="${SNAIL_NFTABLES_CONFIG:-/etc/nftables.conf}"
else
	DATA_DIR="${SNAILTOOL_DATA_DIR:-/var/lib/snailtool}"
	SSHD_CONFIG="${SNAIL_SSHD_CONFIG:-/etc/ssh/sshd_config}"
	SSHD_CONFIG_DIR="${SNAIL_SSHD_CONFIG_DIR:-/etc/ssh/sshd_config.d}"
	CUSTOM_SSHD_CONFIG="${SNAIL_SSHD_CUSTOM_CONFIG:-${SSHD_CONFIG_DIR}/99-custom.conf}"
	NFTABLES_CONFIG="${SNAIL_NFTABLES_CONFIG:-/etc/nftables.conf}"
fi
SSHD_BIN="${SNAIL_SSHD_BIN:-}"

SSHD_BEGIN="# ===== BEGIN SNAIL SSHD CONFIG ====="
SSHD_END="# ===== END SNAIL SSHD CONFIG ====="
SSHD_LEGACY_BEGIN="# ===== BEGIN SNAIL TOOL SERVERTOOL SSHD CONFIG ====="
SSHD_LEGACY_END="# ===== END SNAIL TOOL SERVERTOOL SSHD CONFIG ====="

INCLUDE_BEGIN="# ===== BEGIN SNAIL SSH INCLUDE CONFIG ====="
INCLUDE_END="# ===== END SNAIL SSH INCLUDE CONFIG ====="
INCLUDE_LEGACY_BEGIN="# ===== BEGIN SNAIL SSH INCLUDE ====="
INCLUDE_LEGACY_END="# ===== END SNAIL SSH INCLUDE ====="

KEYS_BEGIN="# ===== BEGIN SNAIL SSH AUTHORIZED KEYS CONFIG ====="
KEYS_END="# ===== END SNAIL SSH AUTHORIZED KEYS CONFIG ====="
KEYS_LEGACY_BEGIN="# ===== BEGIN SNAIL SSH AUTHORIZED KEYS ====="
KEYS_LEGACY_END="# ===== END SNAIL SSH AUTHORIZED KEYS ====="

PORT_DISABLED_PREFIX="# SNAIL disabled duplicate Port: "
PACKET_COUNTER_MARKER="# SNAIL PACKET COUNTERS: "
SSH_RULE_TAG="snail:ssh-ports"

RESET=""
BOLD=""
DIM=""
ORANGE=""
BLUE=""
GREEN=""
YELLOW=""
RED=""
GRAY=""
WHITE=""
LIGHT_BLUE=""

COLOR_ENABLED=0
INPUT_FD=0
INPUT_ENDED=0
TMP_DIR=""
TMP_COUNTER=0
NEW_TEMP=""
TEMP_FILE=""
ERR_MSG=""
REPLY_VALUE=""
BACKUP_RESULT=""
SEP=""
CR=""

ACCOUNT_LOADED=0
ACCOUNT_NAME=""
ACCOUNT_HOME=""
ACCOUNT_UID=""
ACCOUNT_GID=""
AUTH_KEYS=""

SETTINGS_FILE=""
ROWS_FILE=""
SSHD_SOURCE=""
KEY_AWK_LIB=""

# 内部记录字段分隔符（非空白字符，避免 read 折叠空字段）
SEP="$(printf '\034')"
CR="$(printf '\r')"

init_colors() {
	if [ "${NO_COLOR+set}" = "set" ]; then
		return 0
	fi
	if [ "${FORCE_COLOR:-0}" != "1" ]; then
		if [ "${TERM:-}" = "dumb" ] || [ ! -t 1 ]; then
			return 0
		fi
	fi
	COLOR_ENABLED=1
	RESET="$(printf '\033[0m')"
	BOLD="$(printf '\033[1m')"
	DIM="$(printf '\033[2m')"
	ORANGE="$(printf '\033[38;5;208m')"
	BLUE="$(printf '\033[34m')"
	GREEN="$(printf '\033[32m')"
	YELLOW="$(printf '\033[33m')"
	RED="$(printf '\033[31m')"
	GRAY="$(printf '\033[90m')"
	WHITE="$(printf '\033[97m')"
	LIGHT_BLUE="$(printf '\033[94m')"
}

col() {
	_col_seq=$1
	_col_text=$2
	if [ "$COLOR_ENABLED" = "1" ]; then
		printf '%s%s%s' "$_col_seq" "$_col_text" "$RESET"
	else
		printf '%s' "$_col_text"
	fi
}

log_info() {
	printf '%s %s\n' "$(col "$BLUE" "[信息]")" "$*"
}

log_warn() {
	printf '%s %s\n' "$(col "$YELLOW" "[警告]")" "$*"
}

log_error() {
	printf '%s %s\n' "$(col "$RED" "[错误]")" "$*" >&2
}

set_error() {
	ERR_MSG=$1
}

usage() {
	cat <<'EOF'
用法：
  sudo sh scripts/ssh.sh
  curl -fsSL https://raw.githubusercontent.com/Snail-one/ServerTool/main/scripts/ssh.sh | sudo sh
  sh scripts/ssh.sh --help

ServerTool SSH 管理独立脚本，用于无法安装主程序或未提供主程序二进制的平台。
提供与主程序一致的 SSH 管理功能：SSH 公钥、SSH 安全策略、查看生效配置、
Root SSH 登录策略，以及 SSH 配置和备份清理。配置路径、托管标记和备份目录
与主程序保持一致。

Linux 下需要 root 权限运行。依赖 POSIX sh、OpenSSH（sshd、ssh-keygen）及常用
基础命令；检测到已加载的 ServerTool 防火墙表 inet snail 时，会按主程序规则同步
SSH 端口。

在 Termux 中会自动启用 Termux 模式：无需 root，默认配置目录为 $PREFIX/etc/ssh，
备份目录为 $HOME/.snailtool，SSH 重载优先使用 termux-services，其次向 sshd 发送 HUP。
可通过 SNAIL_SSH_TERMUX=0/1 强制关闭或开启 Termux 模式。

可选环境变量：
  NO_COLOR                 禁用颜色输出
  FORCE_COLOR=1            强制保留 ANSI 颜色输出
  SNAILTOOL_DATA_DIR        数据目录，默认为 /var/lib/snailtool（Termux 为 $HOME/.snailtool）
  SNAIL_SSHD_CONFIG         sshd 主配置，默认 /etc/ssh/sshd_config（Termux 为 $PREFIX/etc/ssh/sshd_config）
  SNAIL_SSHD_CONFIG_DIR     sshd 配置目录，默认 /etc/ssh/sshd_config.d（Termux 为 $PREFIX/etc/ssh/sshd_config.d）
  SNAIL_SSHD_CUSTOM_CONFIG  自定义配置，默认为 <配置目录>/99-custom.conf
  SNAIL_SSHD_BIN            sshd 命令路径，默认自动查找
  SNAIL_NFTABLES_CONFIG     防火墙配置，默认为 /etc/nftables.conf
EOF
}

try_temp_base() {
	_ttb_base=$1
	[ -n "$_ttb_base" ] || return 1
	[ -d "$_ttb_base" ] && [ -w "$_ttb_base" ] || return 1
	TMP_DIR=$(mktemp -d "${_ttb_base}/snail-ssh.XXXXXX" 2>/dev/null) || return 1
	return 0
}

init_temp_dir() {
	TMP_DIR=""
	if [ -n "${TMPDIR:-}" ]; then
		try_temp_base "$TMPDIR" || :
	fi
	if [ -z "$TMP_DIR" ] && [ "$TERMUX_MODE" = "1" ]; then
		try_temp_base "${TERMUX_PREFIX}/tmp" || :
		if [ -z "$TMP_DIR" ] && [ -n "${HOME:-}" ]; then
			try_temp_base "$HOME" || :
		fi
	fi
	if [ -z "$TMP_DIR" ]; then
		try_temp_base /tmp || :
	fi
	if [ -z "$TMP_DIR" ]; then
		log_error "无法创建临时目录"
		exit 1
	fi
	chmod 700 "$TMP_DIR" 2>/dev/null || :
	SETTINGS_FILE="${TMP_DIR}/sshd.settings"
	ROWS_FILE="${TMP_DIR}/sshd.rows"
	KEY_AWK_LIB="${TMP_DIR}/keyparse.awk"
	cat >"$KEY_AWK_LIB" <<'AWK_EOF'
BEGIN {
	split("ssh-ed25519 ssh-rsa ecdsa-sha2-nistp256 ecdsa-sha2-nistp384 ecdsa-sha2-nistp521 sk-ssh-ed25519@openssh.com sk-ecdsa-sha2-nistp256@openssh.com ssh-ed25519-cert-v01@openssh.com ssh-rsa-cert-v01@openssh.com ecdsa-sha2-nistp256-cert-v01@openssh.com ecdsa-sha2-nistp384-cert-v01@openssh.com ecdsa-sha2-nistp521-cert-v01@openssh.com", _kt_list, " ")
	for (_kt_i in _kt_list) KEYTYPE[_kt_list[_kt_i]] = 1
}
function trim_ws(s) {
	sub(/^[ \t\r]+/, "", s)
	sub(/[ \t\r]+$/, "", s)
	return s
}
function parse_key(s,   first, n, i, c, quoted, escaped, optend, rest, kt, body, comment) {
	PK_OPT = ""; PK_TYPE = ""; PK_BODY = ""; PK_COMMENT = ""
	s = trim_ws(s)
	if (s == "" || substr(s, 1, 1) == "#") return 0
	if (match(s, /[ \t]/)) first = substr(s, 1, RSTART - 1)
	else first = s
	if (!(first in KEYTYPE)) {
		quoted = 0; escaped = 0; n = length(s); optend = 0
		for (i = 1; i <= n; i++) {
			c = substr(s, i, 1)
			if (escaped) { escaped = 0; continue }
			if (quoted && c == "\\") { escaped = 1; continue }
			if (c == "\"") { quoted = !quoted; continue }
			if (!quoted && (c == " " || c == "\t")) { optend = i - 1; break }
		}
		if (optend == 0) return 0
		PK_OPT = substr(s, 1, optend)
		s = substr(s, optend + 1)
		sub(/^[ \t]+/, "", s)
	}
	if (s == "") return 0
	if (!match(s, /[ \t]+/)) return 0
	kt = substr(s, 1, RSTART - 1)
	rest = substr(s, RSTART + RLENGTH)
	if (!(kt in KEYTYPE)) return 0
	if (rest == "") return 0
	if (match(rest, /[ \t]+/)) {
		body = substr(rest, 1, RSTART - 1)
		comment = substr(rest, RSTART + RLENGTH)
		comment = trim_ws(comment)
		gsub(/[ \t]+/, " ", comment)
	} else {
		body = rest
		comment = ""
	}
	if (body == "") return 0
	PK_TYPE = kt; PK_BODY = body; PK_COMMENT = comment
	return 1
}
AWK_EOF
}

cleanup() {
	if [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ]; then
		rm -rf "$TMP_DIR"
	fi
}

alloc_temp() {
	NEW_TEMP=$(mktemp "${TMP_DIR}/t.XXXXXX") || NEW_TEMP="${TMP_DIR}/t.$$.${RANDOM:-0}"
}

setup_input() {
	if [ "${SNAIL_SSH_STDIN:-0}" = "1" ]; then
		INPUT_FD=0
		return 0
	fi
	if [ ! -t 0 ] && ( : < /dev/tty ) 2>/dev/null; then
		exec 3</dev/tty
		INPUT_FD=3
	fi
}

lower_text() {
	printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

is_return_choice() {
	case "$1" in
		0|q|Q|exit|EXIT|返回) return 0 ;;
	esac
	_lr=$(lower_text "$1")
	case "$_lr" in
		0|q|exit|返回) return 0 ;;
	esac
	return 1
}

prompt_line() {
	_pl_prompt=$1
	printf '%s %s ' "$(col "$BOLD$ORANGE" "❯")" "$_pl_prompt"
	_pl_line=""
	if [ "$INPUT_FD" = "3" ]; then
		if ! IFS= read -r _pl_line <&3; then
			INPUT_ENDED=1
			printf '\n'
			return 1
		fi
	else
		if ! IFS= read -r _pl_line; then
			INPUT_ENDED=1
			printf '\n'
			return 1
		fi
	fi
	_pl_line=${_pl_line%"$CR"}
	_pl_line=$(printf '%s' "$_pl_line" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
	REPLY_VALUE=$_pl_line
	return 0
}

confirm_yn() {
	_cy_prompt=$1
	while :; do
		prompt_line "$_cy_prompt" || return 2
		_cy_value=$REPLY_VALUE
		if is_return_choice "$_cy_value"; then
			return 2
		fi
		_cy_value=$(lower_text "$_cy_value")
		case "$_cy_value" in
			y|yes) return 0 ;;
			""|n|no) return 1 ;;
			*)
				printf '%s\n' "$(col "$YELLOW" "请输入 y 或 n，或输入 0/q 返回")"
				;;
		esac
	done
}

confirm_default_yes() {
	_cdy_prompt=$1
	while :; do
		prompt_line "$_cdy_prompt" || return 2
		_cdy_value=$REPLY_VALUE
		if is_return_choice "$_cdy_value"; then
			return 2
		fi
		_cdy_value=$(lower_text "$_cdy_value")
		case "$_cdy_value" in
			""|y|yes) return 0 ;;
			n|no) return 1 ;;
			*)
				printf '%s\n' "$(col "$YELLOW" "请输入 y 或 n")"
				;;
		esac
	done
}

pause() {
	if [ "$INPUT_ENDED" = "1" ]; then
		return 0
	fi
	printf '\n%s ' "$(col "$DIM" "按回车返回菜单…")"
	_pause_line=""
	if [ "$INPUT_FD" = "3" ]; then
		IFS= read -r _pause_line <&3 || INPUT_ENDED=1
	else
		IFS= read -r _pause_line || INPUT_ENDED=1
	fi
	printf '\n'
}

run_action() {
	_ra_failure=$1
	shift
	ERR_MSG=""
	_ra_rc=0
	"$@" || _ra_rc=$?
	if [ "$_ra_rc" -eq 2 ] || [ "$INPUT_ENDED" = "1" ]; then
		ERR_MSG=""
		return 0
	fi
	if [ "$_ra_rc" -ne 0 ]; then
		if [ -n "$ERR_MSG" ]; then
			log_error "$ERR_MSG"
		fi
		log_error "$_ra_failure"
		ERR_MSG=""
	fi
	pause
	return 0
}

ui_clear() {
	if [ -t 1 ] && [ "${TERM:-}" != "dumb" ]; then
		printf '\033[2J\033[H\033[3J'
	fi
}

menu_title() {
	printf '%s %s\n' "$(col "$ORANGE" "╭─")" "$(col "$BOLD$ORANGE" "ServerTool  ›  $*")"
	printf '%s\n' "$(col "$ORANGE" "╰──────────────────────────────────────────────")"
	printf '\n'
}

menu_option() {
	printf '  %s %s\n' "$(col "$BOLD$BLUE" "$1")" "$2"
}

menu_option_hint() {
	if [ -n "${3:-}" ]; then
		printf '  %s %s %s\n' "$(col "$BOLD$BLUE" "$1")" "$2" "$(col "$GRAY" "-- $3")"
	else
		printf '  %s %s\n' "$(col "$BOLD$BLUE" "$1")" "$2"
	fi
}

menu_shortcut_hint() {
	if [ -n "${3:-}" ]; then
		printf '  %s %s %s\n' "$(col "$BOLD$ORANGE" "$1")" "$2" "$(col "$GRAY" "-- $3")"
	else
		printf '  %s %s\n' "$(col "$BOLD$ORANGE" "$1")" "$2"
	fi
}

menu_option_status() {
	if [ -n "${3:-}" ]; then
		printf '  %s %s %s\n' "$(col "$BOLD$BLUE" "$1")" "$2" "$3"
	else
		printf '  %s %s\n' "$(col "$BOLD$BLUE" "$1")" "$2"
	fi
}

menu_exit() {
	printf '\n  %s %s\n\n' "$(col "$BOLD$YELLOW" "$1")" "$(col "$DIM" "$2")"
}

invalid_choice() {
	printf '%s\n' "$(col "$YELLOW" "无效选项，请重新输入")"
}

card_start() {
	_cs_title=$1
	_cs_color=$2
	printf '\n%s\n' "$(col "$BOLD$_cs_color" "╭─ $_cs_title")"
}

card_row() {
	printf '%s %s %s\n' "$(col "$ORANGE" "│")" "$(col "$ORANGE" "$1：")" "$2"
}

card_detail() {
	printf '%s   %s\n' "$(col "$ORANGE" "│")" "$(col "$GRAY" "$1")"
}

card_end() {
	printf '%s\n' "$(col "$ORANGE" "╰──────────────────────────────────────────────")"
}

print_field() {
	printf '%s%s\n' "$(col "$ORANGE" "$1：")" "$2"
}

configured_badge() {
	if [ "$1" = "1" ]; then
		col "$ORANGE" "[已配置]"
	else
		col "$GRAY" "[未配置]"
	fi
}

software_badge() {
	if [ "$2" = "1" ]; then
		col "$ORANGE" "[$1]"
	else
		col "$GRAY" "[$1]"
	fi
}

status_badge() {
	_sb_state=$1
	case "$_sb_state" in
		安全) col "$GREEN" "[$_sb_state]" ;;
		风险) col "$RED" "[$_sb_state]" ;;
		信息) col "$ORANGE" "[$_sb_state]" ;;
		"") printf '' ;;
		*) col "$YELLOW" "[$_sb_state]" ;;
	esac
}

state_text() {
	if [ "$2" = "1" ]; then
		col "$ORANGE" "$1"
	else
		col "$GRAY" "$1"
	fi
}

require_root() {
	if [ "$TERMUX_MODE" = "1" ]; then
		return 0
	fi
	if [ "$(id -u)" -ne 0 ]; then
		log_error "该操作需要 root 权限，请使用 sudo sh scripts/ssh.sh 运行"
		exit 1
	fi
}

require_commands() {
	for _rc_cmd in awk sed grep chmod chown cp mv rm mkdir cat tr date cmp stat dirname basename wc sort tail find mktemp; do
		if [ "$TERMUX_MODE" = "1" ] && [ "$_rc_cmd" = "chown" ]; then
			continue
		fi
		if ! command -v "$_rc_cmd" >/dev/null 2>&1; then
			log_error "缺少必要命令：$_rc_cmd"
			exit 1
		fi
	done
}

resolve_sshd_bin() {
	if [ -n "$SSHD_BIN" ]; then
		return 0
	fi
	if [ "$TERMUX_MODE" = "1" ] && [ -x "${TERMUX_PREFIX}/bin/sshd" ]; then
		SSHD_BIN="${TERMUX_PREFIX}/bin/sshd"
		return 0
	fi
	if [ -x /usr/sbin/sshd ]; then
		SSHD_BIN=/usr/sbin/sshd
		return 0
	fi
	if command -v sshd >/dev/null 2>&1; then
		SSHD_BIN=$(command -v sshd)
		return 0
	fi
	SSHD_BIN=""
}

# 检查路径：拒绝软链接；PATH_STATE 为 present 或 missing。
path_state() {
	_ps_path=$1
	case "$_ps_path" in
		/*) ;;
		*)
			set_error "路径必须为绝对路径: $_ps_path"
			return 1
			;;
	esac
	_ps_cur=""
	_ps_rest=${_ps_path#/}
	while :; do
		case "$_ps_rest" in
			*/*)
				_ps_part=${_ps_rest%%/*}
				_ps_rest=${_ps_rest#*/}
				_ps_last=0
				;;
			*)
				_ps_part=$_ps_rest
				_ps_rest=""
				_ps_last=1
				;;
		esac
		if [ -z "$_ps_part" ]; then
			set_error "无效路径: $_ps_path"
			return 1
		fi
		case "$_ps_part" in
			.|..)
				set_error "路径包含不明确的目录: $_ps_path"
				return 1
				;;
		esac
		_ps_cur="${_ps_cur}/${_ps_part}"
		if [ -L "$_ps_cur" ]; then
			set_error "拒绝通过软链接访问配置: $_ps_cur"
			return 1
		fi
		if [ -e "$_ps_cur" ]; then
			if [ "$_ps_last" = "1" ]; then
				if [ ! -f "$_ps_cur" ]; then
					set_error "目标路径不是普通文件: $_ps_path"
					return 1
				fi
				PATH_STATE=present
				return 0
			fi
			if [ ! -d "$_ps_cur" ]; then
				set_error "目标路径父级不是目录: $_ps_cur"
				return 1
			fi
		else
			PATH_STATE=missing
			return 0
		fi
		[ "$_ps_last" = "1" ] && {
			PATH_STATE=present
			return 0
		}
	done
}

# 检查写入目标：父目录必须存在，目标可为缺失或普通文件，拒绝软链接。
validate_write_target() {
	_vwt_path=$1
	case "$_vwt_path" in
		/*) ;;
		*)
			set_error "路径必须为绝对路径: $_vwt_path"
			return 1
			;;
	esac
	_vwt_cur=""
	_vwt_rest=${_vwt_path#/}
	while :; do
		case "$_vwt_rest" in
			*/*)
				_vwt_part=${_vwt_rest%%/*}
				_vwt_rest=${_vwt_rest#*/}
				_vwt_last=0
				;;
			*)
				_vwt_part=$_vwt_rest
				_vwt_rest=""
				_vwt_last=1
				;;
		esac
		if [ -z "$_vwt_part" ]; then
			set_error "无效的目标文件路径: $_vwt_path"
			return 1
		fi
		case "$_vwt_part" in
			.|..)
				set_error "路径包含不明确的目录: $_vwt_path"
				return 1
				;;
		esac
		_vwt_cur="${_vwt_cur}/${_vwt_part}"
		if [ -L "$_vwt_cur" ]; then
			set_error "拒绝通过软链接写入配置: $_vwt_cur"
			return 1
		fi
		if [ "$_vwt_last" = "1" ]; then
			if [ -e "$_vwt_cur" ] && [ ! -f "$_vwt_cur" ]; then
				set_error "拒绝写入非普通文件: $_vwt_path"
				return 1
			fi
			return 0
		fi
		if [ ! -d "$_vwt_cur" ]; then
			set_error "目标文件父目录不存在: $_vwt_cur"
			return 1
		fi
	done
}

ensure_private_dir() {
	_epd_path=$1
	case "$_epd_path" in
		/*) ;;
		*)
			set_error "数据目录必须为绝对路径: $_epd_path"
			return 1
			;;
	esac
	_epd_cur=""
	_epd_rest=${_epd_path#/}
	while :; do
		case "$_epd_rest" in
			*/*)
				_epd_part=${_epd_rest%%/*}
				_epd_rest=${_epd_rest#*/}
				_epd_last=0
				;;
			*)
				_epd_part=$_epd_rest
				_epd_rest=""
				_epd_last=1
				;;
		esac
		if [ -z "$_epd_part" ]; then
			set_error "数据目录路径无效: $_epd_path"
			return 1
		fi
		case "$_epd_part" in
			.|..)
				set_error "数据目录路径包含不明确的目录: $_epd_path"
				return 1
				;;
		esac
		_epd_cur="${_epd_cur}/${_epd_part}"
		if [ -L "$_epd_cur" ]; then
			set_error "数据目录路径不是普通目录，拒绝使用: $_epd_cur"
			return 1
		fi
		if [ ! -e "$_epd_cur" ]; then
			if ! (umask 077; mkdir "$_epd_cur") 2>/dev/null; then
				if [ -L "$_epd_cur" ] || [ ! -d "$_epd_cur" ]; then
					set_error "创建数据目录失败: $_epd_cur"
					return 1
				fi
			fi
		elif [ ! -d "$_epd_cur" ]; then
			set_error "数据目录路径不是普通目录，拒绝使用: $_epd_cur"
			return 1
		fi
		if [ "$_epd_last" = "1" ]; then
			if ! chmod 700 "$_epd_cur" 2>/dev/null; then
				set_error "设置数据目录权限失败: $_epd_cur"
				return 1
			fi
			return 0
		fi
	done
}

ensure_private_subdirs() {
	_eps_base=$1
	_eps_rel=$2
	_eps_cur=$_eps_base
	if [ "$_eps_rel" = "." ] || [ -z "$_eps_rel" ]; then
		return 0
	fi
	_eps_rest=$_eps_rel
	while [ -n "$_eps_rest" ]; do
		case "$_eps_rest" in
			*/*)
				_eps_part=${_eps_rest%%/*}
				_eps_rest=${_eps_rest#*/}
				;;
			*)
				_eps_part=$_eps_rest
				_eps_rest=""
				;;
		esac
		[ -n "$_eps_part" ] || continue
		_eps_cur="${_eps_cur}/${_eps_part}"
		ensure_private_dir "$_eps_cur" || return 1
	done
	return 0
}

# 原子写入：目标存在时默认保留原权限和属主；force=1 强制执行指定权限。
atomic_write_from_file() {
	_aw_target=$1
	_aw_mode=$2
	_aw_force=$3
	_aw_src=$4
	validate_write_target "$_aw_target" || return 1
	_aw_existing=0
	_aw_owner=""
	_aw_use_mode=$_aw_mode
	if [ -e "$_aw_target" ]; then
		_aw_existing=1
		_aw_stat_mode=$(stat -c '%a' "$_aw_target" 2>/dev/null) || {
			set_error "读取目标文件权限失败: $_aw_target"
			return 1
		}
		_aw_owner=$(stat -c '%u:%g' "$_aw_target" 2>/dev/null) || {
			set_error "读取目标文件所有者失败: $_aw_target"
			return 1
		}
		if [ "$_aw_force" != "1" ]; then
			_aw_use_mode=$_aw_stat_mode
		fi
	fi
	_aw_dir=$(dirname "$_aw_target")
	_aw_try=0
	_aw_tmp=""
	while :; do
		TMP_COUNTER=$((TMP_COUNTER + 1))
		_aw_tmp="${_aw_dir}/.servertool-atomic-$$-${TMP_COUNTER}"
		if (umask 077; set -C; : >"$_aw_tmp") 2>/dev/null; then
			break
		fi
		_aw_try=$((_aw_try + 1))
		if [ "$_aw_try" -ge 100 ]; then
			set_error "在目标目录创建临时文件失败: $_aw_dir"
			return 1
		fi
	done
	if ! cp "$_aw_src" "$_aw_tmp" 2>/dev/null; then
		rm -f "$_aw_tmp"
		set_error "写入临时文件失败: $_aw_tmp"
		return 1
	fi
	if ! chmod "$_aw_use_mode" "$_aw_tmp" 2>/dev/null; then
		rm -f "$_aw_tmp"
		set_error "设置目标文件权限失败: $_aw_target"
		return 1
	fi
	if [ "$_aw_existing" = "1" ] && [ -n "$_aw_owner" ] && [ "$TERMUX_MODE" != "1" ]; then
		if ! chown "$_aw_owner" "$_aw_tmp" 2>/dev/null; then
			rm -f "$_aw_tmp"
			set_error "设置目标文件所有者失败: $_aw_target"
			return 1
		fi
	fi
	if ! validate_write_target "$_aw_target"; then
		rm -f "$_aw_tmp"
		return 1
	fi
	if [ "$_aw_existing" = "1" ] && [ ! -f "$_aw_target" ]; then
		rm -f "$_aw_tmp"
		set_error "目标文件在写入期间发生变化，未覆盖: $_aw_target"
		return 1
	fi
	if [ "$_aw_existing" = "0" ] && [ -e "$_aw_target" ]; then
		rm -f "$_aw_tmp"
		set_error "目标文件在写入期间发生变化，未覆盖: $_aw_target"
		return 1
	fi
	if ! mv -f "$_aw_tmp" "$_aw_target" 2>/dev/null; then
		rm -f "$_aw_tmp"
		set_error "原子替换目标文件失败: $_aw_target"
		return 1
	fi
	return 0
}

prune_backups() {
	_pb_dir=$1
	_pb_base=$2
	_pb_latest=$3
	alloc_temp
	_pb_list=$NEW_TEMP
	alloc_temp
	_pb_candidates=$NEW_TEMP
	(cd "$_pb_dir" 2>/dev/null && ls -1t) >"$_pb_list" 2>/dev/null || : >"$_pb_list"
	awk -v base="$_pb_base" '
		BEGIN { prefix = base ".bak." }
		index($0, prefix) == 1 {
			rest = substr($0, length(prefix) + 1)
			if (rest ~ /^[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]_[0-9][0-9][0-9][0-9][0-9][0-9]-[0-9]+$/) print
		}
	' "$_pb_list" >"$_pb_candidates"
	_pb_latest_name=$(basename "$_pb_latest")
	_pb_found=0
	if grep -Fxq "$_pb_latest_name" "$_pb_candidates" 2>/dev/null; then
		_pb_found=1
	fi
	if [ "$_pb_found" != "1" ]; then
		set_error "本次新备份已被其他操作移除: $_pb_latest"
		return 1
	fi
	_pb_keep=1
	while IFS= read -r _pb_name; do
		[ -n "$_pb_name" ] || continue
		if [ "$_pb_name" = "$_pb_latest_name" ]; then
			continue
		fi
		if [ "$_pb_keep" -lt 10 ]; then
			_pb_keep=$((_pb_keep + 1))
		else
			if ! rm -f "${_pb_dir}/${_pb_name}" 2>/dev/null; then
				set_error "无法删除旧备份: ${_pb_dir}/${_pb_name}"
				return 1
			fi
		fi
	done <"$_pb_candidates"
	return 0
}

# 生成私有备份快照，与主程序目录结构和保留策略一致。
backup_snapshot() {
	_bs_source=$1
	_bs_module=$2
	path_state "$_bs_source" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		set_error "备份来源不存在: $_bs_source"
		return 1
	fi
	ensure_private_dir "$DATA_DIR" || return 1
	ensure_private_dir "${DATA_DIR}/backups" || return 1
	ensure_private_dir "${DATA_DIR}/backups/${_bs_module}" || return 1
	_bs_rel=${_bs_source#/}
	_bs_reldir=$(dirname "$_bs_rel")
	ensure_private_subdirs "${DATA_DIR}/backups/${_bs_module}" "$_bs_reldir" || return 1
	_bs_dir="${DATA_DIR}/backups/${_bs_module}/${_bs_reldir}"
	_bs_base=$(basename "$_bs_source")
	_bs_ts=$(date +%Y%m%d_%H%M%S)
	_bs_n=$$
	_bs_try=0
	while :; do
		_bs_target="${_bs_dir}/${_bs_base}.bak.${_bs_ts}-${_bs_n}"
		if (umask 077; set -C; : >"$_bs_target") 2>/dev/null; then
			if cp "$_bs_source" "$_bs_target" 2>/dev/null; then
				if ! chmod 600 "$_bs_target" 2>/dev/null; then
					rm -f "$_bs_target"
					set_error "设置备份文件权限失败: $_bs_target"
					return 1
				fi
				break
			fi
			rm -f "$_bs_target"
			set_error "写入备份失败: $_bs_target"
			return 1
		fi
		_bs_n=$((_bs_n + 1))
		_bs_try=$((_bs_try + 1))
		if [ "$_bs_try" -ge 1000 ]; then
			set_error "创建备份文件失败: $_bs_dir"
			return 1
		fi
	done
	if ! prune_backups "$_bs_dir" "$_bs_base" "$_bs_target"; then
		set_error "新备份已保存，但清理超额备份失败: $ERR_MSG"
		return 1
	fi
	BACKUP_RESULT=$_bs_target
	return 0
}

# 校验托管区块标记：无标记或成对且独占一行。
marker_validate_file() {
	_mv_file=$1
	_mv_begin=$2
	_mv_end=$3
	awk -v b="$_mv_begin" -v e="$_mv_end" '
		function trim(s) {
			sub(/^[ \t\r]+/, "", s)
			sub(/[ \t\r]+$/, "", s)
			return s
		}
		{
			line = $0
			sub(/\r$/, "", line)
			t = line
			while ((i = index(t, b)) > 0) {
				bc++
				if (bline == 0) {
					bline = NR
					bok = (trim(line) == b)
				}
				t = substr(t, i + length(b))
			}
			t = line
			while ((i = index(t, e)) > 0) {
				ec++
				if (eline == 0) {
					eline = NR
					eok = (trim(line) == e)
				}
				t = substr(t, i + length(e))
			}
		}
		END {
			if (bc == 0 && ec == 0) exit 0
			if (bc != 1 || ec != 1 || bline > eline || !bok || !eok) exit 1
			exit 0
		}
	' "$_mv_file"
}

marker_any_present() {
	_map_file=$1
	_map_a=$2
	_map_b=$3
	awk -v a="$_map_a" -v b="$_map_b" '
		index($0, a) > 0 || index($0, b) > 0 { found = 1 }
		END { exit found ? 0 : 1 }
	' "$_map_file"
}

# 将旧标记规范化为当前标记；dest 总是完整输出。
normalize_markers_file() {
	_nm_src=$1
	_nm_dest=$2
	_nm_begin=$3
	_nm_end=$4
	_nm_lbegin=$5
	_nm_lend=$6
	if ! marker_validate_file "$_nm_src" "$_nm_begin" "$_nm_end"; then
		set_error "托管区块标记重复、缺失或顺序异常，未修改配置: $_nm_begin"
		return 1
	fi
	if ! marker_validate_file "$_nm_src" "$_nm_lbegin" "$_nm_lend"; then
		set_error "托管区块标记重复、缺失或顺序异常，未修改配置: $_nm_lbegin"
		return 1
	fi
	_nm_cur=0
	_nm_old=0
	if marker_any_present "$_nm_src" "$_nm_begin" "$_nm_end"; then
		_nm_cur=1
	fi
	if marker_any_present "$_nm_src" "$_nm_lbegin" "$_nm_lend"; then
		_nm_old=1
	fi
	if [ "$_nm_cur" = "1" ] && [ "$_nm_old" = "1" ]; then
		set_error "同一配置存在新旧托管标记，未修改：$_nm_begin"
		return 1
	fi
	if [ "$_nm_old" = "1" ]; then
		awk -v lb="$_nm_lbegin" -v le="$_nm_lend" -v b="$_nm_begin" -v e="$_nm_end" '
			function trim(s) {
				sub(/^[ \t\r]+/, "", s)
				sub(/[ \t\r]+$/, "", s)
				return s
			}
			{
				line = $0
				body = line
				cr = ""
				if (sub(/\r$/, "", body)) cr = "\r"
				t = trim(body)
				if (t == lb) print b cr
				else if (t == le) print e cr
				else print line
			}
		' "$_nm_src" >"$_nm_dest"
	else
		cp "$_nm_src" "$_nm_dest" || {
			set_error "复制配置失败: $_nm_dest"
			return 1
		}
	fi
	if ! marker_validate_file "$_nm_dest" "$_nm_begin" "$_nm_end"; then
		set_error "托管区块标记异常，未修改配置: $_nm_begin"
		return 1
	fi
	return 0
}

marker_present_file() {
	_mp_file=$1
	_mp_begin=$2
	_mp_end=$3
	_mp_lbegin=$4
	_mp_lend=$5
	if ! marker_validate_file "$_mp_file" "$_mp_begin" "$_mp_end"; then
		return 1
	fi
	if marker_any_present "$_mp_file" "$_mp_begin" "$_mp_end"; then
		return 0
	fi
	if ! marker_validate_file "$_mp_file" "$_mp_lbegin" "$_mp_lend"; then
		return 1
	fi
	if marker_any_present "$_mp_file" "$_mp_lbegin" "$_mp_lend"; then
		return 0
	fi
	return 1
}

# 从规范化后的内容中移除完整托管区块（含标记行）。
remove_marker_block_file() {
	_rmb_src=$1
	_rmb_dest=$2
	_rmb_begin=$3
	_rmb_end=$4
	_rmb_lbegin=$5
	_rmb_lend=$6
	alloc_temp
	_rmb_norm=$NEW_TEMP
	normalize_markers_file "$_rmb_src" "$_rmb_norm" "$_rmb_begin" "$_rmb_end" "$_rmb_lbegin" "$_rmb_lend" || return 1
	awk -v b="$_rmb_begin" -v e="$_rmb_end" '
		function trim(s) {
			sub(/^[ \t\r]+/, "", s)
			sub(/[ \t\r]+$/, "", s)
			return s
		}
		{
			line = $0
			body = line
			sub(/\r$/, "", body)
			t = trim(body)
			if (!inside && t == b) { inside = 1; next }
			if (inside && t == e) { inside = 0; next }
			if (!inside) print line
		}
	' "$_rmb_norm" >"$_rmb_dest"
	return 0
}

# 去掉首尾空行，输出主体内容。
trim_blank_edges_file() {
	_tbe_src=$1
	_tbe_dest=$2
	awk '
		{
			lines[NR] = $0
			if ($0 ~ /[^[:space:]]/) {
				if (first == 0) first = NR
				last = NR
			}
		}
		END {
			if (first == 0) exit 0
			for (i = first; i <= last; i++) print lines[i]
		}
	' "$_tbe_src" >"$_tbe_dest"
}

# 将 body_file 原样作为托管区块主体（保留首尾空行由调用方控制）。
format_managed_block_file() {
	_fmb_begin=$1
	_fmb_body=$2
	_fmb_end=$3
	_fmb_dest=$4
	alloc_temp
	_fmb_trimmed=$NEW_TEMP
	trim_blank_edges_file "$_fmb_body" "$_fmb_trimmed"
	if [ -s "$_fmb_trimmed" ]; then
		{
			printf '%s\n\n' "$_fmb_begin"
			awk 'NR > 1 { printf "\n" } { printf "%s", $0 }' "$_fmb_trimmed"
			printf '\n\n%s\n' "$_fmb_end"
		} >"$_fmb_dest"
	else
		printf '%s\n\n%s\n' "$_fmb_begin" "$_fmb_end" >"$_fmb_dest"
	fi
}

# AppendBlock 等价：去掉 base 末尾空行后追加空行和区块。
append_block_file() {
	_ab_base=$1
	_ab_block=$2
	_ab_dest=$3
	alloc_temp
	_ab_trimmed=$NEW_TEMP
	awk '
		{
			lines[NR] = $0
			if ($0 != "") last = NR
		}
		END {
			if (last == 0) exit 0
			for (i = 1; i <= last; i++) print lines[i]
		}
	' "$_ab_base" >"$_ab_trimmed"
	if [ -s "$_ab_trimmed" ]; then
		{
			cat "$_ab_trimmed"
			printf '\n'
			cat "$_ab_block"
		} >"$_ab_dest"
	else
		cp "$_ab_block" "$_ab_dest"
	fi
}

normalize_cleaned_file() {
	_nc_src=$1
	_nc_dest=$2
	awk '
		{
			lines[NR] = $0
			if ($0 ~ /[^[:space:]]/) {
				if (first == 0) first = NR
				last = NR
			}
		}
		END {
			if (first == 0) exit 0
			sub(/^[ \t\r]+/, "", lines[first])
			sub(/[ \t\r]+$/, "", lines[last])
			if (lines[first] == "" && lines[last] == "") exit 0
			for (i = first; i <= last; i++) print lines[i]
		}
	' "$_nc_src" >"$_nc_dest"
}

file_contains_trimmed_line() {
	_fctl_file=$1
	_fctl_value=$2
	alloc_temp
	_fctl_value_file=$NEW_TEMP
	printf '%s\n' "$_fctl_value" >"$_fctl_value_file"
	awk '
		function trim(s) {
			sub(/^[ \t\r]+/, "", s)
			sub(/[ \t\r]+$/, "", s)
			return s
		}
		NR == FNR {
			target = trim($0)
			next
		}
		trim($0) == target { found = 1; exit }
		END { exit found ? 0 : 1 }
	' "$_fctl_value_file" "$_fctl_file"
}

### SSH 配置用户 ###

ensure_account() {
	if [ "$ACCOUNT_LOADED" = "1" ]; then
		return 0
	fi
	if [ "$TERMUX_MODE" = "1" ]; then
		_ea_t_home=${HOME:-}
		if [ -z "$_ea_t_home" ]; then
			_ea_t_home="${TERMUX_PREFIX%/usr}/home"
		fi
		if [ -z "$_ea_t_home" ] || [ ! -d "$_ea_t_home" ]; then
			set_error "无法获取用户 home 目录: $_ea_t_home"
			return 1
		fi
		_ea_t_name=${USER:-}
		if [ -z "$_ea_t_name" ]; then
			_ea_t_name=$(id -un 2>/dev/null) || _ea_t_name="termux"
		fi
		_ea_t_uid=$(id -u 2>/dev/null) || {
			set_error "无法获取当前用户 UID"
			return 1
		}
		_ea_t_gid=$(id -g 2>/dev/null) || {
			set_error "无法获取当前用户 GID"
			return 1
		}
		ACCOUNT_NAME=$_ea_t_name
		ACCOUNT_HOME=$_ea_t_home
		ACCOUNT_UID=$_ea_t_uid
		ACCOUNT_GID=$_ea_t_gid
		AUTH_KEYS="${ACCOUNT_HOME}/.ssh/authorized_keys"
		ACCOUNT_LOADED=1
		return 0
	fi
	_ea_name=${SUDO_USER:-${USER:-}}
	if [ -z "$_ea_name" ]; then
		_ea_name=$(id -un 2>/dev/null) || _ea_name=""
	fi
	if [ -z "$_ea_name" ]; then
		set_error "无法获取当前目标用户"
		return 1
	fi
	_ea_line=""
	if command -v getent >/dev/null 2>&1; then
		_ea_line=$(getent passwd "$_ea_name" 2>/dev/null | sed -n '1p')
	else
		_ea_line=$(awk -F: -v u="$_ea_name" '$1 == u { print; exit }' /etc/passwd 2>/dev/null)
	fi
	if [ -z "$_ea_line" ]; then
		set_error "无法获取用户 ${_ea_name} 信息"
		return 1
	fi
	_ea_parse=$(printf '%s\n' "$_ea_line" | awk -F: '
		NF >= 7 { printf "%s\034%s\034%s\034%s", $1, $3, $4, $6; exit }
	')
	if [ -z "$_ea_parse" ]; then
		set_error "用户 ${_ea_name} passwd 信息格式异常"
		return 1
	fi
	IFS="$SEP" read -r ACCOUNT_NAME ACCOUNT_UID ACCOUNT_GID ACCOUNT_HOME <<EOF
$_ea_parse
EOF
	if [ -z "$ACCOUNT_HOME" ] || [ ! -d "$ACCOUNT_HOME" ]; then
		set_error "无法获取用户 ${ACCOUNT_NAME} 的 home 目录"
		return 1
	fi
	AUTH_KEYS="${ACCOUNT_HOME}/.ssh/authorized_keys"
	ACCOUNT_LOADED=1
	return 0
}

user_in_admin_group() {
	_uag_name=$1
	_uag_out=""
	if command -v groups >/dev/null 2>&1; then
		_uag_out=$(groups "$_uag_name" 2>/dev/null) || _uag_out=""
	elif command -v id >/dev/null 2>&1; then
		_uag_out=$(id -nG "$_uag_name" 2>/dev/null) || _uag_out=""
	fi
	[ -n "$_uag_out" ] || return 1
	printf '%s\n' "$_uag_out" | grep -Eq '(^|[[:space:]])(sudo|wheel)([[:space:]]|$)'
}

### 读取 sshd -T ###

settings_load() {
	ERR_MSG=""
	resolve_sshd_bin
	if [ -z "$SSHD_BIN" ] || [ ! -x "$SSHD_BIN" ]; then
		set_error "读取当前 sshd 生效配置失败: 未找到 sshd 命令"
		return 1
	fi
	_sl_out=$("$SSHD_BIN" -T 2>&1)
	_sl_rc=$?
	if [ "$_sl_rc" -ne 0 ]; then
		_sl_detail=$(printf '%s' "$_sl_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
		if [ -n "$_sl_detail" ]; then
			set_error "读取当前 sshd 生效配置失败: ${_sl_detail}"
		else
			set_error "读取当前 sshd 生效配置失败（退出码 ${_sl_rc}）"
		fi
		return 1
	fi
	printf '%s\n' "$_sl_out" | awk -v sep="$SEP" '
		{
			line = $0
			sub(/\r$/, "", line)
			trimmed = line
			sub(/^[ \t]+/, "", trimmed)
			sub(/[ \t]+$/, "", trimmed)
			if (trimmed == "" || substr(trimmed, 1, 1) == "#") next
			if (!match(trimmed, /[ \t]+/)) next
			key = tolower(substr(trimmed, 1, RSTART - 1))
			value = substr(trimmed, RSTART + RLENGTH)
			sub(/^[ \t]+/, "", value)
			sub(/[ \t]+$/, "", value)
			if (value == "") next
			print key sep value
		}
	' >"$SETTINGS_FILE"
	if [ ! -s "$SETTINGS_FILE" ]; then
		set_error "读取当前 sshd 生效配置失败: sshd -T 未返回配置"
		return 1
	fi
	SSHD_SOURCE="${SSHD_BIN} -T"
	settings_ensure_rows
	return 0
}

settings_ensure_rows() {
	# 如果 settings 文件缺失，生成空文件以便渲染默认未知行。
	[ -f "$SETTINGS_FILE" ] || : >"$SETTINGS_FILE"
	build_rows_file "$SETTINGS_FILE" "$ROWS_FILE"
}

settings_first() {
	_sf_key=$1
	awk -v sep="$SEP" -v k="$_sf_key" '
		BEGIN { FS = sep }
		$1 == k { print $2; exit }
	' "$SETTINGS_FILE"
}

settings_joined() {
	_sj_key=$1
	awk -v sep="$SEP" -v k="$_sj_key" '
		BEGIN { FS = sep; first = 1 }
		$1 == k {
			if (!first) printf ", "
			printf "%s", $2
			first = 0
		}
		END { if (!first) printf "\n" }
	' "$SETTINGS_FILE"
}

settings_values_with_key() {
	_sv_key=$1
	awk -v sep="$SEP" -v k="$_sv_key" '
		BEGIN { FS = sep }
		$1 == k { print $2 }
	' "$SETTINGS_FILE"
}

build_rows_file() {
	_br_settings=$1
	_br_rows=$2
	awk -v sep="$SEP" '
		BEGIN { FS = sep }
		function joinval(k) {
			if (k in joined) return joined[k]
			return ""
		}
		{
			k = $1
			v = $2
			if (k == "port" || k == "authorizedkeysfile" || k == "maxauthtries" || k == "allowusers" || k == "allowgroups") {
				if (k in joined) joined[k] = joined[k] ", " v
				else joined[k] = v
			}
			if (!(k in first)) first[k] = v
		}
		function directive_name(k) {
			if (k == "pubkeyauthentication") return "PubkeyAuthentication"
			if (k == "passwordauthentication") return "PasswordAuthentication"
			if (k == "kbdinteractiveauthentication") return "KbdInteractiveAuthentication"
			if (k == "permitemptypasswords") return "PermitEmptyPasswords"
			if (k == "usepam") return "UsePAM"
			if (k == "permituserenvironment") return "PermitUserEnvironment"
			if (k == "x11forwarding") return "X11Forwarding"
			if (k == "allowtcpforwarding") return "AllowTcpForwarding"
			return k
		}
		function row(name, value, state, directive) {
			if (state == "") state = "-"
			print name sep value sep state sep directive
		}
		function yesno(k, name, yesText, noText, secureWhenYes, forceInfo, extraCheck) {
			v = (k in first) ? first[k] : ""
			display = v
			status = "未知"
			lv = tolower(v)
			if (lv == "yes") {
				display = yesText
				status = secureWhenYes ? "安全" : "风险"
			} else if (lv == "no") {
				display = noText
				status = secureWhenYes ? "风险" : "安全"
			} else if (v == "") {
				display = "未检测到"
			} else {
				status = "信息"
			}
			if (extraCheck && lv == "yes") status = extraCheck
			if (forceInfo) status = "信息"
			row(name, display, status, directive_name(k))
		}
		END {
			port = joinval("port")
			pstate = "信息"
			if (port == "") { port = "未检测到"; pstate = "未知" }
			else if (port == "22") pstate = "默认"
			row("SSH 端口", port, pstate, "Port")

			yesno("pubkeyauthentication", "密钥登录", "已开启", "已关闭", 1, 0, "")

			ak = joinval("authorizedkeysfile")
			if (ak == "") ak = "未检测到"
			row("密钥文件路径", ak, "信息", "AuthorizedKeysFile")

			yesno("passwordauthentication", "密码登录", "已开启", "已禁用", 0, 0, "")

			yesno("kbdinteractiveauthentication", "键盘交互认证", "已开启", "已禁用", 0, 0, (tolower(first["kbdinteractiveauthentication"]) == "yes" ? "需确认" : ""))

			pr = ( "permitrootlogin" in first) ? first["permitrootlogin"] : ""
			lpr = tolower(pr)
			if (lpr == "no") { prdis = "已禁止"; prstate = "安全" }
			else if (lpr == "prohibit-password" || lpr == "without-password") { prdis = "仅允许密钥登录"; prstate = "安全" }
			else if (lpr == "forced-commands-only") { prdis = "仅允许强制命令"; prstate = "安全" }
			else if (lpr == "yes") { prdis = "允许登录"; prstate = "风险" }
			else if (pr == "") { prdis = "未检测到"; prstate = "未知" }
			else { prdis = pr; prstate = "信息" }
			row("Root 登录", prdis, prstate, "PermitRootLogin")

			yesno("permitemptypasswords", "空密码登录", "已允许", "已禁止", 0, 0, "")
			yesno("usepam", "PAM 认证", "已开启", "已关闭", 1, 1, "")
			yesno("permituserenvironment", "用户环境变量", "已允许", "已禁止", 0, 0, "")
			yesno("x11forwarding", "X11 转发", "已开启", "已关闭", 0, 0, "")
			yesno("allowtcpforwarding", "TCP 转发", "已开启", "已关闭", 0, 0, "")

			mat = joinval("maxauthtries")
			if (mat == "") mat = "未检测到"
			row("最大认证尝试次数", mat, "信息", "MaxAuthTries")

			au = joinval("allowusers")
			if (au == "") au = "未限制"
			row("允许登录用户", au, "信息", "AllowUsers")

			ag = joinval("allowgroups")
			if (ag == "") ag = "未限制"
			row("允许登录用户组", ag, "信息", "AllowGroups")
		}
	' "$_br_settings" >"$_br_rows"
}

row_value_by_directive() {
	_rvd_file=$1
	_rvd_directive=$2
	awk -v sep="$SEP" -v d="$_rvd_directive" '
		BEGIN { FS = sep }
		$4 == d { print $2; exit }
	' "$_rvd_file"
}

print_status_rows() {
	_psr_file=$1
	while IFS="$SEP" read -r _psr_name _psr_value _psr_state _psr_directive; do
		[ -n "$_psr_name" ] || continue
		[ "$_psr_state" = "-" ] && _psr_state=""
		case "$_psr_value" in
			已开启|已允许)
				_psr_display=$(state_text "$_psr_value" 1)
				;;
			已关闭|已禁用|已禁止)
				_psr_display=$(state_text "$_psr_value" 0)
				;;
			*)
				_psr_display=$_psr_value
				;;
		esac
		if [ -n "$_psr_state" ]; then
			printf '%s %s：%s %s\n' "$(col "$ORANGE" "-")" "$(col "$ORANGE" "$_psr_name")" "$_psr_display" "$(status_badge "$_psr_state")"
		else
			printf '%s %s：%s\n' "$(col "$ORANGE" "-")" "$(col "$ORANGE" "$_psr_name")" "$_psr_display"
		fi
		if [ -n "$_psr_directive" ]; then
			printf '  %s%s\n' "$(col "$GRAY" "配置项：")" "$(col "$GRAY" "$_psr_directive")"
		fi
	done <"$_psr_file"
}

# 供状态页和主菜单复用的安全信息摘要；结果写入全局变量。
# 返回 0 表示读取成功；1 表示失败，ERR_MSG 保留原因。
load_ssh_status_rows() {
	ERR_MSG=""
	if settings_load; then
		STATUS_LOAD_OK=1
		return 0
	fi
	STATUS_LOAD_OK=0
	: >"$SETTINGS_FILE"
	settings_ensure_rows
	return 1
}

### SSH 公钥 ###

# 读取用于展示的公钥内容；标记异常时仍按原内容展示，与主程序一致。
keys_normalize_for_read() {
	_knr_src=$1
	_knr_dest=$2
	if [ -f "$_knr_src" ]; then
		if normalize_markers_file "$_knr_src" "$_knr_dest" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END"; then
			ERR_MSG=""
			return 0
		fi
		ERR_MSG=""
		if ! cp "$_knr_src" "$_knr_dest" 2>/dev/null; then
			set_error "读取 SSH 公钥文件失败: $_knr_src"
			return 1
		fi
	else
		: >"$_knr_dest"
	fi
	return 0
}

keys_collect_entries() {
	_kce_content=$1
	_kce_entries=$2
	alloc_temp
	_kce_prog=$NEW_TEMP
	{
		cat "$KEY_AWK_LIB"
		cat <<'AWK_EOF'
{
	line = $0
	sub(/\r$/, "", line)
	t = trim_ws(line)
	if (t == b) { managed = 1; next }
	if (t == e) { managed = 0; next }
	if (parse_key(line)) {
		print (managed ? "M" : "H") sep trim_ws(line)
	}
}
AWK_EOF
	} >"$_kce_prog"
	awk -v sep="$SEP" -v b="$KEYS_BEGIN" -v e="$KEYS_END" -f "$_kce_prog" "$_kce_content" >"$_kce_entries"
}

keys_is_configured() {
	ensure_account || return 1
	path_state "$AUTH_KEYS" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		return 1
	fi
	alloc_temp
	_kic_norm=$NEW_TEMP
	keys_normalize_for_read "$AUTH_KEYS" "$_kic_norm" || return 1
	alloc_temp
	_kic_entries=$NEW_TEMP
	keys_collect_entries "$_kic_norm" "$_kic_entries"
	[ -s "$_kic_entries" ]
}

keys_validate_pubkey() {
	_kvp_pubkey=$1
	if ! command -v ssh-keygen >/dev/null 2>&1; then
		set_error "缺少 ssh-keygen 命令，无法校验 SSH 公钥"
		return 1
	fi
	if [ -z "$_kvp_pubkey" ]; then
		set_error "SSH 公钥不能为空"
		return 1
	fi
	alloc_temp
	_kvp_tmp=$NEW_TEMP
	printf '%s\n' "$_kvp_pubkey" >"$_kvp_tmp"
	if ! ssh-keygen -l -f "$_kvp_tmp" >/dev/null 2>&1; then
		set_error "无效 SSH 公钥"
		return 1
	fi
	return 0
}

keys_parse_line_vars() {
	_kpl_line=$1
	alloc_temp
	_kpl_line_file=$NEW_TEMP
	printf '%s\n' "$_kpl_line" >"$_kpl_line_file"
	alloc_temp
	_kpl_prog=$NEW_TEMP
	{
		cat "$KEY_AWK_LIB"
		cat <<'AWK_EOF'
{
	if (parse_key($0)) {
		print PK_OPT sep PK_TYPE sep PK_BODY sep PK_COMMENT
		exit
	}
}
AWK_EOF
	} >"$_kpl_prog"
	alloc_temp
	_kpl_tmp=$NEW_TEMP
	awk -v sep="$SEP" -f "$_kpl_prog" "$_kpl_line_file" >"$_kpl_tmp"
	if [ ! -s "$_kpl_tmp" ]; then
		K_OPT=""
		K_TYPE=""
		K_BODY=""
		K_COMMENT=""
		return 1
	fi
	IFS="$SEP" read -r K_OPT K_TYPE K_BODY K_COMMENT <"$_kpl_tmp"
	return 0
}

keys_summarize_line() {
	_ksl_line=$1
	if ! keys_parse_line_vars "$_ksl_line"; then
		printf '%s' "$_ksl_line"
		return 0
	fi
	alloc_temp
	_ksl_tmp=$NEW_TEMP
	printf '%s\n' "$_ksl_line" >"$_ksl_tmp"
	_ksl_fp=""
	_ksl_out=$(ssh-keygen -l -E sha256 -f "$_ksl_tmp" 2>/dev/null) || _ksl_out=""
	if [ -n "$_ksl_out" ]; then
		_ksl_fp=$(printf '%s\n' "$_ksl_out" | awk '{ print $2; exit }')
	fi
	if [ -z "$_ksl_fp" ]; then
		_ksl_out=$(ssh-keygen -l -f "$_ksl_tmp" 2>/dev/null) || _ksl_out=""
		if [ -n "$_ksl_out" ]; then
			_ksl_fp=$(printf '%s\n' "$_ksl_out" | awk '{ print $2; exit }')
		fi
	fi
	if [ -z "$_ksl_fp" ]; then
		_ksl_fp="SHA256:未知"
	fi
	_ksl_summary="${K_TYPE} · ${_ksl_fp}"
	if [ -n "$K_OPT" ]; then
		_ksl_summary="${_ksl_summary} · 含登录选项"
	fi
	if [ -n "$K_COMMENT" ]; then
		_ksl_summary="${_ksl_summary} · ${K_COMMENT}"
	fi
	printf '%s' "$_ksl_summary"
}

keys_print_entries() {
	_kpe_entries=$1
	_kpe_index=0
	while IFS= read -r _kpe_rec; do
		[ -n "$_kpe_rec" ] || continue
		_kpe_index=$((_kpe_index + 1))
		_kpe_flag=${_kpe_rec%%"$SEP"*}
		_kpe_line=${_kpe_rec#*"$SEP"}
		if [ "$_kpe_flag" = "M" ]; then
			_kpe_source="本工具"
		else
			_kpe_source="手动"
		fi
		_kpe_summary=$(keys_summarize_line "$_kpe_line")
		menu_option "$_kpe_index" "[${_kpe_source}] ${_kpe_summary}"
	done <"$_kpe_entries"
}

keys_entry_records() {
	_ker_entries=$1
	_ker_index=$2
	awk -v n="$_ker_index" '
		NR == n { print; found = 1; exit }
		END { if (!found) exit 1 }
	' "$_ker_entries"
}

keys_ensure_authorized_keys_file() {
	if ! ensure_account; then
		return 1
	fi
	_kea_dir="${ACCOUNT_HOME}/.ssh"
	if [ -L "$_kea_dir" ]; then
		set_error "拒绝通过软链接写入配置: $_kea_dir"
		return 1
	fi
	if [ -e "$_kea_dir" ] && [ ! -d "$_kea_dir" ]; then
		set_error "SSH 配置目录不是普通目录: $_kea_dir"
		return 1
	fi
	if [ ! -d "$_kea_dir" ]; then
		if ! (umask 077; mkdir "$_kea_dir") 2>/dev/null; then
			set_error "创建 SSH 目录失败: $_kea_dir"
			return 1
		fi
	fi
	path_state "$AUTH_KEYS" || return 1
	if [ "$PATH_STATE" = "present" ]; then
		return 0
	fi
	alloc_temp
	_kea_empty=$NEW_TEMP
	: >"$_kea_empty"
	atomic_write_from_file "$AUTH_KEYS" 600 1 "$_kea_empty" || return 1
	if [ "$TERMUX_MODE" != "1" ]; then
		if ! chown "${ACCOUNT_UID}:${ACCOUNT_GID}" "$AUTH_KEYS" 2>/dev/null; then
			set_error "设置 SSH 公钥文件所有者失败: $AUTH_KEYS"
			return 1
		fi
	fi
	return 0
}

keys_secure_authorized_keys() {
	if ! ensure_account; then
		return 1
	fi
	_ksak_dir="${ACCOUNT_HOME}/.ssh"
	if [ -L "$_ksak_dir" ] || [ ! -d "$_ksak_dir" ]; then
		set_error "SSH 配置目录无效: $_ksak_dir"
		return 1
	fi
	path_state "$AUTH_KEYS" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		set_error "SSH 公钥文件不存在: $AUTH_KEYS"
		return 1
	fi
	if ! chmod 700 "$_ksak_dir" 2>/dev/null || ! chmod 600 "$AUTH_KEYS" 2>/dev/null; then
		set_error "设置 SSH 公钥文件权限失败: $AUTH_KEYS"
		return 1
	fi
	if [ "$TERMUX_MODE" != "1" ]; then
		if ! chown -R "${ACCOUNT_UID}:${ACCOUNT_GID}" "$_ksak_dir" 2>/dev/null; then
			set_error "设置 SSH 公钥文件所有者失败: $_ksak_dir"
			return 1
		fi
	fi
	return 0
}

keys_write_managed_add() {
	_kwma_path=$1
	_kwma_content=$2
	_kwma_pubkey=$3
	alloc_temp
	_kwma_norm=$NEW_TEMP
	normalize_markers_file "$_kwma_content" "$_kwma_norm" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
	alloc_temp
	_kwma_clean=$NEW_TEMP
	remove_marker_block_file "$_kwma_norm" "$_kwma_clean" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
	alloc_temp
	_kwma_body=$NEW_TEMP
	alloc_temp
	_kwma_prog=$NEW_TEMP
	{
		cat "$KEY_AWK_LIB"
		cat <<'AWK_EOF'
{
	line = $0
	sub(/\r$/, "", line)
	t = trim_ws(line)
	if (t == b) { inside = 1; next }
	if (t == e) { inside = 0; next }
	if (!inside) next
	s = trim_ws(line)
	if (s == "" || substr(s, 1, 1) == "#") next
	if (parse_key(s)) print trim_ws(s)
}
AWK_EOF
	} >"$_kwma_prog"
	awk -v b="$KEYS_BEGIN" -v e="$KEYS_END" -f "$_kwma_prog" "$_kwma_norm" >"$_kwma_body"
	printf '%s\n' "$_kwma_pubkey" >>"$_kwma_body"
	alloc_temp
	_kwma_block=$NEW_TEMP
	format_managed_block_file "$KEYS_BEGIN" "$_kwma_body" "$KEYS_END" "$_kwma_block"
	alloc_temp
	_kwma_result=$NEW_TEMP
	append_block_file "$_kwma_clean" "$_kwma_block" "$_kwma_result"
	atomic_write_from_file "$_kwma_path" 600 1 "$_kwma_result" || return 1
	return 0
}

keys_install_authorized_key() {
	_kia_pubkey=$1
	keys_ensure_authorized_keys_file || return 1
	alloc_temp
	_kia_content=$NEW_TEMP
	cp "$AUTH_KEYS" "$_kia_content" || {
		set_error "读取 SSH 公钥文件失败: $AUTH_KEYS"
		return 1
	}
	if ! file_contains_trimmed_line "$_kia_content" "$_kia_pubkey"; then
		keys_write_managed_add "$AUTH_KEYS" "$_kia_content" "$_kia_pubkey" || return 1
		log_info "已添加 SSH 公钥"
	else
		log_info "SSH 公钥已存在，跳过添加"
	fi
	keys_secure_authorized_keys || return 1
	return 0
}

keys_action_add() {
	ui_clear
	menu_title "SSH 管理" "SSH 公钥" "添加公钥"
	while :; do
		if ! prompt_line "请粘贴 SSH 公钥（回车或 0/q 结束）："; then
			return 2
		fi
		_kaa_pubkey=$REPLY_VALUE
		if [ -z "$_kaa_pubkey" ] || is_return_choice "$_kaa_pubkey"; then
			return 2
		fi
		if ! keys_validate_pubkey "$_kaa_pubkey"; then
			log_warn "$ERR_MSG"
			ERR_MSG=""
			continue
		fi
		if ! keys_install_authorized_key "$_kaa_pubkey"; then
			return 1
		fi
		printf '\n'
	done
}

keys_find_editor() {
	_kfe_editor=""
	for _kfe_candidate in vim vi nano; do
		if command -v "$_kfe_candidate" >/dev/null 2>&1; then
			_kfe_editor=$_kfe_candidate
			break
		fi
	done
	[ -n "$_kfe_editor" ]
}

keys_action_edit() {
	if ! keys_find_editor; then
		log_warn "未找到 vim、vi、nano 中的任意工具，请先安装其中一个编辑器"
		return 0
	fi
	_kae_editor=$_kfe_editor
	keys_ensure_authorized_keys_file || return 1
	log_info "正在使用 ${_kae_editor} 打开：$AUTH_KEYS"
	_kae_rc=0
	if [ "$INPUT_FD" = "3" ]; then
		"$_kae_editor" "$AUTH_KEYS" <&3 || _kae_rc=$?
	else
		"$_kae_editor" "$AUTH_KEYS" || _kae_rc=$?
	fi
	if [ "$_kae_rc" -ne 0 ]; then
		if { [ "$_kae_rc" -eq 130 ] || [ "$_kae_rc" -ge 128 ]; } && [ "$_kae_rc" -ne 255 ] && [ "$_kae_rc" -ne 127 ]; then
			log_info "已取消编辑"
			return 2
		fi
		set_error "打开 ${_kae_editor} 失败（退出码 ${_kae_rc}）"
		return 1
	fi
	keys_secure_authorized_keys || return 1
	# 警告无法识别的公钥行，但保留用户编辑后的内容。
	alloc_temp
	_kae_lines=$NEW_TEMP
	awk '
		function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
		{
			line = $0
			sub(/\r$/, "", line)
			t = trim(line)
			if (t == "" || substr(t, 1, 1) == "#") next
			print line
		}
	' "$AUTH_KEYS" >"$_kae_lines"
	while IFS= read -r _kae_line; do
		[ -n "$_kae_line" ] || continue
		if ! keys_validate_pubkey "$_kae_line"; then
			ERR_MSG=""
			_kae_warn=$(printf '%s' "$_kae_line" | awk '{ if (length($0) > 80) print substr($0, 1, 77) "..."; else print }')
			log_warn "无效 SSH 公钥：${_kae_warn}"
		fi
	done <"$_kae_lines"
	ERR_MSG=""
	return 0
}

keys_replace_line_file() {
	_krlf_content=$1
	_krlf_index=$2
	_krlf_pubkey=$3
	_krlf_dest=$4
	alloc_temp
	_krlf_newfile=$NEW_TEMP
	printf '%s\n' "$_krlf_pubkey" >"$_krlf_newfile"
	alloc_temp
	_krlf_prog=$NEW_TEMP
	{
		cat "$KEY_AWK_LIB"
		cat <<'AWK_EOF'
BEGIN {
	if ((getline newkey < newfile) < 0) newkey = ""
	close(newfile)
}
{
	if (parse_key($0)) {
		cur++
		if (cur == idx) {
			print newkey
			next
		}
	}
	print $0
}
AWK_EOF
	} >"$_krlf_prog"
	awk -v sep="$SEP" -v idx="$_krlf_index" -v newfile="$_krlf_newfile" -f "$_krlf_prog" "$_krlf_content" >"$_krlf_dest"
}

keys_replace_flow() {
	_krf_path=$1
	_krf_snapshot=$2
	_krf_index=$3
	_krf_original_line=$4
	keys_parse_line_vars "$_krf_original_line" || {
		set_error "无法解析原 SSH 公钥"
		return 1
	}
	_krf_original_options=$K_OPT
	_krf_original_summary=$(keys_summarize_line "$_krf_original_line")
	while :; do
		if ! prompt_line "请粘贴新的 SSH 公钥（回车或 0/q 返回）："; then
			return 2
		fi
		_krf_pubkey=$REPLY_VALUE
		if [ -z "$_krf_pubkey" ] || is_return_choice "$_krf_pubkey"; then
			return 2
		fi
		if ! keys_validate_pubkey "$_krf_pubkey"; then
			log_warn "$ERR_MSG"
			ERR_MSG=""
			continue
		fi
		keys_parse_line_vars "$_krf_pubkey" || {
			log_warn "无效 SSH 公钥"
			continue
		}
		_krf_new_options=$K_OPT
		_krf_kept_options=0
		if [ -n "$_krf_original_options" ] && [ -z "$_krf_new_options" ]; then
			_krf_kept_options=1
			_krf_pubkey="${_krf_original_options} ${_krf_pubkey}"
		fi
		if [ "$(printf '%s' "$_krf_pubkey" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')" = "$(printf '%s' "$_krf_original_line" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')" ]; then
			log_info "公钥未变化"
			return 0
		fi
		if file_contains_trimmed_line "$_krf_snapshot" "$_krf_pubkey"; then
			log_warn "该 SSH 公钥已存在"
			continue
		fi
		_krf_new_summary=$(keys_summarize_line "$_krf_pubkey")
		key_card_start "$_krf_index" "$_krf_original_summary" "$_krf_new_summary" "$_krf_kept_options" "$_krf_original_options" "$_krf_new_options"
		confirm_yn "确认替换选中的 SSH 公钥？(y/N，0/q 返回粘贴)："
		_krf_confirm=$?
		if [ "$_krf_confirm" -eq 2 ]; then
			continue
		fi
		if [ "$_krf_confirm" -eq 1 ]; then
			printf '已取消修改\n'
			return 2
		fi
		path_state "$_krf_path" || return 1
		if [ "$PATH_STATE" != "present" ] || ! cmp -s "$_krf_path" "$_krf_snapshot"; then
			set_error "SSH 公钥文件在选择期间已变化，请重新选择"
			return 1
		fi
		alloc_temp
		_krf_norm=$NEW_TEMP
		normalize_markers_file "$_krf_snapshot" "$_krf_norm" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
		alloc_temp
		_krf_updated=$NEW_TEMP
		keys_replace_line_file "$_krf_norm" "$_krf_index" "$_krf_pubkey" "$_krf_updated"
		atomic_write_from_file "$_krf_path" 600 1 "$_krf_updated" || return 1
		printf '\n'
		card_start "SSH 公钥修改完成" "$GREEN"
		card_row "编号" "$_krf_index"
		card_row "原公钥" "$_krf_original_summary"
		card_row "新公钥" "$(col "$LIGHT_BLUE" "$_krf_new_summary")"
		card_row "配置文件" "$_krf_path"
		card_end
		return 0
	done
}

key_card_start() {
	_kc_idx=$1
	_kc_old=$2
	_kc_new=$3
	_kc_kept=$4
	_kc_oldopt=$5
	_kc_newopt=$6
	printf '\n'
	card_start "确认替换 SSH 公钥" "$ORANGE"
	card_row "编号" "$_kc_idx"
	card_row "原公钥" "$_kc_old"
	card_row "新公钥" "$(col "$LIGHT_BLUE" "$_kc_new")"
	if [ "$_kc_kept" = "1" ]; then
		card_row "登录选项" "沿用原公钥设置"
	elif [ "$_kc_oldopt" != "$_kc_newopt" ]; then
		card_row "登录选项" "$(col "$LIGHT_BLUE" "采用新公钥附带的设置")"
	fi
	card_end
}

keys_remove_confirm() {
	_krc_snapshot=$1
	_krc_total=$2
	_krc_selection=$3
	_krc_entries=$4
	if [ "$_krc_selection" = "all" ]; then
		_krc_selected_count=$_krc_total
		_krc_single_line=""
	else
		_krc_selected_count=1
		_krc_single_rec=$(keys_entry_records "$_krc_entries" "$_krc_selection") || {
			set_error "公钥编号无效"
			return 1
		}
		_krc_single_line=${_krc_single_rec#*"$SEP"}
	fi
	if [ "$_krc_selected_count" -eq 0 ]; then
		log_info "暂无可清空的 SSH 公钥"
		return 0
	fi
	_krc_remaining=$((_krc_total - _krc_selected_count))
	printf '\n'
	if [ "$_krc_remaining" -eq 0 ]; then
		card_start "即将删除列表中的全部公钥" "$YELLOW"
	else
		card_start "确认删除 SSH 公钥" "$ORANGE"
	fi
	card_row "配置文件" "$AUTH_KEYS"
	card_row "删除数量" "${_krc_selected_count} 把"
	card_row "保留数量" "${_krc_remaining} 把"
	if [ "$_krc_selected_count" -eq 1 ] && [ -n "$_krc_single_line" ]; then
		card_row "公钥 ${_krc_selection}" "$(keys_summarize_line "$_krc_single_line")"
	fi
	if [ "$_krc_remaining" -eq 0 ]; then
		card_row "保留内容" "注释及列表之外的内容"
	fi
	card_end
	confirm_yn "确认删除？(y/N，0/q 返回)："
	_krc_confirm=$?
	if [ "$_krc_confirm" -ne 0 ]; then
		return 2
	fi
	path_state "$AUTH_KEYS" || return 1
	if [ "$PATH_STATE" != "present" ] || ! cmp -s "$AUTH_KEYS" "$_krc_snapshot"; then
		set_error "SSH 公钥文件在选择期间已变化，请重新选择"
		return 1
	fi
	alloc_temp
	_krc_norm=$NEW_TEMP
	normalize_markers_file "$_krc_snapshot" "$_krc_norm" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
	alloc_temp
	_krc_removed=$NEW_TEMP
	alloc_temp
	_krc_prog=$NEW_TEMP
	{
		cat "$KEY_AWK_LIB"
		cat <<'AWK_EOF'
{
	if (parse_key($0)) {
		cur++
		if (selection == "all" || cur == selection) next
	}
	print $0
}
AWK_EOF
	} >"$_krc_prog"
	awk -v selection="$_krc_selection" -f "$_krc_prog" "$_krc_norm" >"$_krc_removed"
	alloc_temp
	_krc_cleaned=$NEW_TEMP
	awk -v sep="$SEP" -v b="$KEYS_BEGIN" -v e="$KEYS_END" '
		function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
		{
			line = $0
			body = line
			sub(/\r$/, "", body)
			t = trim(body)
			if (t == b) { inside = 1; print line; next }
			if (t == e) { inside = 0; print line; next }
			if (inside) {
				if (t != "") has = 1
			}
			print line
		}
		END { print has ? "HAS" : "EMPTY" }
	' "$_krc_removed" >"$_krc_cleaned"
	_krc_block_state=$(tail -n 1 "$_krc_cleaned")
	_krc_content=$_krc_cleaned
	if [ "$_krc_block_state" = "EMPTY" ]; then
		# 去掉最后一行状态标记，必要时移除空托管区块。
		alloc_temp
		_krc_body=$NEW_TEMP
		sed '$d' "$_krc_cleaned" >"$_krc_body"
		alloc_temp
		_krc_nb=$NEW_TEMP
		remove_marker_block_file "$_krc_body" "$_krc_nb" "$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
		_krc_content=$_krc_nb
	else
		alloc_temp
		_krc_body=$NEW_TEMP
		sed '$d' "$_krc_cleaned" >"$_krc_body"
		_krc_content=$_krc_body
	fi
	alloc_temp
	_krc_final=$NEW_TEMP
	normalize_cleaned_file "$_krc_content" "$_krc_final"
	atomic_write_from_file "$AUTH_KEYS" 600 1 "$_krc_final" || return 1
	printf '\n'
	card_start "SSH 公钥删除完成" "$GREEN"
	card_row "配置文件" "$AUTH_KEYS"
	card_row "删除数量" "${_krc_selected_count} 把"
	card_row "保留数量" "${_krc_remaining} 把"
	card_end
	return 0
}

keys_action_clear() {
	kac_snapshot=$1
	kac_total=$2
	kac_entries=$3
	keys_remove_confirm "$kac_snapshot" "$kac_total" "all" "$kac_entries"
}

keys_detail_view() {
	kdv_entries=$1
	kdv_snapshot=$2
	kdv_index=$3
	kdv_total=$4
	kdv_rec=$(keys_entry_records "$kdv_entries" "$kdv_index") || {
		set_error "公钥编号无效"
		return 1
	}
	kdv_flag=${kdv_rec%%"$SEP"*}
	kdv_line=${kdv_rec#*"$SEP"}
	if [ "$kdv_flag" = "M" ]; then
		kdv_source="本工具"
	else
		kdv_source="手动"
	fi
	kdv_summary=$(keys_summarize_line "$kdv_line")
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "SSH 公钥" "公钥 ${kdv_index}"
		card_start "当前公钥" "$ORANGE"
		card_row "公钥" "$kdv_summary"
		card_row "来源" "$kdv_source"
		card_end
		printf '\n'
		menu_shortcut_hint "r" "替换公钥" ""
		menu_shortcut_hint "d" "删除公钥" ""
		menu_exit "0/q" "返回公钥列表"
		if ! prompt_line "请选择："; then
			return 2
		fi
		kdv_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$kdv_choice"; then
			return 2
		fi
		case "$kdv_choice" in
			r)
				ERR_MSG=""
				kdv_rc=0
				keys_replace_flow "$AUTH_KEYS" "$kdv_snapshot" "$kdv_index" "$kdv_line" || kdv_rc=$?
				if [ "$kdv_rc" -eq 0 ]; then
					return 0
				fi
				if [ "$kdv_rc" -eq 1 ]; then
					return 1
				fi
				;;
			d)
				ERR_MSG=""
				kdv_rc=0
				keys_remove_confirm "$kdv_snapshot" "$kdv_total" "$kdv_index" "$kdv_entries" || kdv_rc=$?
				if [ "$kdv_rc" -eq 0 ]; then
					return 0
				fi
				if [ "$kdv_rc" -eq 1 ]; then
					return 1
				fi
				;;
			*)
				invalid_choice
				;;
		esac
	done
}

keys_menu() {
	if ! ensure_account; then
		return 1
	fi
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "SSH 公钥"
		path_state "$AUTH_KEYS" || return 1
		alloc_temp
		km_snapshot=$NEW_TEMP
		if [ "$PATH_STATE" = "present" ]; then
			cp "$AUTH_KEYS" "$km_snapshot" || {
				set_error "读取 SSH 公钥文件失败: $AUTH_KEYS"
				return 1
			}
		else
			: >"$km_snapshot"
		fi
		alloc_temp
		km_norm=$NEW_TEMP
		keys_normalize_for_read "$AUTH_KEYS" "$km_norm" || return 1
		alloc_temp
		km_entries=$NEW_TEMP
		keys_collect_entries "$km_norm" "$km_entries"
		km_count=$(awk 'END { print NR }' "$km_entries")
		card_start "公钥配置" "$ORANGE"
		card_row "配置用户" "$ACCOUNT_NAME"
		card_row "配置文件" "$AUTH_KEYS"
		card_row "公钥数量" "${km_count} 把"
		card_end
		printf '\n'
		if [ "$km_count" -gt 0 ]; then
			keys_print_entries "$km_entries"
			printf '\n'
		fi
		printf '%s\n' "$(col "$BOLD" "快捷操作")"
		menu_shortcut_hint "a" "添加公钥" "每行粘贴一把，回车结束"
		menu_shortcut_hint "v" "编辑文件" "自动选择 vim / vi / nano"
		if [ "$km_count" -eq 0 ]; then
			menu_shortcut_hint "x" "清空公钥" "暂无公钥"
		else
			menu_shortcut_hint "x" "清空公钥" "删除列表中的全部公钥"
		fi
		menu_exit "0/q" "返回 SSH 管理"
		if ! prompt_line "请输入公钥编号或快捷键："; then
			return 2
		fi
		km_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$km_choice"; then
			return 2
		fi
		case "$km_choice" in
			a)
				run_action "SSH 公钥管理失败，已返回 SSH 公钥" keys_action_add
				;;
			v)
				run_action "SSH 公钥管理失败，已返回 SSH 公钥" keys_action_edit
				;;
			x)
				run_action "SSH 公钥管理失败，已返回 SSH 公钥" keys_action_clear "$km_snapshot" "$km_count" "$km_entries"
				;;
			*)
				case "$km_choice" in
					""|*[!0-9]*)
						invalid_choice
						;;
					*)
						if [ "$km_choice" -ge 1 ] 2>/dev/null && [ "$km_choice" -le "$km_count" ] 2>/dev/null; then
							run_action "SSH 公钥管理失败，已返回 SSH 公钥" keys_detail_view "$km_entries" "$km_snapshot" "$km_choice" "$km_count"
						else
							invalid_choice
						fi
						;;
				esac
				;;
		esac
	done
}

### SSH 安全策略 ###

sshd_is_configured() {
	_sic_path=$CUSTOM_SSHD_CONFIG
	if [ -L "$_sic_path" ] || [ ! -f "$_sic_path" ]; then
		return 1
	fi
	marker_present_file "$_sic_path" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END"
}

sshd_validate_candidate() {
	_svc_file=$1
	resolve_sshd_bin
	if [ -z "$SSHD_BIN" ] || [ ! -x "$SSHD_BIN" ]; then
		set_error "新 SSH 配置校验失败，未写入正式配置: 未找到 sshd 命令"
		return 1
	fi
	_svc_out=$("$SSHD_BIN" -t -f "$_svc_file" 2>&1)
	_svc_rc=$?
	if [ "$_svc_rc" -ne 0 ]; then
		_svc_detail=$(printf '%s' "$_svc_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
		if [ -n "$_svc_detail" ]; then
			set_error "新 SSH 配置校验失败，未写入正式配置: $_svc_detail"
		else
			set_error "新 SSH 配置校验失败，未写入正式配置（退出码 ${_svc_rc}）"
		fi
		return 1
	fi
	return 0
}

sshd_check_installed() {
	_sci_file=$1
	resolve_sshd_bin
	if [ -z "$SSHD_BIN" ] || [ ! -x "$SSHD_BIN" ]; then
		set_error "sshd 配置校验失败: 未找到 sshd 命令"
		return 1
	fi
	if [ "$_sci_file" = "." ]; then
		_sci_out=$("$SSHD_BIN" -t 2>&1)
	else
		_sci_out=$("$SSHD_BIN" -t -f "$_sci_file" 2>&1)
	fi
	_sci_rc=$?
	if [ "$_sci_rc" -ne 0 ]; then
		_sci_detail=$(printf '%s' "$_sci_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
		if [ -n "$_sci_detail" ]; then
			set_error "sshd 配置校验失败: $_sci_detail"
		else
			set_error "sshd 配置校验失败（退出码 ${_sci_rc}）"
		fi
		return 1
	fi
	return 0
}

sshd_build_config_file() {
	_sbc_port=$1
	_sbc_permit=$2
	_sbc_dest=$3
	alloc_temp
	_sbc_body=$NEW_TEMP
	printf 'Port %s\nPasswordAuthentication no\nPermitRootLogin %s\nPubkeyAuthentication yes\n' \
		"$_sbc_port" "$_sbc_permit" >"$_sbc_body"
	format_managed_block_file "$SSHD_BEGIN" "$_sbc_body" "$SSHD_END" "$_sbc_dest"
}

sshd_ensure_include() {
	INCLUDE_CHANGED=0
	_sei_cfg=$SSHD_CONFIG
	path_state "$_sei_cfg" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		set_error "读取 SSH 配置失败: $_sei_cfg 不存在"
		return 1
	fi
	alloc_temp
	_sei_norm=$NEW_TEMP
	normalize_markers_file "$_sei_cfg" "$_sei_norm" "$INCLUDE_BEGIN" "$INCLUDE_END" "$INCLUDE_LEGACY_BEGIN" "$INCLUDE_LEGACY_END" || return 1
	_sei_glob="${SSHD_CONFIG_DIR%/}/*.conf"
	if awk -v glob="$_sei_glob" '
		function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
		{
			t = trim($0)
			if (t ~ /^Include[ \t]+/) {
				rest = substr(t, RLENGTH + 1)
				sub(/^[ \t]+/, "", rest)
				if (index(rest, glob) == 1) {
					after = substr(rest, length(glob) + 1)
					if (after == "" || substr(after, 1, 1) == " " || substr(after, 1, 1) == "\t" || substr(after, 1, 1) == "#") found = 1
				}
			}
		}
		END { exit found ? 0 : 1 }
	' "$_sei_norm"; then
		if cmp -s "$_sei_cfg" "$_sei_norm"; then
			return 0
		fi
		atomic_write_from_file "$_sei_cfg" 644 0 "$_sei_norm" || return 1
		INCLUDE_CHANGED=1
		return 0
	fi
	if marker_present_file "$_sei_norm" "$INCLUDE_BEGIN" "$INCLUDE_END" "$INCLUDE_LEGACY_BEGIN" "$INCLUDE_LEGACY_END"; then
		set_error "SSH Include 托管区块内缺少预期指令，未修改"
		return 1
	fi
	alloc_temp
	_sei_base=$NEW_TEMP
	cp "$_sei_norm" "$_sei_base" || {
		set_error "读取 SSH 配置失败: $_sei_cfg"
		return 1
	}
	alloc_temp
	_sei_body=$NEW_TEMP
	printf 'Include %s\n' "$_sei_glob" >"$_sei_body"
	alloc_temp
	_sei_block=$NEW_TEMP
	format_managed_block_file "$INCLUDE_BEGIN" "$_sei_body" "$INCLUDE_END" "$_sei_block"
	alloc_temp
	_sei_result=$NEW_TEMP
	if [ "$TERMUX_MODE" = "1" ]; then
		# Termux 默认配置可能已包含 Port 等生效指令；Include 放在文件开头才能优先生效。
		{
			cat "$_sei_block"
			cat "$_sei_base"
		} >"$_sei_result"
	else
		if [ -s "$_sei_base" ] && [ -n "$(tail -c 1 "$_sei_base" 2>/dev/null)" ]; then
			printf '\n' >>"$_sei_base"
		fi
		{
			cat "$_sei_base"
			cat "$_sei_block"
		} >"$_sei_result"
	fi
	atomic_write_from_file "$_sei_cfg" 644 0 "$_sei_result" || return 1
	INCLUDE_CHANGED=1
	return 0
}

sshd_port_config_paths_file() {
	_spcp_out=$1
	: >"$_spcp_out"
	printf '%s\n' "$SSHD_CONFIG" >>"$_spcp_out"
	if [ -d "$SSHD_CONFIG_DIR" ] && [ ! -L "$SSHD_CONFIG_DIR" ]; then
		for _spcp_path in "$SSHD_CONFIG_DIR"/*.conf; do
			[ -f "$_spcp_path" ] || continue
			if [ "$_spcp_path" = "$CUSTOM_SSHD_CONFIG" ]; then
				continue
			fi
			printf '%s\n' "$_spcp_path" >>"$_spcp_out"
		done
	fi
	return 0
}

sshd_active_directives_in_paths() {
	_sadp_paths=$1
	_sadp_out=$2
	: >"$_sadp_out"
	while IFS= read -r _sadp_path; do
		[ -n "$_sadp_path" ] || continue
		if [ ! -e "$_sadp_path" ]; then
			continue
		fi
		if [ ! -f "$_sadp_path" ]; then
			set_error "读取 SSH 配置文件失败 ${_sadp_path}: 不是普通文件"
			return 1
		fi
		if ! awk -v sep="$SEP" -v p="$_sadp_path" '
			function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
			{
				line = $0
				sub(/\r$/, "", line)
				t = trim(line)
				if (t == "" || substr(t, 1, 1) == "#") next
				if (!match(t, /[ \t]+/)) next
				first = substr(t, 1, RSTART - 1)
				rest = substr(t, RSTART + RLENGTH)
				if (trim(rest) == "") next
				if (tolower(first) == "port") print p sep NR sep t
			}
		' "$_sadp_path" >>"$_sadp_out"; then
			set_error "读取 SSH 配置文件失败: $_sadp_path"
			return 1
		fi
	done <"$_sadp_paths"
	return 0
}

sshd_print_config_file() {
	_spp_path=$1
	_spp_content=$2
	printf '\n'
	print_field "当前 SSH 配置文件" "$_spp_path"
	printf '%s\n' "$(col "$GRAY" "----------------------------------------")"
	cat "$_spp_content"
	if [ -s "$_spp_content" ] && [ -n "$(tail -c 1 "$_spp_content" 2>/dev/null)" ]; then
		printf '\n'
	fi
	printf '%s\n' "$(col "$GRAY" "----------------------------------------")"
}

sshd_comment_port_files() {
	alloc_temp
	_scpf_paths=$NEW_TEMP
	sshd_port_config_paths_file "$_scpf_paths"
	while IFS= read -r _scpf_path; do
		[ -n "$_scpf_path" ] || continue
		if [ ! -e "$_scpf_path" ]; then
			continue
		fi
		if [ ! -f "$_scpf_path" ]; then
			set_error "读取 SSH 配置文件失败 $_scpf_path: 不是普通文件"
			return 1
		fi
		alloc_temp
		_scpf_updated=$NEW_TEMP
		if ! awk -v prefix="$PORT_DISABLED_PREFIX" '
			function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
			{
				line = $0
				body = line
				cr = ""
				if (sub(/\r$/, "", body)) cr = "\r"
				t = trim(body)
				active = 0
				if (t != "" && substr(t, 1, 1) != "#") {
					if (match(t, /[ \t]+/)) {
						first = substr(t, 1, RSTART - 1)
						rest = substr(t, RSTART + RLENGTH)
						if (trim(rest) != "" && tolower(first) == "port") active = 1
					}
				}
				if (active) print prefix body cr
				else print line
			}
		' "$_scpf_path" >"$_scpf_updated"; then
			set_error "读取 SSH 配置文件失败: $_scpf_path"
			return 1
		fi
		if cmp -s "$_scpf_path" "$_scpf_updated"; then
			continue
		fi
		if ! backup_snapshot "$_scpf_path" ssh; then
			return 1
		fi
		log_info "已备份 SSH 配置：$BACKUP_RESULT"
		atomic_write_from_file "$_scpf_path" 644 0 "$_scpf_updated" || return 1
		log_info "已注释 ${_scpf_path} 中的 Port 配置"
	done <"$_scpf_paths"
	return 0
}

sshd_write_config() {
	_swc_port=$1
	_swc_permit=$2
	_swc_disable=$3
	if ! mkdir -p "$SSHD_CONFIG_DIR" 2>/dev/null; then
		set_error "创建 SSH 配置目录失败: $SSHD_CONFIG_DIR"
		return 1
	fi
	alloc_temp
	_swc_content=$NEW_TEMP
	sshd_build_config_file "$_swc_port" "$_swc_permit" "$_swc_content"
	printf '\n'
	log_info "验证新 SSH 配置..."
	sshd_validate_candidate "$_swc_content" || return 1
	printf '\n'
	log_info "检查 Include 配置..."
	sshd_ensure_include || return 1
	if [ "$INCLUDE_CHANGED" = "1" ]; then
		log_info "已更新 Include 配置"
	fi
	path_state "$CUSTOM_SSHD_CONFIG" || return 1
	if [ "$PATH_STATE" = "present" ]; then
		if ! backup_snapshot "$CUSTOM_SSHD_CONFIG" ssh; then
			return 1
		fi
		log_info "已备份原 SSH 自定义配置：$BACKUP_RESULT"
	fi
	printf '\n'
	log_info "写入自定义 SSH 配置..."
	atomic_write_from_file "$CUSTOM_SSHD_CONFIG" 644 1 "$_swc_content" || return 1
	sshd_print_config_file "$CUSTOM_SSHD_CONFIG" "$_swc_content"
	if [ "$_swc_disable" = "1" ]; then
		sshd_comment_port_files || return 1
	fi
	printf '\n'
	log_info "验证当前 sshd 配置..."
	sshd_check_installed "." || return 1
	return 0
}

sshd_reload_termux() {
	printf '\n'
	log_info "准备重新加载 SSH 服务..."
	if command -v sv >/dev/null 2>&1 && [ -d "${TERMUX_PREFIX}/var/service/sshd" ]; then
		if sv reload "${TERMUX_PREFIX}/var/service/sshd" >/dev/null 2>&1; then
			log_info "SSH 服务已 reload：sshd（termux-services）"
			return 0
		fi
		log_warn "reload sshd（termux-services）失败，尝试 restart"
		if sv restart "${TERMUX_PREFIX}/var/service/sshd" >/dev/null 2>&1; then
			log_info "SSH 服务已 restart：sshd（termux-services）"
			return 0
		fi
		set_error "重启 sshd（termux-services）失败"
		return 1
	fi
	_srt_pidfiles="${TERMUX_PREFIX}/var/run/sshd.pid"
	if [ -n "${HOME:-}" ]; then
		_srt_pidfiles="${_srt_pidfiles}
${HOME}/.ssh/sshd.pid"
	fi
	_old_ifs=$IFS
	IFS='
'
	for _srt_pidfile in $_srt_pidfiles; do
		IFS=$_old_ifs
		if [ -f "$_srt_pidfile" ]; then
			_srt_pid=$(sed -n '1p' "$_srt_pidfile" 2>/dev/null | tr -cd '0-9')
			case "$_srt_pid" in
				""|*[!0-9]*) ;;
				*)
					if [ -d "/proc/${_srt_pid}" ] && [ -r "/proc/${_srt_pid}/comm" ]; then
						_srt_comm=$(sed -n '1p' "/proc/${_srt_pid}/comm" 2>/dev/null)
						case "$_srt_comm" in
							sshd*)
								if kill -HUP "$_srt_pid" 2>/dev/null; then
									log_info "SSH 服务已 reload：sshd（Termux）"
									return 0
								fi
								;;
						esac
					fi
					;;
			esac
		fi
		IFS='
'
	done
	IFS=$_old_ifs
	_srt_pid=""
	if command -v pgrep >/dev/null 2>&1; then
		_srt_pid=$(pgrep -o -x sshd 2>/dev/null || : )
		if [ -z "$_srt_pid" ]; then
			_srt_pid=$(pgrep -x sshd 2>/dev/null | sed -n '1p' || : )
		fi
	fi
	case "$_srt_pid" in
		""|*[!0-9]*) ;;
		*)
			if kill -HUP "$_srt_pid" 2>/dev/null; then
				log_info "SSH 服务已 reload：sshd（Termux）"
				return 0
			fi
			;;
	esac
	if command -v pkill >/dev/null 2>&1; then
		if pkill -HUP -o -x sshd >/dev/null 2>&1; then
			log_info "SSH 服务已 reload：sshd（Termux）"
			return 0
		fi
	fi
	for _srt_proc in /proc/[0-9]*/comm; do
		[ -r "$_srt_proc" ] || continue
		IFS= read -r _srt_comm <"$_srt_proc" 2>/dev/null || continue
		[ "$_srt_comm" = "sshd" ] || continue
		_srt_pid=${_srt_proc#/proc/}
		_srt_pid=${_srt_pid%/comm}
		_srt_ppid=$(awk '/^PPid:/ { print $2; exit }' "/proc/${_srt_pid}/status" 2>/dev/null || : )
		if [ "$_srt_ppid" = "1" ]; then
			if kill -HUP "$_srt_pid" 2>/dev/null; then
				log_info "SSH 服务已 reload：sshd（Termux）"
				return 0
			fi
		fi
	done
	set_error "未找到运行中的 SSH 服务；请先启动 sshd（Termux 可执行 sshd 或使用 termux-services）"
	return 1
}

sshd_reload_service() {
	if [ "$TERMUX_MODE" = "1" ]; then
		sshd_reload_termux
		return $?
	fi
	printf '\n'
	log_info "准备重新加载 SSH 服务..."
	if command -v systemctl >/dev/null 2>&1; then
		if systemctl list-unit-files ssh.service 2>/dev/null | grep -q 'ssh\.service'; then
			if systemctl reload ssh 2>/dev/null; then
				log_info "SSH 服务已 reload：ssh.service"
				return 0
			fi
			log_warn "reload ssh.service 失败，尝试 restart"
			if systemctl restart ssh 2>/dev/null; then
				log_info "SSH 服务已 restart：ssh.service"
				return 0
			fi
			set_error "重启 ssh.service 失败"
			return 1
		fi
		if systemctl list-unit-files sshd.service 2>/dev/null | grep -q 'sshd\.service'; then
			if systemctl reload sshd 2>/dev/null; then
				log_info "SSH 服务已 reload：sshd.service"
				return 0
			fi
			log_warn "reload sshd.service 失败，尝试 restart"
			if systemctl restart sshd 2>/dev/null; then
				log_info "SSH 服务已 restart：sshd.service"
				return 0
			fi
			set_error "重启 sshd.service 失败"
			return 1
		fi
	fi
	if command -v rc-service >/dev/null 2>&1; then
		for _srs_unit in sshd ssh; do
			if [ -x "/etc/init.d/${_srs_unit}" ] || rc-service "$_srs_unit" status >/dev/null 2>&1; then
				if rc-service "$_srs_unit" reload >/dev/null 2>&1; then
					log_info "SSH 服务已 reload：${_srs_unit}（OpenRC）"
					return 0
				fi
				if rc-service "$_srs_unit" restart >/dev/null 2>&1; then
					log_info "SSH 服务已 restart：${_srs_unit}（OpenRC）"
					return 0
				fi
				set_error "重启 SSH 服务失败：${_srs_unit}（OpenRC）"
				return 1
			fi
		done
	fi
	if command -v service >/dev/null 2>&1; then
		for _srs_unit in ssh sshd; do
			if [ -x "/etc/init.d/${_srs_unit}" ]; then
				if service "$_srs_unit" reload >/dev/null 2>&1; then
					log_info "SSH 服务已 reload：${_srs_unit}"
					return 0
				fi
				if service "$_srs_unit" restart >/dev/null 2>&1; then
					log_info "SSH 服务已 restart：${_srs_unit}"
					return 0
				fi
				set_error "重启 SSH 服务失败：${_srs_unit}"
				return 1
			fi
		done
	fi
	for _srs_unit in sshd ssh; do
		if [ -x "/etc/init.d/${_srs_unit}" ]; then
			if "/etc/init.d/${_srs_unit}" reload >/dev/null 2>&1; then
				log_info "SSH 服务已 reload：${_srs_unit}"
				return 0
			fi
			if "/etc/init.d/${_srs_unit}" restart >/dev/null 2>&1; then
				log_info "SSH 服务已 restart：${_srs_unit}"
				return 0
			fi
			set_error "重启 SSH 服务失败：${_srs_unit}"
			return 1
		fi
	done
	set_error "未找到 SSH 服务"
	return 1
}

validate_port_number() {
	_vpn_raw=$1
	case "$_vpn_raw" in
		"")
			set_error "端口无效：请输入数字"
			return 1
			;;
		*[!0-9]*)
			set_error "端口无效：只能输入 0-9 的十进制数字"
			return 1
			;;
	esac
	if ! VALID_PORT=$(awk -v v="$_vpn_raw" 'BEGIN { if (v + 0 >= 1 && v + 0 <= 65535) printf "%d", v + 0; else exit 1 }'); then
		set_error "端口无效：数字范围必须是 1-65535"
		return 1
	fi
	return 0
}

port_in_use() {
	_piu_port=$1
	if command -v ss >/dev/null 2>&1; then
		if ss -Htanl 2>/dev/null | awk '{ print $4 }' | grep -Eq "(^|:)${_piu_port}$"; then
			return 0
		fi
		return 1
	fi
	if command -v netstat >/dev/null 2>&1; then
		if netstat -tanl 2>/dev/null | awk '{ print $4 }' | grep -Eq "(^|:)${_piu_port}$"; then
			return 0
		fi
		return 1
	fi
	if [ "${PORT_USAGE_WARNED:-0}" != "1" ]; then
		log_warn "未找到 ss/netstat，无法检测端口占用"
		PORT_USAGE_WARNED=1
	fi
	return 1
}

random_free_port() {
	_rfp_try=0
	while [ "$_rfp_try" -lt 1000 ]; do
		_rfp_try=$((_rfp_try + 1))
		_rfp_port=$(awk -v pid="$$" -v now="$(date +%s)" -v n="$_rfp_try" 'BEGIN { srand(pid + now + n); print int(rand() * (50000 - 20000 + 1)) + 20000 }')
		if ! port_in_use "$_rfp_port"; then
			RANDOM_PORT=$_rfp_port
			return 0
		fi
	done
	set_error "无法生成可用随机端口"
	return 1
}

sshd_collect_activated_ports() {
	_scap_new=$1
	alloc_temp
	_scap_raw=$NEW_TEMP
	printf '%s\n' "$_scap_new" >"$_scap_raw"
	# port 指令
	alloc_temp
	_scap_values=$NEW_TEMP
	settings_values_with_key port >"$_scap_values"
	while IFS= read -r _scap_v; do
		[ -n "$_scap_v" ] || continue
		if ! normalize_port_number "$_scap_v"; then
			set_error "SSH 配置端口无效 \"${_scap_v}\"，未重载 SSH"
			return 1
		fi
		printf '%s\n' "$VALID_PORT" >>"$_scap_raw"
	done <"$_scap_values"
	# listenaddress 中显式端口
	settings_values_with_key listenaddress >"$_scap_values"
	while IFS= read -r _scap_addr; do
		[ -n "$_scap_addr" ] || continue
		_scap_portpart=""
		case "$_scap_addr" in
			\[*\]:*)
				_scap_portpart=${_scap_addr##*:}
				;;
			*:*)
				case "${_scap_addr%:*}" in
					*:*)
						set_error "无法解析 SSH 监听地址 \"${_scap_addr}\"，未重载 SSH: too many colons in address"
						return 1
						;;
				esac
				_scap_portpart=${_scap_addr##*:}
				;;
			*)
				set_error "无法解析 SSH 监听地址 \"${_scap_addr}\"，未重载 SSH: missing port in address"
				return 1
				;;
		esac
		if ! normalize_port_number "$_scap_portpart"; then
			set_error "SSH 配置端口无效 \"${_scap_portpart}\"，未重载 SSH"
			return 1
		fi
		printf '%s\n' "$VALID_PORT" >>"$_scap_raw"
	done <"$_scap_values"
	alloc_temp
	_scap_sorted=$NEW_TEMP
	sort -n -u "$_scap_raw" >"$_scap_sorted" || {
		set_error "整理 SSH 端口失败"
		return 1
	}
	ACTIVATED_PORTS_COUNT=$(awk 'END { print NR }' "$_scap_sorted")
	if [ "$ACTIVATED_PORTS_COUNT" -le 0 ]; then
		set_error "SSH 配置未返回有效端口，未重载 SSH"
		return 1
	fi
	ACTIVATED_PORTS_TEXT=$(awk 'BEGIN { first = 1 } { if (!first) printf " "; printf "%s", $0; first = 0 }' "$_scap_sorted")
	return 0
}

normalize_port_number() {
	_npn_raw=$1
	case "$_npn_raw" in
		""|*[!0-9]*) return 1 ;;
	esac
	VALID_PORT=$(awk -v v="$_npn_raw" 'BEGIN { if (v + 0 >= 1 && v + 0 <= 65535) printf "%d", v + 0; else exit 1 }') || return 1
	return 0
}

sshd_activate() {
	_sa_port=$1
	if ! settings_load; then
		_sa_err=$ERR_MSG
		set_error "SSH 配置已写入，但读取端口失败，未重载 SSH: $_sa_err"
		return 1
	fi
	sshd_collect_activated_ports "$_sa_port" || return 1
	if [ "$ACTIVATED_PORTS_COUNT" -gt 1 ]; then
		_sa_labels=$(printf '%s' "$ACTIVATED_PORTS_TEXT" | sed 's/ /、/g')
		log_warn "SSH 配置涉及多个端口：${_sa_labels}。通常建议仅保留一个 SSH 监听端口，请检查旧 Port 和带端口的 ListenAddress 配置。"
	fi
	if ! firewall_ensure_ssh_ports "$ACTIVATED_PORTS_TEXT"; then
		return 1
	fi
	if ! sshd_reload_service; then
		return 1
	fi
	return 0
}

ssh_security_confirm_overwrite() {
	_sco_path=$1
	path_state "$_sco_path" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		return 0
	fi
	alloc_temp
	_sco_norm=$NEW_TEMP
	normalize_markers_file "$_sco_path" "$_sco_norm" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END" || return 1
	if ! grep -q '[^[:space:]]' "$_sco_norm"; then
		return 0
	fi
	alloc_temp
	_sco_display=$NEW_TEMP
	cp "$_sco_path" "$_sco_display" || {
		set_error "读取 SSH 配置文件失败: $_sco_path"
		return 1
	}
	sshd_print_config_file "$_sco_path" "$_sco_display"
	if marker_present_file "$_sco_norm" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END"; then
		confirm_yn "检测到该 SSH 配置文件由脚本创建，是否覆盖并重新生成？(y/N)："
		_sco_rc=$?
	else
		confirm_yn "检测到该 SSH 配置文件不是本工具生成，继续会备份并覆盖，是否继续？(y/N)："
		_sco_rc=$?
	fi
	if [ "$_sco_rc" -eq 0 ]; then
		return 0
	fi
	if [ "$_sco_rc" -eq 2 ]; then
		return 2
	fi
	return 3
}

ssh_security_confirm_ports() {
	_sscp_port=$1
	alloc_temp
	_sscp_paths=$NEW_TEMP
	alloc_temp
	_sscp_directives=$NEW_TEMP
	sshd_port_config_paths_file "$_sscp_paths"
	sshd_active_directives_in_paths "$_sscp_paths" "$_sscp_directives" || return 1
	_sscp_count=$(awk 'END { print NR }' "$_sscp_directives")
	if [ "$_sscp_count" -eq 0 ]; then
		DISABLE_OLD_PORTS=0
		return 0
	fi
	printf '\n%s\n' "$(col "$BOLD$ORANGE" "检测到已有 Port 配置：")"
	while IFS="$SEP" read -r _sscp_dpath _sscp_dline _sscp_dtext; do
		[ -n "$_sscp_dpath" ] || continue
		printf -- "- %s 第 %s 行：%s\n" "$_sscp_dpath" "$_sscp_dline" "$_sscp_dtext"
	done <"$_sscp_directives"
	printf '新端口将写入 %s：Port %s\n' "$CUSTOM_SSHD_CONFIG" "$_sscp_port"
	log_info "通常建议只使用一个 SSH 端口，直接回车将注释旧 Port 配置，保留新端口。"
	confirm_default_yes "是否注释这些 Port 配置，关闭旧端口？[Y/n，推荐 Y]："
	_sscp_rc=$?
	if [ "$_sscp_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_sscp_rc" -eq 0 ]; then
		DISABLE_OLD_PORTS=1
		return 0
	fi
	DISABLE_OLD_PORTS=0
	log_warn "已选择保留旧 Port 配置，SSH 可能同时监听多个端口；通常建议关闭不再使用的旧端口。"
	return 0
}

sshd_configure_flow() {
	if ! ensure_account; then
		return 1
	fi
	path_state "$CUSTOM_SSHD_CONFIG" || return 1
	_ccf_existing_state=$PATH_STATE
	_ccf_has_existing=0
	if [ "$_ccf_existing_state" = "present" ] && grep -q '[^[:space:]]' "$CUSTOM_SSHD_CONFIG" 2>/dev/null; then
		_ccf_has_existing=1
	fi
	_ccf_needs_admin=0
	if [ "$TERMUX_MODE" != "1" ] && [ "$ACCOUNT_NAME" != "root" ] && ! user_in_admin_group "$ACCOUNT_NAME"; then
		_ccf_needs_admin=1
	fi
	_ccf_need_keys=0
	if ! keys_is_configured 2>/dev/null; then
		_ccf_need_keys=1
	fi
	ERR_MSG=""
	alloc_temp
	_ccf_paths=$NEW_TEMP
	alloc_temp
	_ccf_directives=$NEW_TEMP
	sshd_port_config_paths_file "$_ccf_paths"
	sshd_active_directives_in_paths "$_ccf_paths" "$_ccf_directives" || return 1
	_ccf_initial_directives=$(awk 'END { print NR }' "$_ccf_directives")
	_ccf_history=""
	_ccf_step=1
	_ccf_port=""
	_ccf_disable=0
	while [ "$_ccf_step" -le 5 ]; do
		case "$_ccf_step" in
			1)
				if [ "$_ccf_needs_admin" != "1" ]; then
					_ccf_step=$((_ccf_step + 1))
					continue
				fi
				log_warn "用户 ${ACCOUNT_NAME} 不在 sudo/wheel 用户组中"
				confirm_yn "继续配置可能导致无法提权，是否强行继续？(y/N)："
				_ccf_rc=$?
				if [ "$_ccf_rc" -eq 1 ] || [ "$_ccf_rc" -eq 2 ]; then
					return 2
				fi
				;;
			2)
				if [ "$_ccf_need_keys" != "1" ]; then
					_ccf_step=$((_ccf_step + 1))
					continue
				fi
				log_warn "未检测到当前用户 SSH 公钥：${AUTH_KEYS}"
				confirm_yn "继续禁用密码登录可能导致无法 SSH 登录，是否强行继续？(y/N)："
				_ccf_rc=$?
				if [ "$_ccf_rc" -eq 2 ]; then
					# 返回上一步
					if [ -z "$_ccf_history" ]; then
						return 2
					fi
					_ccf_step=${_ccf_history##* }
					_ccf_history=${_ccf_history% *}
					[ "$_ccf_history" = "$_ccf_step" ] && _ccf_history=""
					continue
				fi
				if [ "$_ccf_rc" -eq 1 ]; then
					printf '已取消 SSH 服务安全配置写入\n'
					return 2
				fi
				;;
			3)
				if [ "$_ccf_has_existing" != "1" ]; then
					_ccf_step=$((_ccf_step + 1))
					continue
				fi
				ssh_security_confirm_overwrite "$CUSTOM_SSHD_CONFIG"
				_ccf_rc=$?
				if [ "$_ccf_rc" -eq 1 ]; then
					return 1
				fi
				if [ "$_ccf_rc" -eq 2 ]; then
					if [ -z "$_ccf_history" ]; then
						return 2
					fi
					_ccf_step=${_ccf_history##* }
					_ccf_history=${_ccf_history% *}
					[ "$_ccf_history" = "$_ccf_step" ] && _ccf_history=""
					continue
				fi
				if [ "$_ccf_rc" -eq 3 ]; then
					return 2
				fi
				;;
			4)
				if ! prompt_line "请输入一个 SSH 端口（直接回车随机生成，q 返回上一步）："; then
					return 2
				fi
				_ccf_raw=$REPLY_VALUE
				if [ "$_ccf_raw" != "0" ] && is_return_choice "$_ccf_raw"; then
					if [ -z "$_ccf_history" ]; then
						return 2
					fi
					_ccf_step=${_ccf_history##* }
					_ccf_history=${_ccf_history% *}
					[ "$_ccf_history" = "$_ccf_step" ] && _ccf_history=""
					continue
				fi
				if [ -z "$_ccf_raw" ]; then
					log_info "生成随机 SSH 端口..."
					random_free_port || return 1
					_ccf_port=$RANDOM_PORT
				else
					validate_port_number "$_ccf_raw" || return 1
					if port_in_use "$VALID_PORT"; then
						set_error "端口 ${VALID_PORT} 已被占用"
						return 1
					fi
					_ccf_port=$VALID_PORT
				fi
				;;
			5)
				if [ "$_ccf_initial_directives" -eq 0 ]; then
					_ccf_disable=0
					_ccf_step=$((_ccf_step + 1))
					continue
				fi
				ssh_security_confirm_ports "$_ccf_port"
				_ccf_rc=$?
				if [ "$_ccf_rc" -eq 1 ]; then
					return 1
				fi
				if [ "$_ccf_rc" -eq 2 ]; then
					if [ -z "$_ccf_history" ]; then
						return 2
					fi
					_ccf_step=${_ccf_history##* }
					_ccf_history=${_ccf_history% *}
					[ "$_ccf_history" = "$_ccf_step" ] && _ccf_history=""
					continue
				fi
				_ccf_disable=$DISABLE_OLD_PORTS
				;;
		esac
		_ccf_history="${_ccf_history:+${_ccf_history} }${_ccf_step}"
		_ccf_step=$((_ccf_step + 1))
	done

	if ! settings_load; then
		_ccf_err=$ERR_MSG
		set_error "无法读取当前 Root SSH 登录策略，未写入配置: $_ccf_err"
		return 1
	fi
	_ccf_pr=$(settings_first permitrootlogin)
	case "$(lower_text "$_ccf_pr")" in
		no|prohibit-password|without-password|forced-commands-only)
			_ccf_permit=$_ccf_pr
			;;
		*)
			_ccf_permit=prohibit-password
			;;
	esac
	log_info "Root SSH 登录策略不随配置用户切换；如需修改，请进入 SSH 管理 → Root SSH 登录策略"
	if ! sshd_write_config "$_ccf_port" "$_ccf_permit" "$_ccf_disable"; then
		return 1
	fi
	if ! sshd_activate "$_ccf_port"; then
		return 1
	fi
	_ccf_eff_port=$(settings_first port)
	if [ -z "$_ccf_eff_port" ]; then
		_ccf_eff_port=$_ccf_port
	fi
	_ccf_eff_ports=$(settings_joined port)
	if [ -z "$_ccf_eff_ports" ]; then
		_ccf_eff_ports=$_ccf_eff_port
	fi
	printf '\n'
	card_start "SSH 服务安全配置完成" "$GREEN"
	card_row "用户" "$ACCOUNT_NAME"
	card_row "生效配置" "$SSHD_SOURCE"
	card_row "SSH 端口" "$_ccf_eff_ports"
	card_row "SSH 登录" "ssh -p ${_ccf_eff_port} ${ACCOUNT_NAME}@服务器IP"
	card_end
	printf '\n%s\n' "$(col "$BOLD$ORANGE" "本次写入 SSH 配置：")"
	alloc_temp
	_ccf_written=$NEW_TEMP
	sshd_build_config_file "$_ccf_port" "$_ccf_permit" "$_ccf_written"
	sshd_print_config_file "$CUSTOM_SSHD_CONFIG" "$_ccf_written"
	if [ "$_ccf_disable" = "1" ]; then
		printf '旧端口处理：已按确认注释旧 Port 配置\n'
	else
		printf '旧端口处理：未注释旧 Port 配置\n'
	fi
	printf '\n%s%s\n' "$(col "$ORANGE" "生效配置来源：")" "$SSHD_SOURCE"
	printf '\n%s\n' "$(col "$BOLD$ORANGE" "生效 SSH 安全配置：")"
	settings_ensure_rows
	print_status_rows "$ROWS_FILE"
	printf '\n'
	log_warn "请先新开一个终端测试 SSH 登录成功后，再关闭当前会话。"
	return 0
}

print_security_summary_card() {
	load_ssh_status_rows
	_psc_failed=$STATUS_LOAD_OK
	_psc_err=$ERR_MSG
	card_start "当前 SSH 策略" "$ORANGE"
	for _psc_dir in Port PubkeyAuthentication PasswordAuthentication PermitRootLogin; do
		_psc_label=""
		case "$_psc_dir" in
			Port) _psc_label="SSH 端口" ;;
			PubkeyAuthentication) _psc_label="密钥登录" ;;
			PasswordAuthentication) _psc_label="密码登录" ;;
			PermitRootLogin) _psc_label="Root 登录" ;;
		esac
		_psc_value=$(row_value_by_directive "$ROWS_FILE" "$_psc_dir")
		if [ "$_psc_value" = "已开启" ]; then
			_psc_value=$(col "$ORANGE" "$_psc_value")
		fi
		card_row "$_psc_label" "$_psc_value"
	done
	if [ "$_psc_failed" = "0" ]; then
		card_row "配置读取" "$(col "$RED" "失败")"
		card_detail "$_psc_err"
	fi
	card_end
}

security_menu() {
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "SSH 安全策略"
		print_security_summary_card
		printf '\n'
		menu_option_hint "1" "配置安全策略" "设置 SSH 端口和认证策略"
		menu_exit "0/q" "返回 SSH 管理"
		if ! prompt_line "请选择："; then
			return 2
		fi
		_sm_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$_sm_choice"; then
			return 2
		fi
		case "$_sm_choice" in
			1)
				ui_clear
				menu_title "SSH 管理" "SSH 安全策略" "配置安全策略"
				run_action "配置失败，已返回 SSH 安全策略" sshd_configure_flow
				;;
			*)
				invalid_choice
				;;
		esac
	done
}

### Root SSH 登录策略 ###

rootlogin_current() {
	if ! sshd_is_configured; then
		set_error "请先完成 SSH 安全策略配置，再单独调整 Root SSH 登录策略"
		return 1
	fi
	if ! settings_load; then
		return 1
	fi
	ROOTLOGIN_VALUE=$(row_value_by_directive "$ROWS_FILE" "PermitRootLogin")
	return 0
}

rootlogin_replace_file() {
	_rrf_src=$1
	_rrf_dest=$2
	_rrf_value=$3
	awk -v b="$SSHD_BEGIN" -v e="$SSHD_END" -v val="$_rrf_value" '
		function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
		BEGIN { inside = 0; replaced = 0; bad = 0 }
		{
			line = $0
			body = line
			sub(/\r$/, "", body)
			t = trim(body)
			if (t == b) { inside = 1; print line; next }
			if (t == e) { inside = 0; print line; next }
			if (!inside) { print line; next }
			if (t == "") { print line; next }
			n = split(t, fields, /[ \t]+/)
			if (tolower(fields[1]) == "match") { bad = 3; exit }
			if (tolower(fields[1]) == "permitrootlogin") {
				if (!replaced) {
					print "PermitRootLogin " val
					replaced = 1
				}
				next
			}
			print line
		}
		END {
			if (bad == 3) exit 3
			if (!replaced) exit 4
			exit 0
		}
	' "$_rrf_src" >"$_rrf_dest"
	_rrf_rc=$?
	if [ "$_rrf_rc" -eq 3 ]; then
		set_error "SSH 托管区块含 Match 配置，请先重新配置 SSH 安全策略"
		return 1
	fi
	if [ "$_rrf_rc" -eq 4 ]; then
		set_error "SSH 托管区块缺少 PermitRootLogin，请先重新配置 SSH 安全策略"
		return 1
	fi
	if [ "$_rrf_rc" -ne 0 ]; then
		set_error "替换 Root SSH 登录策略失败"
		return 1
	fi
	return 0
}

rootlogin_restore_config() {
	_rrr_path=$1
	_rrr_original=$2
	_rrr_mode=${3:-600}
	if atomic_write_from_file "$_rrr_path" "$_rrr_mode" 1 "$_rrr_original"; then
		return 0
	fi
	RESTORE_FAIL_MSG=$ERR_MSG
	return 1
}

rootlogin_update_policy() {
	_rup_value=$1
	case "$_rup_value" in
		no|prohibit-password) ;;
		*)
			set_error "不支持的 Root SSH 登录策略: $_rup_value"
			return 1
			;;
	esac
	_rup_path=$CUSTOM_SSHD_CONFIG
	path_state "$_rup_path" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		set_error "打开 SSH 配置文件失败: $_rup_path 不存在"
		return 1
	fi
	alloc_temp
	_rup_original=$NEW_TEMP
	cp "$_rup_path" "$_rup_original" || {
		set_error "读取 SSH 配置文件失败: $_rup_path"
		return 1
	}
	alloc_temp
	_rup_norm=$NEW_TEMP
	normalize_markers_file "$_rup_original" "$_rup_norm" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END" || return 1
	if ! marker_present_file "$_rup_norm" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END"; then
		set_error "SSH 托管区块缺失或重复，请先重新配置 SSH 安全策略"
		return 1
	fi
	alloc_temp
	_rup_candidate=$NEW_TEMP
	rootlogin_replace_file "$_rup_norm" "$_rup_candidate" "$_rup_value" || return 1
	sshd_validate_candidate "$_rup_candidate" || return 1
	_rup_mode=$(stat -c '%a' "$_rup_path" 2>/dev/null) || {
		set_error "读取 SSH 配置权限失败: $_rup_path"
		return 1
	}
	if ! backup_snapshot "$_rup_path" ssh; then
		return 1
	fi
	_rup_backup=$BACKUP_RESULT
	log_info "已备份 SSH 配置：${_rup_backup}"
	atomic_write_from_file "$_rup_path" 600 0 "$_rup_candidate" || return 1

	# 写入后任何失败都尝试恢复原配置。
	if ! sshd_check_installed "."; then
		_rup_cause=$ERR_MSG
		if rootlogin_restore_config "$_rup_path" "$_rup_original" "$_rup_mode"; then
			set_error "${_rup_cause}；已恢复原配置"
		else
			set_error "${_rup_cause}；恢复原配置失败: ${RESTORE_FAIL_MSG}；备份: ${_rup_backup}"
		fi
		return 1
	fi
	if ! settings_load; then
		_rup_cause=$ERR_MSG
		if rootlogin_restore_config "$_rup_path" "$_rup_original" "$_rup_mode"; then
			set_error "${_rup_cause}；已恢复原配置"
		else
			set_error "${_rup_cause}；恢复原配置失败: ${RESTORE_FAIL_MSG}；备份: ${_rup_backup}"
		fi
		return 1
	fi
	_rup_effective=$(settings_first permitrootlogin)
	if [ "$_rup_effective" = "without-password" ]; then
		_rup_effective=prohibit-password
	fi
	if [ "$_rup_effective" != "$_rup_value" ]; then
		_rup_cause="其他 SSH 配置覆盖了 Root 登录策略（读取到 ${_rup_effective}），未重载 SSH"
		if rootlogin_restore_config "$_rup_path" "$_rup_original" "$_rup_mode"; then
			set_error "${_rup_cause}；已恢复原配置"
		else
			set_error "${_rup_cause}；恢复原配置失败: ${RESTORE_FAIL_MSG}；备份: ${_rup_backup}"
		fi
		return 1
	fi
	if ! sshd_reload_service; then
		_rup_cause=$ERR_MSG
		if rootlogin_restore_config "$_rup_path" "$_rup_original" "$_rup_mode"; then
			if ! sshd_reload_service; then
				set_error "${_rup_cause}；原配置文件已恢复，但重新加载失败: $ERR_MSG"
				return 1
			fi
			set_error "${_rup_cause}；已恢复原配置"
			return 1
		fi
		set_error "${_rup_cause}；恢复原配置失败: ${RESTORE_FAIL_MSG}；备份: ${_rup_backup}"
		return 1
	fi
	return 0
}

rootlogin_do_apply() {
	_rda_policy=$1
	if [ "$_rda_policy" = "no" ]; then
		log_warn "禁用后 root 将无法通过 SSH 新建连接，即使已配置公钥。工具无法验证普通用户是否已实际登录成功。"
		confirm_yn "是否已在另一个终端使用普通用户公钥登录成功、确认 sudo 可用，并确认禁用 root SSH 登录？(y/N，0/q 返回)："
		_rda_rc=$?
	else
		log_warn "root 需有可用公钥才能登录。系统将使用已有的 root 公钥。"
		confirm_yn "确认仅允许 root 公钥登录？(y/N，0/q 返回)："
		_rda_rc=$?
	fi
	if [ "$_rda_rc" -ne 0 ]; then
		return 2
	fi
	rootlogin_update_policy "$_rda_policy" || return 1
	log_info "Root SSH 登录策略已更新。请保留当前会话，新开终端测试登录。"
	return 0
}

rootlogin_menu() {
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "Root SSH 登录策略"
		ERR_MSG=""
		_rlm_ok=1
		if ! rootlogin_current; then
			_rlm_ok=0
			_rlm_err=$ERR_MSG
		fi
		if [ "$_rlm_ok" = "0" ]; then
			card_start "暂时无法调整 Root SSH 登录策略" "$YELLOW"
			card_row "原因" "$_rlm_err"
			card_end
		else
			card_start "当前 Root SSH 登录" "$ORANGE"
			card_row "登录策略" "$ROOTLOGIN_VALUE"
			card_end
			printf '\n'
			_rlm_current1=""
			if [ "$ROOTLOGIN_VALUE" = "仅允许密钥登录" ]; then
				_rlm_current1=$(col "$ORANGE" "[当前]")
			fi
			_rlm_current2=""
			if [ "$ROOTLOGIN_VALUE" = "已禁止" ]; then
				_rlm_current2=$(col "$GRAY" "[当前]")
			fi
			menu_option_status "1" "仅允许 root 公钥登录" "$_rlm_current1"
			menu_option_status "2" "禁用 root SSH 登录（包括公钥）" "$_rlm_current2"
		fi
		menu_exit "0/q" "返回 SSH 管理"
		if ! prompt_line "请选择："; then
			return 2
		fi
		_rlm_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$_rlm_choice"; then
			return 2
		fi
		if [ "$_rlm_ok" = "0" ]; then
			invalid_choice
			continue
		fi
		case "$_rlm_choice" in
			1)
				run_action "修改失败，已返回 Root SSH 登录策略" rootlogin_do_apply "prohibit-password"
				;;
			2)
				run_action "修改失败，已返回 Root SSH 登录策略" rootlogin_do_apply "no"
				;;
			*)
				invalid_choice
				;;
		esac
	done
}

### 查看 SSH 生效配置 ###

ssh_status_page() {
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "查看生效配置"
		ERR_MSG=""
		if ! settings_load; then
			_sp_err=$ERR_MSG
			card_start "无法读取 SSH 生效配置" "$YELLOW"
			card_row "原因" "$_sp_err"
			card_end
		else
			print_field "配置来源" "$SSHD_SOURCE"
			printf '\n'
			print_status_rows "$ROWS_FILE"
		fi
		printf '\n'
		menu_shortcut_hint "r" "刷新配置" ""
		menu_exit "0/q" "返回 SSH 管理"
		if ! prompt_line "请选择："; then
			return 2
		fi
		_sp_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$_sp_choice"; then
			return 2
		fi
		case "$_sp_choice" in
			r) ;;
			*) invalid_choice ;;
		esac
	done
}

### 防火墙 SSH 端口联动 ###

firewall_update_ports_awk() {
	_fupa_config=$1
	_fupa_newports=$2
	_fupa_dest=$3
	_fupa_err=$4
	awk -v newports="$_fupa_newports" -v errfile="$_fupa_err" '
		function trim(s) {
			sub(/^[ \t\r\n]+/, "", s)
			sub(/[ \t\r\n]+$/, "", s)
			return s
		}
		function fail(msg) {
			print msg > errfile
			close(errfile)
			exit 1
		}
		function tokenize(str,    i, L, c, start, quote) {
			NT = 0
			i = 1
			L = length(str)
			while (i <= L) {
				c = substr(str, i, 1)
				if (c == " " || c == "\t" || c == "\r" || c == "\n") { i++; continue }
				if (c == "#") {
					while (i <= L && substr(str, i, 1) != "\n") i++
					continue
				}
				start = i
				if (c == "{" || c == "}" || c == ";") {
					i++
				} else if (c == "\"" || c == "\047") {
					quote = c
					i++
					while (i <= L && substr(str, i, 1) != quote) {
						if (substr(str, i, 1) == "\\") i++
						i++
					}
					if (i > L) fail("配置文件字符串未闭合")
					i++
				} else {
					while (i <= L) {
						c = substr(str, i, 1)
						if (c == " " || c == "\t" || c == "\r" || c == "\n" || c == "{" || c == "}" || c == ";" || c == "#") break
						i++
					}
				}
				NT++
				TT[NT] = substr(str, start, i - start)
				TS[NT] = start
				TE[NT] = i - 1
			}
			return 1
		}
		function closing_brace(open,    depth, i) {
			depth = 0
			for (i = open; i <= NT; i++) {
				if (TT[i] == "{") depth++
				else if (TT[i] == "}") {
					depth--
					if (depth == 0) return i
				}
			}
			return -1
		}
		function find_set(name,    i, cend, j, eclose) {
			found = 0
			for (i = 1; i + 2 <= NT; i++) {
				if (TT[i] == "set" && TT[i+1] == name && TT[i+2] == "{") {
					if (found) fail("集合重复或格式不受支持: " name)
					cend = closing_brace(i + 2)
					if (cend < 0) fail("配置文件花括号未闭合")
					found = 1
					elemOpen[name] = 0
					elemClose[name] = 0
					for (j = i + 3; j + 2 < cend; j++) {
						if (TT[j] == "elements" && TT[j+1] == "=" && TT[j+2] == "{") {
							if (elemOpen[name] != 0) fail(name " 集合的 elements 重复")
							eclose = closing_brace(j + 2)
							if (eclose < 0) fail("配置文件花括号未闭合")
							elemOpen[name] = j + 2
							elemClose[name] = eclose
							j = eclose
						}
					}
					i = cend
				}
			}
			if (!found) fail("缺少 " name " 集合，请先生成基础配置，或通过编辑配置文件补全")
			return 1
		}
		function set_value(name,    o, c, j, first, out) {
			o = elemOpen[name]
			c = elemClose[name]
			if (o == 0) return ""
			first = 1
			out = ""
			for (j = o + 1; j < c; j++) {
				if (!first) out = out " "
				out = out TT[j]
				first = 0
			}
			return out
		}
		function parse_ports(raw, lo, hi,    parts, n, i, item, a, nparts, count) {
			raw = trim(raw)
			if (raw == "") return 0
			if (raw ~ /^,/ || raw ~ /,$/ || raw ~ /,[ \t]*,/) return -1
			if (raw ~ /\$/) return -1
			n = split(raw, parts, ",")
			count = 0
			for (i = 1; i <= n; i++) {
				item = trim(parts[i])
				if (item == "") return -1
				if (index(item, "-") > 0) {
					nparts = split(item, a, "-")
					if (nparts != 2) return -1
					if (trim(a[1]) !~ /^[0-9]+$/ || trim(a[2]) !~ /^[0-9]+$/) return -1
					lo[count+1] = trim(a[1]) + 0
					hi[count+1] = trim(a[2]) + 0
				} else {
					if (item !~ /^[0-9]+$/) return -1
					lo[count+1] = item + 0
					hi[count+1] = item + 0
				}
				count++
				if (lo[count] < 1 || hi[count] > 65535 || lo[count] > hi[count]) return -1
			}
			return count
		}
		function union_ports(lo, hi, count, outLo, outHi,    i, j, t, m) {
			# 插入排序
			for (i = 1; i <= count; i++) {
				for (j = i; j > 1 && lo[j] < lo[j-1]; j--) {
					t = lo[j]; lo[j] = lo[j-1]; lo[j-1] = t
					t = hi[j]; hi[j] = hi[j-1]; hi[j-1] = t
				}
			}
			m = 0
			for (i = 1; i <= count; i++) {
				if (m == 0 || lo[i] > outHi[m] + 1) {
					m++
					outLo[m] = lo[i]
					outHi[m] = hi[i]
				} else if (hi[i] > outHi[m]) {
					outHi[m] = hi[i]
				}
			}
			return m
		}
		function ports_text(lo, hi, count,    i, s) {
			s = ""
			for (i = 1; i <= count; i++) {
				if (i > 1) s = s ", "
				if (lo[i] == hi[i]) s = s lo[i]
				else s = s lo[i] "-" hi[i]
			}
			return s
		}
		function subtract_ports(lo, hi, count, rlo, rhi, rcount, outLo, outHi,    i, j, n, l, h, cutLo, cutHi) {
			n = 0
			for (i = 1; i <= count; i++) {
				l = lo[i]; h = hi[i]
				# 将当前区间逐个减去移除区间
				for (j = 1; j <= rcount; j++) {
					cutLo = rlo[j]; cutHi = rhi[j]
					if (cutHi < l || cutLo > h) continue
					if (l < cutLo) { n++; outLo[n] = l; outHi[n] = cutLo - 1 }
					if (cutLo <= h) l = cutHi + 1
					if (l > h) break
				}
				if (l <= h) { n++; outLo[n] = l; outHi[n] = h }
			}
			return n
		}
		function intersects(alo, ahi, ac, blo, bhi, bc,    i, j) {
			for (i = 1; i <= ac; i++)
				for (j = 1; j <= bc; j++)
					if (alo[i] <= bhi[j] && blo[j] <= ahi[i]) return 1
			return 0
		}
		function add_replacement(openTok, endTok, value) {
			rCount++
			rStart[rCount] = TE[openTok]
			rEnd[rCount] = TS[endTok] - 1
			rVal[rCount] = " " value " "
		}
		function check_input_chain(    i, cend, j, chainOpen, chainClose, semi, policy, found) {
			found = 0
			for (i = 1; i + 3 <= NT; i++) {
				if (TT[i] == "table" && TT[i+1] == "inet" && TT[i+2] == "snail" && TT[i+3] == "{") {
					if (found) fail("配置中存在重复的 inet snail 表")
					found = 1
					cend = closing_brace(i + 3)
					if (cend < 0) fail("配置文件花括号未闭合")
					chainOpen = 0
					for (j = i + 4; j + 2 < cend; j++) {
						if (TT[j] == "chain" && TT[j+1] == "input" && TT[j+2] == "{") {
							if (chainOpen != 0) fail("发现多个 inet snail input 链，未修改规则")
							chainOpen = j + 2
						}
					}
					if (chainOpen == 0) fail("配置中未找到 inet snail input 基础链及默认策略，请先生成防火墙配置")
					chainClose = closing_brace(chainOpen)
					if (chainClose < 0) fail("配置文件花括号未闭合")
					if (chainOpen + 5 >= chainClose || TT[chainOpen+1] != "type" || TT[chainOpen+2] != "filter" || TT[chainOpen+3] != "hook" || TT[chainOpen+4] != "input")
						fail("配置中的 inet snail input 链未挂接入站过滤 hook，未修改规则")
					policy = 0
					for (j = chainOpen + 1; j + 2 < chainClose; j++) {
						if (TT[j] == "policy" && (TT[j+1] == "drop" || TT[j+1] == "accept") && TT[j+2] == ";") { policy = 1; break }
					}
					if (!policy) fail("配置中未找到 inet snail input 基础链及默认策略，请先生成防火墙配置")
					i = cend
				}
			}
			if (!found) fail("配置中未找到 inet snail input 基础链及默认策略，请先生成防火墙配置")
		}
		BEGIN {
			# 读取完整文件
			s = ""
		}
		{
			lines[NR] = $0
		}
		END {
			for (i = 1; i <= NR; i++) s = s lines[i] "\n"
			if (!tokenize(s)) exit 1
			check_input_chain()
			find_set("snail_ssh_port")
			old_raw = set_value("snail_ssh_port")
			old_count = parse_ports(old_raw, oldLo, oldHi)
			if (old_count <= 0) fail("SSH 端口集合缺失、重复或格式异常，请检查配置")
			for (i = 1; i <= old_count; i++) {
				if (oldLo[i] != oldHi[i]) fail("SSH 端口集合内容无效，请重新生成防火墙配置")
			}
			new_count = parse_ports(newports, newLo, newHi)
			if (new_count <= 0) fail("SSH 端口无效，请重新生成防火墙配置")
			# 合并规范化新端口
			newMerged = union_ports(newLo, newHi, new_count, newLoSorted, newHiSorted)
			for (i = 1; i <= newMerged; i++) { newLo[i] = newLoSorted[i]; newHi[i] = newHiSorted[i] }
			new_count = newMerged
			new_text = ports_text(newLo, newHi, new_count)
			add_replacement(elemOpen["snail_ssh_port"], elemClose["snail_ssh_port"], new_text)

			split("snail_public_ipv4_tcp_ports snail_public_ipv6_tcp_ports snail_public_ipv4_udp_ports snail_public_ipv6_udp_ports snail_private_ipv4_tcp_ports snail_private_ipv6_tcp_ports snail_private_ipv4_udp_ports snail_private_ipv6_udp_ports", listNames, " ")
			for (li = 1; li <= 8; li++) {
				name = listNames[li]
				find_set(name)
				raw = set_value(name)
				cCount = parse_ports(raw, cLo, cHi)
				if (cCount < 0) fail("业务端口列表异常，请检查配置: " name)
				if (!intersects(cLo, cHi, cCount, oldLo, oldHi, old_count)) continue
				# 减去旧 SSH 端口，再加入新端口
				subCount = subtract_ports(cLo, cHi, cCount, oldLo, oldHi, old_count, subLo, subHi)
				for (k = 1; k <= subCount; k++) { tmpLo[k] = subLo[k]; tmpHi[k] = subHi[k] }
				for (k = 1; k <= new_count; k++) { tmpLo[subCount + k] = newLo[k]; tmpHi[subCount + k] = newHi[k] }
				mergedCount = union_ports(tmpLo, tmpHi, subCount + new_count, outLo, outHi)
				value = ports_text(outLo, outHi, mergedCount)
				if (elemOpen[name] == 0) fail("业务端口列表缺少 elements: " name)
				add_replacement(elemOpen[name], elemClose[name], value)
			}
			# 从后往前应用替换
			for (i = 1; i <= rCount; i++)
				for (j = i + 1; j <= rCount; j++)
					if (rStart[j] > rStart[i]) {
						t = rStart[i]; rStart[i] = rStart[j]; rStart[j] = t
						t = rEnd[i]; rEnd[i] = rEnd[j]; rEnd[j] = t
						t = rVal[i]; rVal[i] = rVal[j]; rVal[j] = t
					}
			out = s
			for (i = 1; i <= rCount; i++) {
				out = substr(out, 1, rStart[i]) rVal[i] substr(out, rEnd[i] + 1)
			}
			printf "%s", out
		}
	' "$_fupa_config" >"$_fupa_dest"
}

firewall_ensure_ssh_ports() {
	_fes_configured=$1
	if [ "$TERMUX_MODE" = "1" ]; then
		return 0
	fi
	if ! command -v nft >/dev/null 2>&1; then
		return 0
	fi
	alloc_temp
	_fes_ruleset=$NEW_TEMP
	if ! nft -j list ruleset >"$_fes_ruleset" 2>"${_fes_ruleset}.err"; then
		_fes_detail=$(sed 's/^[[:space:]]*//; s/[[:space:]]*$//' "${_fes_ruleset}.err" | sed -n '1p')
		if [ -n "$_fes_detail" ]; then
			set_error "无法检查防火墙，未重载 SSH: ${_fes_detail}"
		else
			set_error "无法检查防火墙，未重载 SSH"
		fi
		return 1
	fi
	alloc_temp
	_fes_tables=$NEW_TEMP
	if ! nft list tables >"$_fes_tables" 2>"${_fes_tables}.err"; then
		_fes_detail=$(sed 's/^[[:space:]]*//; s/[[:space:]]*$//' "${_fes_tables}.err" | sed -n '1p')
		set_error "无法检查防火墙，未重载 SSH: ${_fes_detail}"
		return 1
	fi
	if ! grep -Eq '^table[[:space:]]+inet[[:space:]]+snail([[:space:]]|$)' "$_fes_tables"; then
		return 0
	fi
	alloc_temp
	_fes_chain=$NEW_TEMP
	if ! nft list chain inet snail input >"$_fes_chain" 2>"${_fes_chain}.err"; then
		set_error "已加载的 inet snail input 链未挂接入站过滤 hook，未重载 SSH"
		return 1
	fi
	if ! grep -Eq 'type[[:space:]]+filter[[:space:]]+hook[[:space:]]+input([[:space:]]|;|$)' "$_fes_chain"; then
		set_error "已加载的 inet snail input 链未挂接入站过滤 hook，未重载 SSH"
		return 1
	fi
	alloc_temp
	_fes_rule_list=$NEW_TEMP
	if ! nft -a list chain inet snail input >"$_fes_rule_list" 2>"${_fes_rule_list}.err"; then
		_fes_detail=$(sed 's/^[[:space:]]*//; s/[[:space:]]*$//' "${_fes_rule_list}.err" | sed -n '1p')
		set_error "读取防火墙 SSH 放行规则失败，未重载 SSH: ${_fes_detail}"
		return 1
	fi
	alloc_temp
	_fes_handles=$NEW_TEMP
	awk '
		index($0, "comment \"snail:ssh-ports\"") > 0 {
			if (match($0, /#[ \t]*handle[ \t]+[0-9]+/)) {
				h = substr($0, RSTART, RLENGTH)
				sub(/^.*handle[ \t]+/, "", h)
				print h
			} else {
				missing = 1
			}
		}
		END { if (missing) exit 2 }
	' "$_fes_rule_list" >"$_fes_handles"
	_fes_rc=$?
	if [ "$_fes_rc" -ne 0 ]; then
		if [ "$_fes_rc" -eq 2 ]; then
			set_error "SSH 放行规则缺少句柄，无法安全更新"
		else
			set_error "读取防火墙 SSH 放行规则失败，未重载 SSH"
		fi
		return 1
	fi
	# 当前实际监听的 SSH 端口
	alloc_temp
	_fes_ss_raw=$NEW_TEMP
	if ! ss -H -ltnp >"$_fes_ss_raw" 2>"${_fes_ss_raw}.err"; then
		_fes_detail=$(sed 's/^[[:space:]]*//; s/[[:space:]]*$//' "${_fes_ss_raw}.err" | sed -n '1p')
		if [ -n "$_fes_detail" ]; then
			set_error "无法保留当前 SSH 监听端口，未重载 SSH: ${_fes_detail}"
		else
			set_error "无法保留当前 SSH 监听端口，未重载 SSH"
		fi
		return 1
	fi
	alloc_temp
	_fes_listen_sshd=$NEW_TEMP
	alloc_temp
	_fes_listen_systemd=$NEW_TEMP
	: >"$_fes_listen_sshd"
	: >"$_fes_listen_systemd"
	awk -v sshdFile="$_fes_listen_sshd" -v systemdFile="$_fes_listen_systemd" '
		$1 == "LISTEN" {
			local = $4
			if (local == "") next
			n = length(local)
			i = n
			while (i > 0 && substr(local, i, 1) != ":") i--
			if (i <= 0) next
			port = substr(local, i + 1)
			if (port !~ /^[0-9]+$/ || port + 0 < 1 || port + 0 > 65535) next
			if ($0 ~ /"sshd(-session)?"/) print port > sshdFile
			if ($0 ~ /"systemd"/) print port > systemdFile
		}
	' "$_fes_ss_raw"
	alloc_temp
	_fes_listening=$NEW_TEMP
	: >"$_fes_listening"
	if [ -s "$_fes_listen_sshd" ]; then
		sort -n -u "$_fes_listen_sshd" >>"$_fes_listening"
	fi
	if [ -s "$_fes_listen_systemd" ] && command -v systemctl >/dev/null 2>&1; then
		alloc_temp
		_fes_socket_ports=$NEW_TEMP
		: >"$_fes_socket_ports"
		for _fes_unit in ssh.socket sshd.socket; do
			_fes_listen_value=$(systemctl show "$_fes_unit" --property=Listen --value 2>/dev/null) || _fes_listen_value=""
			[ -n "$_fes_listen_value" ] || continue
			printf '%s\n' "$_fes_listen_value" | awk -v systemdFile="$_fes_listen_systemd" '
				function epPort(ep,    i) {
					i = length(ep)
					while (i > 0 && substr(ep, i, 1) != ":") i--
					if (i <= 0) return ""
					p = substr(ep, i + 1)
					if (p ~ /^[0-9]+$/ && p + 0 >= 1 && p + 0 <= 65535) return p
					return ""
				}
				{
					for (i = 2; i <= NF; i++) {
						if ($i == "(Stream)") {
							p = epPort($(i - 1))
							if (p != "") print p
						}
					}
				}
			' >>"$_fes_socket_ports"
		done
		if [ -s "$_fes_socket_ports" ]; then
			while IFS= read -r _fes_sp; do
				[ -n "$_fes_sp" ] || continue
				if grep -Fxq "$_fes_sp" "$_fes_listen_systemd"; then
					printf '%s\n' "$_fes_sp" >>"$_fes_listening"
				fi
			done <"$_fes_socket_ports"
		fi
	fi
	if [ ! -s "$_fes_listening" ]; then
		set_error "未检测到 SSH 实际监听端口"
		return 1
	fi
	# 当前配置端口 + 新端口 + 当前监听端口
	alloc_temp
	_fes_live_raw=$NEW_TEMP
	: >"$_fes_live_raw"
	_fes_new_raw=$(printf '%s' "$_fes_configured" | tr ' ' '\n')
	printf '%s\n' "$_fes_new_raw" | while IFS= read -r _fes_p; do
		[ -n "$_fes_p" ] || continue
		if normalize_port_number "$_fes_p"; then
			printf '%s\n' "$VALID_PORT"
		fi
	done >"$_fes_live_raw"
	cat "$_fes_listening" >>"$_fes_live_raw"
	alloc_temp
	_fes_live_sorted=$NEW_TEMP
	sort -n -u "$_fes_live_raw" >"$_fes_live_sorted"
	_fes_live_text=$(awk 'BEGIN { first = 1 } { if (!first) printf ", "; printf "%s", $0; first = 0 }' "$_fes_live_sorted")
	# 已配置端口文本（空格分隔 -> 逗号分隔）
	_fes_configured_csv=$(printf '%s' "$_fes_configured" | sed 's/ /, /g')
	path_state "$NFTABLES_CONFIG" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		set_error "防火墙已开启，但缺少 ${NFTABLES_CONFIG}，无法持久保存 SSH 放行规则，未重载 SSH"
		return 1
	fi
	alloc_temp
	_fes_original=$NEW_TEMP
	cp "$NFTABLES_CONFIG" "$_fes_original" || {
		set_error "读取防火墙配置失败: $NFTABLES_CONFIG"
		return 1
	}
	if grep -Fq -e "# ===== BEGIN SNAIL SSH PORTS =====" -e "# ===== END SNAIL SSH PORTS =====" "$_fes_original"; then
		set_error "防火墙配置含旧 SSH 放行区块，请先重新生成防火墙配置"
		return 1
	fi
	# 数据包统计开关
	COUNTERS_ENABLED=1
	_fes_counter_state=$(awk -v marker="$PACKET_COUNTER_MARKER" '
		function trim(s) { sub(/^[ \t\r]+/, "", s); sub(/[ \t\r]+$/, "", s); return s }
		{
			t = trim($0)
			if (index(t, marker) == 1) {
				val = trim(substr(t, length(marker) + 1))
				count++
				if (val == "enabled") enabled = 1
				else if (val == "disabled") enabled = 0
				else bad = 1
			}
		}
		END {
			if (bad) { print "invalid"; exit }
			if (count > 1) { print "duplicate"; exit }
			if (count == 1) print (enabled ? "enabled" : "disabled")
			else print "default"
		}
	' "$_fes_original")
	case "$_fes_counter_state" in
		default|enabled) COUNTERS_ENABLED=1 ;;
		disabled) COUNTERS_ENABLED=0 ;;
		duplicate)
			set_error "数据包统计设置重复，未修改配置"
			return 1
			;;
		invalid)
			set_error "数据包统计设置无效，未修改配置"
			return 1
			;;
	esac
	alloc_temp
	_fes_updated=$NEW_TEMP
	alloc_temp
	_fes_awk_err=$NEW_TEMP
	: >"$_fes_awk_err"
	if ! firewall_update_ports_awk "$_fes_original" "$_fes_configured_csv" "$_fes_updated" "$_fes_awk_err"; then
		_fes_detail=$(sed -n '1p' "$_fes_awk_err")
		[ -n "$_fes_detail" ] || _fes_detail="更新防火墙 SSH 端口失败"
		set_error "$_fes_detail"
		return 1
	fi
	# 生成当前内核事务
	alloc_temp
	_fes_batch=$NEW_TEMP
	: >"$_fes_batch"
	while IFS= read -r _fes_handle; do
		[ -n "$_fes_handle" ] || continue
		printf 'delete rule inet snail input handle %s\n' "$_fes_handle" >>"$_fes_batch"
	done <"$_fes_handles"
	_fes_counter_opt=""
	if [ "$COUNTERS_ENABLED" = "1" ]; then
		_fes_counter_opt="counter "
	fi
	_fes_udp_rule="udp dport { ${_fes_live_text} } ${_fes_counter_opt}accept comment \"${SSH_RULE_TAG}\""
	_fes_tcp_rule="tcp dport { ${_fes_live_text} } ${_fes_counter_opt}accept comment \"${SSH_RULE_TAG}\""
	printf 'insert rule inet snail input %s\n' "$_fes_udp_rule" >>"$_fes_batch"
	printf 'insert rule inet snail input %s\n' "$_fes_tcp_rule" >>"$_fes_batch"
	_fes_out=$(nft -c -f "$_fes_batch" 2>&1)
	if [ $? -ne 0 ]; then
		_fes_detail=$(printf '%s' "$_fes_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
		set_error "SSH 放行规则校验失败，未重载 SSH: ${_fes_detail}"
		return 1
	fi
	_fes_changed=0
	if ! cmp -s "$_fes_original" "$_fes_updated"; then
		_fes_changed=1
		_fes_out=$(nft -c -f "$_fes_updated" 2>&1)
		if [ $? -ne 0 ]; then
			_fes_detail=$(printf '%s' "$_fes_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
			set_error "nftables 配置校验失败，未写入正式配置: ${_fes_detail}"
			return 1
		fi
		if ! cmp -s "$NFTABLES_CONFIG" "$_fes_original"; then
			set_error "配置文件已被其他操作修改，未覆盖，请返回后重新操作"
			return 1
		fi
		if ! backup_snapshot "$NFTABLES_CONFIG" firewall; then
			return 1
		fi
		log_info "已备份原防火墙配置：${BACKUP_RESULT}"
		atomic_write_from_file "$NFTABLES_CONFIG" 644 0 "$_fes_updated" || return 1
	fi
	_fes_out=$(nft -f "$_fes_batch" 2>&1)
	if [ $? -ne 0 ]; then
		_fes_detail=$(printf '%s' "$_fes_out" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
		if [ "$_fes_changed" = "1" ]; then
			if atomic_write_from_file "$NFTABLES_CONFIG" 644 0 "$_fes_original"; then
				set_error "SSH 放行规则加载失败，未重载 SSH: ${_fes_detail}"
			else
				_fes_restore=$ERR_MSG
				set_error "SSH 放行规则加载失败，未重载 SSH: ${_fes_detail}；恢复防火墙配置失败: ${_fes_restore}"
			fi
		else
			set_error "SSH 放行规则加载失败，未重载 SSH: ${_fes_detail}"
		fi
		return 1
	fi
	log_info "防火墙 SSH 端口定义已更新：${_fes_configured_csv}"
	log_info "当前规则已放行：${_fes_live_text}（TCP / UDP、IPv4 / IPv6，保留当前监听端口；重新加载配置后以端口定义为准）"
	return 0
}


### SSH 清理 ###

dir_path_state() {
	_dps_path=$1
	case "$_dps_path" in
		/*) ;;
		*)
			set_error "目录必须为绝对路径: $_dps_path"
			return 1
			;;
	esac
	_dps_cur=""
	_dps_rest=${_dps_path#/}
	while :; do
		case "$_dps_rest" in
			*/*)
				_dps_part=${_dps_rest%%/*}
				_dps_rest=${_dps_rest#*/}
				_dps_last=0
				;;
			*)
				_dps_part=$_dps_rest
				_dps_rest=""
				_dps_last=1
				;;
		esac
		if [ -z "$_dps_part" ]; then
			set_error "无效目录路径: $_dps_path"
			return 1
		fi
		case "$_dps_part" in
			.|..)
				set_error "目录路径包含不明确的目录: $_dps_path"
				return 1
				;;
		esac
		_dps_cur="${_dps_cur}/${_dps_part}"
		if [ -L "$_dps_cur" ]; then
			set_error "数据目录路径不是普通目录，拒绝使用: $_dps_cur"
			return 1
		fi
		if [ -e "$_dps_cur" ]; then
			if [ ! -d "$_dps_cur" ]; then
				set_error "数据目录路径不是普通目录，拒绝使用: $_dps_cur"
				return 1
			fi
		else
			DIR_STATE=missing
			return 0
		fi
		if [ "$_dps_last" = "1" ]; then
			DIR_STATE=present
			return 0
		fi
	done
}

cleanup_keys_config() {
	CLEANUP_KEYS_CHANGED=0
	ensure_account || return 1
	path_state "$AUTH_KEYS" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		log_info "未发现 SSH authorized_keys，跳过"
		return 0
	fi
	alloc_temp
	_ckc_original=$NEW_TEMP
	cp "$AUTH_KEYS" "$_ckc_original" || {
		set_error "读取 SSH 公钥文件失败: $AUTH_KEYS"
		return 1
	}
	alloc_temp
	_ckc_removed=$NEW_TEMP
	remove_marker_block_file "$_ckc_original" "$_ckc_removed" \
		"$KEYS_BEGIN" "$KEYS_END" "$KEYS_LEGACY_BEGIN" "$KEYS_LEGACY_END" || return 1
	if cmp -s "$_ckc_original" "$_ckc_removed"; then
		log_warn "未发现由本工具标记的 SSH 公钥，已保留 authorized_keys"
		return 0
	fi
	alloc_temp
	_ckc_final=$NEW_TEMP
	normalize_cleaned_file "$_ckc_removed" "$_ckc_final"
	atomic_write_from_file "$AUTH_KEYS" 600 1 "$_ckc_final" || return 1
	CLEANUP_KEYS_CHANGED=1
	log_info "已清理本工具写入的 SSH 公钥块"
	return 0
}

cleanup_sshd_include_config() {
	INCLUDE_CLEANUP_CHANGED=0
	_csic_cfg=$SSHD_CONFIG
	path_state "$_csic_cfg" || return 1
	if [ "$PATH_STATE" != "present" ]; then
		return 0
	fi
	alloc_temp
	_csic_original=$NEW_TEMP
	cp "$SSHD_CONFIG" "$_csic_original" || {
		set_error "读取 SSH 配置文件失败: $SSHD_CONFIG"
		return 1
	}
	alloc_temp
	_csic_removed=$NEW_TEMP
	remove_marker_block_file "$_csic_original" "$_csic_removed" \
		"$INCLUDE_BEGIN" "$INCLUDE_END" "$INCLUDE_LEGACY_BEGIN" "$INCLUDE_LEGACY_END" || return 1
	if cmp -s "$_csic_original" "$_csic_removed"; then
		return 0
	fi
	alloc_temp
	_csic_final=$NEW_TEMP
	normalize_cleaned_file "$_csic_removed" "$_csic_final"
	atomic_write_from_file "$SSHD_CONFIG" 644 0 "$_csic_final" || return 1
	INCLUDE_CLEANUP_CHANGED=1
	log_info "已清理本工具写入的 SSH Include 配置"
	return 0
}

cleanup_security_config() {
	CLEANUP_SECURITY_CHANGED=0
	_ccsc_path=$CUSTOM_SSHD_CONFIG
	path_state "$_ccsc_path" || return 1
	_ccsc_exists=0
	alloc_temp
	_ccsc_original=$NEW_TEMP
	if [ "$PATH_STATE" = "present" ]; then
		_ccsc_exists=1
		cp "$CUSTOM_SSHD_CONFIG" "$_ccsc_original" || {
			set_error "读取 SSH 配置文件失败: $CUSTOM_SSHD_CONFIG"
			return 1
		}
		# 先校验自定义配置标记，避免 Include 已清理但自定义配置失败。
		alloc_temp
		_ccsc_removed=$NEW_TEMP
		remove_marker_block_file "$_ccsc_original" "$_ccsc_removed" \
			"$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END" || return 1
	else
		: >"$_ccsc_original"
		alloc_temp
		_ccsc_removed=$NEW_TEMP
		: >"$_ccsc_removed"
	fi
	cleanup_sshd_include_config || return 1
	_ccsc_changed=$INCLUDE_CLEANUP_CHANGED
	if [ "$_ccsc_exists" != "1" ]; then
		log_info "未发现 SSH 自定义配置，跳过"
	else
		if marker_present_file "$_ccsc_original" "$SSHD_BEGIN" "$SSHD_END" "$SSHD_LEGACY_BEGIN" "$SSHD_LEGACY_END"; then
			alloc_temp
			_ccsc_final=$NEW_TEMP
			normalize_cleaned_file "$_ccsc_removed" "$_ccsc_final"
			atomic_write_from_file "$CUSTOM_SSHD_CONFIG" 644 1 "$_ccsc_final" || return 1
			log_info "已移除 SSH 自定义配置中的托管区块：$CUSTOM_SSHD_CONFIG"
			_ccsc_changed=1
		else
			log_warn "SSH 自定义配置不是本工具生成，已跳过：$CUSTOM_SSHD_CONFIG"
		fi
	fi
	if [ "$_ccsc_changed" = "1" ]; then
		CLEANUP_SECURITY_CHANGED=1
		if ! sshd_reload_service; then
			_ccsc_err=$ERR_MSG
			set_error "重新加载 SSH 服务失败: $_ccsc_err"
			return 1
		fi
	fi
	return 0
}

format_size_bytes() {
	awk -v bytes="$1" 'BEGIN {
		if (bytes < 1024) {
			printf "%d B", bytes
			exit
		}
		split("KiB MiB GiB TiB", unit, " ")
		value = bytes
		idx = 0
		while (value >= 1024 && idx < 4) {
			value /= 1024
			idx++
		}
		printf "%.1f %s", value, unit[idx]
	}'
}

ssh_backups_inventory() {
	_sbi_info=$1
	_sbi_dir="${DATA_DIR}/backups/ssh"
	: >"$_sbi_info"
	BACKUP_FILE_COUNT=0
	BACKUP_TOTAL_SIZE=0
	dir_path_state "$_sbi_dir" || return 1
	if [ "$DIR_STATE" != "present" ]; then
		return 0
	fi
	alloc_temp
	_sbi_all=$NEW_TEMP
	if ! find "$_sbi_dir" -type f -print >"$_sbi_all" 2>/dev/null; then
		set_error "读取 SSH 备份失败: $_sbi_dir"
		return 1
	fi
	alloc_temp
	_sbi_odd=$NEW_TEMP
	if ! find "$_sbi_dir" ! -type d ! -type f -print >"$_sbi_odd" 2>/dev/null; then
		set_error "读取 SSH 备份失败: $_sbi_dir"
		return 1
	fi
	if [ -s "$_sbi_odd" ]; then
		_sbi_bad=$(sed -n '1p' "$_sbi_odd")
		set_error "备份目录存在非普通文件，已停止清理: $_sbi_bad"
		return 1
	fi
	alloc_temp
	_sbi_names=$NEW_TEMP
	awk '
		{
			path = $0
			n = path
			sub(/^.*\//, "", n)
			if (n == "" || substr(n, 1, 1) == ".") next
			if (n ~ /\.original\.json$/) {
				print path
				next
			}
			if (match(n, /\.bak\.[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]_[0-9][0-9][0-9][0-9][0-9][0-9]-[0-9]+$/)) {
				if (RSTART > 1) print path
			}
		}
	' "$_sbi_all" >"$_sbi_names"
	while IFS= read -r _sbi_path; do
		[ -n "$_sbi_path" ] || continue
		_sbi_id=$(stat -c '%d:%i:%s:%Y' "$_sbi_path" 2>/dev/null) || {
			set_error "读取备份文件信息失败: $_sbi_path"
			return 1
		}
		_sbi_size=$(stat -c '%s' "$_sbi_path" 2>/dev/null) || {
			set_error "读取备份文件信息失败: $_sbi_path"
			return 1
		}
		printf '%s%s%s\n' "$_sbi_path" "$SEP" "$_sbi_id" >>"$_sbi_info"
		BACKUP_FILE_COUNT=$((BACKUP_FILE_COUNT + 1))
		BACKUP_TOTAL_SIZE=$((BACKUP_TOTAL_SIZE + _sbi_size))
	done <"$_sbi_names"
	return 0
}

ssh_backups_check_inventory() {
	_sbci_info=$1
	dir_path_state "${DATA_DIR}/backups/ssh" || return 1
	if [ "$DIR_STATE" != "present" ]; then
		set_error "备份目录在确认期间发生变化，未继续清理，请刷新后重试"
		return 1
	fi
	while IFS= read -r _sbci_rec; do
		[ -n "$_sbci_rec" ] || continue
		_sbci_path=${_sbci_rec%%"$SEP"*}
		_sbci_id=${_sbci_rec#*"$SEP"}
		path_state "$_sbci_path" || return 1
		if [ "$PATH_STATE" != "present" ]; then
			set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbci_path"
			return 1
		fi
		_sbci_now=$(stat -c '%d:%i:%s:%Y' "$_sbci_path" 2>/dev/null) || {
			set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbci_path"
			return 1
		}
		if [ "$_sbci_now" != "$_sbci_id" ]; then
			set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbci_path"
			return 1
		fi
	done <"$_sbci_info"
	return 0
}

ssh_backups_delete_list() {
	_sbdl_info=$1
	ssh_backups_check_inventory "$_sbdl_info" || return 1
	_sbdl_deleted=0
	while IFS= read -r _sbdl_rec; do
		[ -n "$_sbdl_rec" ] || continue
		_sbdl_path=${_sbdl_rec%%"$SEP"*}
		_sbdl_id=${_sbdl_rec#*"$SEP"}
		path_state "$_sbdl_path" || return 1
		if [ "$PATH_STATE" != "present" ]; then
			if [ "$_sbdl_deleted" -gt 0 ]; then
				set_error "已清理 ${_sbdl_deleted} 个备份，后续清理停止: 备份在确认期间发生变化: $_sbdl_path"
			else
				set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbdl_path"
			fi
			return 1
		fi
		_sbdl_now=$(stat -c '%d:%i:%s:%Y' "$_sbdl_path" 2>/dev/null) || {
			set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbdl_path"
			return 1
		}
		if [ "$_sbdl_now" != "$_sbdl_id" ]; then
			if [ "$_sbdl_deleted" -gt 0 ]; then
				set_error "已清理 ${_sbdl_deleted} 个备份，后续清理停止: 备份在确认期间发生变化: $_sbdl_path"
			else
				set_error "备份在确认期间发生变化，未继续清理，请刷新后重试: $_sbdl_path"
			fi
			return 1
		fi
		if ! rm -f "$_sbdl_path" 2>/dev/null || [ -e "$_sbdl_path" ] || [ -L "$_sbdl_path" ]; then
			if [ "$_sbdl_deleted" -gt 0 ]; then
				set_error "已清理 ${_sbdl_deleted} 个备份，后续清理停止: 删除备份失败: $_sbdl_path"
			else
				set_error "删除备份失败: $_sbdl_path"
			fi
			return 1
		fi
		_sbdl_deleted=$((_sbdl_deleted + 1))
	done <"$_sbdl_info"
	BACKUP_DELETED_COUNT=$_sbdl_deleted
	return 0
}

ssh_backups_delete_all() {
	alloc_temp
	_sbda_info=$NEW_TEMP
	ssh_backups_inventory "$_sbda_info" || return 1
	if [ "$BACKUP_FILE_COUNT" -eq 0 ]; then
		log_info "当前没有可清理的 SSH 备份"
		return 0
	fi
	ssh_backups_delete_list "$_sbda_info" || return 1
	log_info "已清理 SSH 备份：${BACKUP_DELETED_COUNT} 个文件"
	return 0
}

data_dir_validate_for_delete() {
	_ddv_path=$DATA_DIR
	DATA_DIR_STATE=""
	case "$_ddv_path" in
		/*) ;;
		*)
			set_error "软件数据目录路径无效: $_ddv_path"
			return 1
			;;
	esac
	case "$_ddv_path" in
		*/)
			set_error "软件数据目录路径无效: $_ddv_path"
			return 1
			;;
	esac
	case "$(basename "$_ddv_path")" in
		snailtool|.snailtool) ;;
		*)
			set_error "软件数据目录路径无效: $_ddv_path（目录名必须为 snailtool 或 .snailtool）"
			return 1
			;;
	esac
	case "$_ddv_path" in
		/|/bin|/boot|/dev|/etc|/home|/lib|/lib64|/opt|/proc|/root|/run|/sbin|/srv|/sys|/tmp|/usr|/usr/local|/usr/local/bin|/usr/local/sbin|/var|/var/lib|/var/log|/var/cache)
			set_error "拒绝删除不明确或过宽的路径: $_ddv_path"
			return 1
			;;
	esac
	_ddv_cur=""
	_ddv_rest=${_ddv_path#/}
	_ddv_count=0
	while :; do
		case "$_ddv_rest" in
			*/*)
				_ddv_part=${_ddv_rest%%/*}
				_ddv_rest=${_ddv_rest#*/}
				_ddv_last=0
				;;
			*)
				_ddv_part=$_ddv_rest
				_ddv_rest=""
				_ddv_last=1
				;;
		esac
		if [ -z "$_ddv_part" ]; then
			set_error "软件数据目录路径无效: $_ddv_path"
			return 1
		fi
		case "$_ddv_part" in
			.|..)
				set_error "软件数据目录路径无效: $_ddv_path"
				return 1
				;;
		esac
		_ddv_count=$((_ddv_count + 1))
		_ddv_cur="${_ddv_cur}/${_ddv_part}"
		if [ "$_ddv_last" = "1" ]; then
			break
		fi
	done
	if [ "$_ddv_count" -lt 2 ]; then
		set_error "拒绝删除不明确或过宽的路径: $_ddv_path"
		return 1
	fi
	dir_path_state "$_ddv_path" || return 1
	if [ "$DIR_STATE" = "missing" ]; then
		DATA_DIR_STATE="missing"
		return 0
	fi
	if [ "$(dirname "$_ddv_path")" = "/" ]; then
		set_error "拒绝删除不明确或过宽的路径: $_ddv_path"
		return 1
	fi
	DATA_DIR_STATE="present"
	return 0
}

data_dir_mountpoint_check() {
	_ddmc_target=$1
	if [ ! -r /proc/self/mountinfo ]; then
		set_error "无法检查删除范围内的挂载点，未删除: /proc/self/mountinfo"
		return 1
	fi
	_ddmc_mount=$(awk -v target="$_ddmc_target" '
		{
			m = $5
			gsub(/\\040/, " ", m)
			gsub(/\\011/, "\t", m)
			gsub(/\\012/, "\n", m)
			if (m == target || index(m, target "/") == 1) {
				print m
				exit
			}
		}
	' /proc/self/mountinfo)
	if [ -n "$_ddmc_mount" ]; then
		set_error "删除范围包含挂载点 ${_ddmc_mount}，未删除，避免影响其他数据"
		return 1
	fi
	return 0
}

cleanup_keys_action() {
	ensure_account || return 1
	ui_clear
	menu_title "SSH 管理" "清理 SSH 配置" "清理 SSH 公钥配置"
	print_field "当前配置用户" "$ACCOUNT_NAME"
	confirm_yn "确认清理 SSH 公钥配置？(y/N)："
	_cka_rc=$?
	if [ "$_cka_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_cka_rc" -eq 1 ]; then
		printf '已取消清理\n'
		return 2
	fi
	log_info "清理 SSH 公钥配置..."
	cleanup_keys_config || return 1
	printf '\n'
	card_start "SSH 公钥清理完成" "$GREEN"
	card_row "配置文件" "$AUTH_KEYS"
	card_row "结果" "$(col "$GREEN" "[已清理]")"
	card_end
	return 0
}

cleanup_security_action() {
	ensure_account || return 1
	ui_clear
	menu_title "SSH 管理" "清理 SSH 配置" "清理 SSH 安全策略配置"
	print_field "当前配置用户" "$ACCOUNT_NAME"
	card_start "清理范围" "$YELLOW"
	card_row "SSH 自定义配置" "$CUSTOM_SSHD_CONFIG"
	card_row "SSH Include 配置" "$SSHD_CONFIG"
	card_row "生效方式" "移除本工具写入的托管区块后重新加载 SSH"
	card_row "保留内容" "手动配置和其他非本工具内容"
	card_end
	confirm_yn "确认清理 SSH 安全策略配置？(y/N)："
	_csa_rc=$?
	if [ "$_csa_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_csa_rc" -eq 1 ]; then
		printf '已取消清理\n'
		return 2
	fi
	log_info "清理 SSH 安全策略配置..."
	cleanup_security_config || return 1
	printf '\n'
	card_start "SSH 安全策略清理完成" "$GREEN"
	card_row "自定义配置" "$CUSTOM_SSHD_CONFIG"
	card_row "Include 配置" "$SSHD_CONFIG"
	card_row "结果" "$(col "$GREEN" "[已清理]")"
	card_end
	return 0
}

cleanup_backups_action() {
	alloc_temp
	_cba_info=$NEW_TEMP
	ssh_backups_inventory "$_cba_info" || return 1
	if [ "$BACKUP_FILE_COUNT" -eq 0 ]; then
		log_info "当前没有可清理的 SSH 备份"
		return 0
	fi
	ui_clear
	menu_title "SSH 管理" "清理 SSH 配置" "清理 SSH 备份"
	card_start "确认清理 SSH 备份" "$RED"
	card_row "备份目录" "${DATA_DIR}/backups/ssh"
	card_row "备份数量" "${BACKUP_FILE_COUNT} 个文件"
	card_row "备份合计" "$(format_size_bytes "$BACKUP_TOTAL_SIZE")"
	card_row "删除影响" "所选备份将永久删除，无法再通过它们恢复配置"
	card_end
	confirm_yn "确认永久删除以上 SSH 备份？(y/N)："
	_cba_rc=$?
	if [ "$_cba_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_cba_rc" -eq 1 ]; then
		log_info "已取消清理备份"
		return 2
	fi
	ssh_backups_delete_list "$_cba_info" || return 1
	printf '\n'
	card_start "SSH 备份清理完成" "$GREEN"
	card_row "已删除" "${BACKUP_DELETED_COUNT} 个备份文件"
	card_end
	return 0
}

cleanup_all_action() {
	ensure_account || return 1
	ui_clear
	menu_title "SSH 管理" "清理 SSH 配置" "清理全部 SSH 配置与备份"
	print_field "当前配置用户" "$ACCOUNT_NAME"
	card_start "清理范围" "$YELLOW"
	card_row "SSH 公钥配置" "移除本工具写入的公钥托管区块"
	card_row "SSH 安全策略配置" "移除本工具写入的配置并重新加载 SSH"
	card_row "SSH 备份" "永久删除 ${DATA_DIR}/backups/ssh 中的历史备份"
	card_row "保留内容" "手动配置、软件数据目录外其他模块数据"
	card_end
	confirm_yn "确认清理全部 SSH 配置与备份？(y/N)："
	_caa_rc=$?
	if [ "$_caa_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_caa_rc" -eq 1 ]; then
		printf '已取消清理\n'
		return 2
	fi
	log_info "清理 SSH 公钥配置..."
	cleanup_keys_config || return 1
	printf '\n'
	log_info "清理 SSH 安全策略配置..."
	cleanup_security_config || return 1
	printf '\n'
	log_info "清理 SSH 备份..."
	ssh_backups_delete_all || return 1
	printf '\n'
	card_start "SSH 配置清理完成" "$GREEN"
	card_row "SSH 公钥" "$(col "$GREEN" "[已清理]")"
	card_row "SSH 安全策略" "$(col "$GREEN" "[已清理]")"
	card_row "SSH 备份" "$(col "$GREEN" "[已清理]")"
	card_end
	return 0
}

cleanup_data_action() {
	ui_clear
	menu_title "SSH 管理" "清理 SSH 配置" "删除软件数据目录"
	ERR_MSG=""
	if ! data_dir_validate_for_delete; then
		return 1
	fi
	if [ "$DATA_DIR_STATE" = "missing" ]; then
		card_start "软件数据目录不存在" "$ORANGE"
		card_row "目录" "$DATA_DIR"
		card_end
		return 0
	fi
	if ! data_dir_mountpoint_check "$DATA_DIR"; then
		return 1
	fi
	_cda_identity=$(stat -c '%d:%i' "$DATA_DIR" 2>/dev/null) || {
		set_error "检查软件数据目录失败: $DATA_DIR"
		return 1
	}
	printf '\n'
	card_start "删除整个软件数据目录" "$RED"
	card_row "目标目录" "$DATA_DIR"
	card_row "删除内容" "整个目录及全部子目录、备份、首次快照、锁文件、隐藏文件和其他文件"
	card_row "恢复资料" "永久删除，之后无法通过这些备份恢复配置"
	card_row "系统配置" "现有配置和服务保持生效，此操作只删除上述数据目录"
	card_end
	confirm_yn "确认删除整个软件数据目录？(y/N)："
	_cda_rc=$?
	if [ "$_cda_rc" -eq 2 ]; then
		return 2
	fi
	if [ "$_cda_rc" -eq 1 ]; then
		log_info "已取消删除软件数据目录"
		return 2
	fi
	ERR_MSG=""
	if ! data_dir_validate_for_delete; then
		return 1
	fi
	if [ "$DATA_DIR_STATE" != "present" ]; then
		set_error "软件数据目录在确认期间发生变化，未删除，请重新操作"
		return 1
	fi
	_cda_after=$(stat -c '%d:%i' "$DATA_DIR" 2>/dev/null) || {
		set_error "软件数据目录在确认期间发生变化，未删除，请重新操作"
		return 1
	}
	if [ "$_cda_after" != "$_cda_identity" ]; then
		set_error "软件数据目录在确认期间发生变化，未删除，请重新操作"
		return 1
	fi
	if ! data_dir_mountpoint_check "$DATA_DIR"; then
		return 1
	fi
	if ! rm -rf "$DATA_DIR" 2>/dev/null || [ -e "$DATA_DIR" ] || [ -L "$DATA_DIR" ]; then
		set_error "删除软件数据目录未完成，请检查剩余内容: $DATA_DIR"
		return 1
	fi
	printf '\n'
	card_start "软件数据目录已删除" "$GREEN"
	card_row "已删除" "$DATA_DIR"
	card_end
	return 0
}

cleanup_menu() {
	if ! ensure_account; then
		return 1
	fi
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 2
		fi
		ui_clear
		menu_title "SSH 管理" "清理 SSH 配置"
		card_start "清理目标" "$ORANGE"
		card_row "当前配置用户" "$ACCOUNT_NAME"
		card_row "公钥文件" "$AUTH_KEYS"
		card_row "SSH 配置" "$CUSTOM_SSHD_CONFIG"
		card_row "备份目录" "${DATA_DIR}/backups/ssh"
		card_row "数据目录" "$DATA_DIR"
		card_end
		printf '\n'
		menu_option_hint "1" "清理 SSH 公钥配置" "移除本工具写入的公钥托管区块，保留手动内容"
		menu_option_hint "2" "清理 SSH 安全策略配置" "移除本工具写入的 SSHD 与 Include 区块并重载 SSH"
		menu_option_hint "3" "清理 SSH 备份" "删除历史 SSH 备份文件"
		menu_option_hint "4" "清理全部 SSH 配置与备份" "依次清理公钥、安全策略和 SSH 备份"
		menu_option_hint "5" "删除软件数据目录" "${DATA_DIR}，包含全部备份和隐藏文件"
		menu_exit "0/q" "返回 SSH 管理"
		if ! prompt_line "请选择："; then
			return 2
		fi
		printf '\n'
		_cm_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$_cm_choice"; then
			return 2
		fi
		case "$_cm_choice" in
			1) run_action "SSH 公钥清理失败，已返回 SSH 清理" cleanup_keys_action ;;
			2) run_action "SSH 安全策略清理失败，已返回 SSH 清理" cleanup_security_action ;;
			3) run_action "SSH 备份清理失败，已返回 SSH 清理" cleanup_backups_action ;;
			4) run_action "SSH 清理失败，已返回 SSH 清理" cleanup_all_action ;;
			5) run_action "删除软件数据目录失败，已返回 SSH 清理" cleanup_data_action ;;
			*) invalid_choice ;;
		esac
	done
}

### 主菜单与入口 ###

ssh_main_menu() {
	while :; do
		if [ "$INPUT_ENDED" = "1" ]; then
			return 0
		fi
		ui_clear
		menu_title "SSH 管理"
		ERR_MSG=""
		_mm_account_ok=1
		if ! ensure_account; then
			_mm_account_ok=0
			_mm_account_err=$ERR_MSG
		fi
		_mm_keys=0
		if [ "$_mm_account_ok" = "1" ]; then
			if keys_is_configured 2>/dev/null; then
				_mm_keys=1
			fi
			ERR_MSG=""
		fi
		_mm_security=0
		if sshd_is_configured; then
			_mm_security=1
		fi
		load_ssh_status_rows
		_mm_load_ok=$STATUS_LOAD_OK
		_mm_load_err=$ERR_MSG
		_mm_root=$(row_value_by_directive "$ROWS_FILE" "PermitRootLogin")
		if [ "$_mm_load_ok" = "0" ]; then
			_mm_root="检测失败"
		fi
		card_start "SSH 常用信息" "$ORANGE"
		if [ "$_mm_account_ok" = "1" ]; then
			card_row "配置用户" "$ACCOUNT_NAME"
		else
			card_row "配置用户" "未检测到"
			card_detail "$_mm_account_err"
		fi
		_mm_port=$(row_value_by_directive "$ROWS_FILE" "Port")
		_mm_pubkey=$(row_value_by_directive "$ROWS_FILE" "PubkeyAuthentication")
		_mm_password=$(row_value_by_directive "$ROWS_FILE" "PasswordAuthentication")
		_mm_root_display=$(row_value_by_directive "$ROWS_FILE" "PermitRootLogin")
		if [ "$_mm_pubkey" = "已开启" ]; then
			_mm_pubkey=$(col "$ORANGE" "$_mm_pubkey")
		fi
		card_row "SSH 端口" "$_mm_port"
		card_row "密钥登录" "$_mm_pubkey"
		card_row "密码登录" "$_mm_password"
		card_row "Root 登录" "$_mm_root_display"
		if [ "$_mm_load_ok" = "0" ]; then
			card_row "配置读取" "$(col "$RED" "失败")"
			card_detail "$_mm_load_err"
		fi
		card_end
		printf '\n'
		menu_option_status "1" "SSH 公钥" "$(configured_badge "$_mm_keys")"
		menu_option_status "2" "SSH 安全策略" "$(configured_badge "$_mm_security")"
		menu_option "3" "查看生效配置"
		_mm_root_enabled=0
		case "$_mm_root" in
			允许登录|仅允许密钥登录|仅允许强制命令) _mm_root_enabled=1 ;;
		esac
		menu_option_status "4" "Root SSH 登录策略" "$(software_badge "$_mm_root" "$_mm_root_enabled")"
		menu_option "5" "清理 SSH 配置"
		menu_exit "0/q" "返回"
		if ! prompt_line "请选择："; then
			return 0
		fi
		printf '\n'
		_mm_choice=$(lower_text "$REPLY_VALUE")
		if is_return_choice "$_mm_choice"; then
			return 0
		fi
		case "$_mm_choice" in
			1)
				run_action "SSH 公钥管理失败，已返回 SSH 管理" keys_menu
				;;
			2)
				run_action "SSH 安全策略配置失败，已返回 SSH 管理" security_menu
				;;
			3)
				run_action "查看 SSH 生效配置失败，已返回 SSH 管理" ssh_status_page
				;;
			4)
				run_action "Root SSH 登录策略配置失败，已返回 SSH 管理" rootlogin_menu
				;;
			5)
				run_action "SSH 清理失败，已返回 SSH 管理" cleanup_menu
				;;
			*)
				invalid_choice
				pause
				;;
		esac
	done
}

main() {
	case "${1:-}" in
		-h|--help)
			usage
			exit 0
			;;
		"") ;;
		*)
			log_error "未知参数：$1"
			usage
			exit 2
			;;
	esac
	init_colors
	require_root
	require_commands
	init_temp_dir
	trap cleanup EXIT
	trap 'exit 1' HUP INT TERM
	setup_input
	resolve_sshd_bin
	ssh_main_menu
	exit 0
}

if [ "${SNAIL_SSH_LIB_ONLY:-0}" != "1" ]; then
	main "$@"
fi
