#!/bin/sh
set -eu

REPO="mochenya/xwatch"
INSTALL_DIR="${XWATCH_INSTALL_DIR:-${HOME}/.local/bin}"
VERSION="${XWATCH_VERSION:-}"

usage() {
	cat <<'EOF'
用法: install.sh [--version <tag>] [--install-dir <dir>]

从 GitHub Releases 安装 xwatch 到用户目录，仅支持 Linux 与 macOS。

选项:
  --version <tag>       安装指定版本（如 v0.1.0），默认安装最新正式版
  --install-dir <dir>   安装目录（默认 $HOME/.local/bin）
  -h, --help            显示帮助

环境变量:
  XWATCH_VERSION        等价于 --version
  XWATCH_INSTALL_DIR    等价于 --install-dir
EOF
}

fail() {
	printf '错误: %s\n' "$*" >&2
	exit 1
}

info() {
	printf '%s\n' "$*"
}

warn() {
	printf '提示: %s\n' "$*" >&2
}

while [ "$#" -gt 0 ]; do
	case "$1" in
		--version)
			[ "$#" -ge 2 ] || fail "--version 需要参数"
			VERSION="$2"
			shift 2
			;;
		--version=*)
			VERSION="${1#*=}"
			shift
			;;
		--install-dir)
			[ "$#" -ge 2 ] || fail "--install-dir 需要参数"
			INSTALL_DIR="$2"
			shift 2
			;;
		--install-dir=*)
			INSTALL_DIR="${1#*=}"
			shift
			;;
		-h | --help)
			usage
			exit 0
			;;
		*)
			fail "未知参数: $1（使用 --help 查看用法）"
			;;
	esac
done

[ -n "$INSTALL_DIR" ] || fail "安装目录不能为空"
case "$INSTALL_DIR" in
	"~/"*) INSTALL_DIR="${HOME}/${INSTALL_DIR#~/}" ;;
esac
case "$INSTALL_DIR" in
	/*) ;;
	*) INSTALL_DIR="$(pwd)/${INSTALL_DIR}" ;;
esac

command -v curl >/dev/null 2>&1 || fail "缺少 curl，请先安装 curl"
command -v tar >/dev/null 2>&1 || fail "缺少 tar，请先安装 tar"
command -v awk >/dev/null 2>&1 || fail "缺少 awk，请先安装 awk"
if command -v sha256sum >/dev/null 2>&1; then
	SHA256_TOOL="sha256sum"
elif command -v shasum >/dev/null 2>&1; then
	SHA256_TOOL="shasum"
else
	fail "缺少 sha256sum 或 shasum，无法校验下载文件"
fi

case "$(uname -s)" in
	Linux) OS="linux" ;;
	Darwin) OS="darwin" ;;
	*) fail "不支持的操作系统: $(uname -s)（仅支持 Linux 与 macOS）" ;;
esac
case "$(uname -m)" in
	x86_64 | amd64) ARCH="amd64" ;;
	arm64 | aarch64) ARCH="arm64" ;;
	*) fail "不支持的 CPU 架构: $(uname -m)（仅支持 amd64 与 arm64）" ;;
esac

if [ -z "$VERSION" ]; then
	LATEST_URL="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")" || fail "查询最新版本失败"
	VERSION="${LATEST_URL##*/}"
fi
printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*$' || fail "版本标签格式无效: ${VERSION}（示例: v0.1.0）"

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/xwatch-install.XXXXXX")" || fail "创建临时目录失败"
INSTALL_TMP=""
cleanup() {
	if [ -n "$INSTALL_TMP" ]; then
		rm -f "$INSTALL_TMP"
	fi
	rm -rf "$TMP_DIR"
}
trap cleanup EXIT HUP INT TERM

ASSET_VERSION="${VERSION#v}"
ASSET="xwatch_${ASSET_VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

info "正在下载 xwatch ${VERSION} (${OS}/${ARCH})..."
curl -fsSL --retry 3 --proto '=https' -o "${TMP_DIR}/checksums.txt" "${BASE_URL}/checksums.txt" || fail "下载 checksums.txt 失败"
curl -fsSL --retry 3 --proto '=https' -o "${TMP_DIR}/${ASSET}" "${BASE_URL}/${ASSET}" || fail "下载 ${ASSET} 失败"

EXPECTED="$(awk -v name="$ASSET" '{ file=$2; sub(/^\*/, "", file); if (file == name) { print tolower($1); exit } }' "${TMP_DIR}/checksums.txt")"
[ -n "$EXPECTED" ] || fail "checksums.txt 中缺少 ${ASSET} 的校验值"
if [ "$SHA256_TOOL" = "sha256sum" ]; then
	ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{ print tolower($1) }')"
else
	ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{ print tolower($1) }')"
fi
[ "$ACTUAL" = "$EXPECTED" ] || fail "SHA-256 校验失败: ${ASSET}"

tar -xzf "${TMP_DIR}/${ASSET}" -C "${TMP_DIR}" xwatch || fail "解压 ${ASSET} 失败"
[ -f "${TMP_DIR}/xwatch" ] || fail "归档中未找到 xwatch 可执行文件"

mkdir -p "$INSTALL_DIR" || fail "无法创建安装目录: ${INSTALL_DIR}"
[ -w "$INSTALL_DIR" ] || fail "安装目录不可写: ${INSTALL_DIR}；请使用 --install-dir 指定用户可写目录"
INSTALL_TMP="$(mktemp "${INSTALL_DIR}/.xwatch.XXXXXX")" || fail "在安装目录创建临时文件失败: ${INSTALL_DIR}"
cp "${TMP_DIR}/xwatch" "$INSTALL_TMP" || fail "复制 xwatch 到安装目录失败"
chmod 0755 "$INSTALL_TMP"
mv -f "$INSTALL_TMP" "${INSTALL_DIR}/xwatch" || fail "替换 ${INSTALL_DIR}/xwatch 失败"
INSTALL_TMP=""

"${INSTALL_DIR}/xwatch" version --compact >/dev/null || fail "安装后无法运行 ${INSTALL_DIR}/xwatch"
info "已安装 xwatch ${VERSION} 到 ${INSTALL_DIR}/xwatch"

case ":${PATH}:" in
	*":${INSTALL_DIR}:"*) ;;
	*)
		warn "安装目录 ${INSTALL_DIR} 不在 PATH 中，请将以下内容加入 shell 配置："
		printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR" >&2
		;;
esac
