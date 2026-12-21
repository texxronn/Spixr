#!/bin/sh
# Build and install Spixr into a per-user prefix. No root privileges required.
set -eu

usage() {
	cat <<'EOF'
Usage: install.sh [OPTIONS]

Build Spixr from this source tree and install it. The default prefix is
$HOME/.local (or $PREFIX when set); no root privileges are required.

Options:
  --prefix DIR     installation prefix (default: $PREFIX or $HOME/.local)
  --bindir DIR     directory for the spixr executable (default: PREFIX/bin)
  --no-desktop     do not install the desktop entry or application icon
  --no-man         do not install the manual page
  -h, --help       show this help and exit

Environment:
  PREFIX           default installation prefix
  VERSION          version string to stamp (default: from cmd/spixr/main.go)
EOF
}

die() {
	printf 'install.sh: error: %s\n' "$1" >&2
	exit 1
}

usage_error() {
	printf 'install.sh: %s\n' "$1" >&2
	usage >&2
	exit 2
}

strip_trailing_slashes() {
	_path=$1
	while [ "$_path" != "/" ] && [ "${_path%/}" != "$_path" ]; do
		_path=${_path%/}
	done
	printf '%s\n' "$_path"
}

join_path() {
	case $1 in
		/) printf '/%s\n' "$2" ;;
		*) printf '%s/%s\n' "$1" "$2" ;;
	esac
}

# Resolve the repository root from this script's location, so the installer
# works from any working directory.
script_path=$0
case $script_path in
	*/*) ;;
	*)
		found=$(command -v "$script_path" 2>/dev/null || true)
		if [ -n "$found" ]; then
			script_path=$found
		fi
		;;
esac
script_dir=$(CDPATH='' cd -P -- "$(dirname -- "$script_path")" && pwd) || die "cannot locate script directory from: $script_path"
REPO_ROOT=$(CDPATH='' cd -P -- "$script_dir/.." && pwd) || die "cannot locate repository root from: $script_dir"

PREFIX=${PREFIX:-}
BINDIR=
prefix_set=0
bindir_set=0
no_desktop=0
no_man=0

while [ $# -gt 0 ]; do
	case $1 in
		--prefix)
			[ $# -ge 2 ] || usage_error "option --prefix requires a directory"
			PREFIX=$2
			prefix_set=1
			shift 2
			;;
		--prefix=*)
			PREFIX=${1#*=}
			prefix_set=1
			shift
			;;
		--bindir)
			[ $# -ge 2 ] || usage_error "option --bindir requires a directory"
			BINDIR=$2
			bindir_set=1
			shift 2
			;;
		--bindir=*)
			BINDIR=${1#*=}
			bindir_set=1
			shift
			;;
		--no-desktop)
			no_desktop=1
			shift
			;;
		--no-man)
			no_man=1
			shift
			;;
		-h|--help)
			usage
			exit 0
			;;
		--)
			shift
			if [ $# -gt 0 ]; then
				usage_error "unexpected argument: $1"
			fi
			break
			;;
		-*)
			usage_error "unknown option: $1"
			;;
		*)
			usage_error "unexpected argument: $1"
			;;
	esac
done

if [ "$prefix_set" -eq 1 ] && [ -z "$PREFIX" ]; then
	usage_error "option --prefix requires a non-empty directory"
fi
if [ "$bindir_set" -eq 1 ] && [ -z "$BINDIR" ]; then
	usage_error "option --bindir requires a non-empty directory"
fi

if [ -z "$PREFIX" ]; then
	[ -n "${HOME:-}" ] || die "HOME is not set; use --prefix DIR"
	PREFIX=$HOME/.local
fi
PREFIX=$(strip_trailing_slashes "$PREFIX")

if [ "$PREFIX" = "/" ]; then
	SHARE_DIR=/share
else
	SHARE_DIR=$PREFIX/share
fi

if [ "$bindir_set" -eq 0 ]; then
	if [ "$PREFIX" = "/" ]; then
		BINDIR=/bin
	else
		BINDIR=$PREFIX/bin
	fi
fi
BINDIR=$(strip_trailing_slashes "$BINDIR")

BIN_PATH=$(join_path "$BINDIR" spixr)
APPS_DIR=$(join_path "$SHARE_DIR" applications)
DESKTOP_PATH=$(join_path "$APPS_DIR" spixr.desktop)
ICON_DIR=$(join_path "$SHARE_DIR" icons/hicolor/scalable/apps)
ICON_PATH=$(join_path "$ICON_DIR" spixr.svg)
HICOLOR_DIR=$(join_path "$SHARE_DIR" icons/hicolor)
MAN_DIR=$(join_path "$SHARE_DIR" man/man1)
MAN_PATH=$(join_path "$MAN_DIR" spixr.1)

MAIN_GO=$REPO_ROOT/cmd/spixr/main.go
DESKTOP_SRC=$REPO_ROOT/packaging/spixr.desktop
ICON_SRC=$REPO_ROOT/assets/spixr.svg
MAN_SRC=$REPO_ROOT/docs/spixr.1

[ -f "$MAIN_GO" ] || die "cannot find Spixr source tree at $REPO_ROOT (missing cmd/spixr/main.go)"
if [ "$no_desktop" -eq 0 ]; then
	[ -f "$DESKTOP_SRC" ] || die "missing desktop entry: $DESKTOP_SRC"
	[ -f "$ICON_SRC" ] || die "missing application icon: $ICON_SRC"
fi

install_man=0
if [ "$no_man" -eq 0 ]; then
	if [ -f "$MAN_SRC" ]; then
		install_man=1
	else
		printf 'install.sh: note: %s not found; skipping manual page\n' "$MAN_SRC" >&2
	fi
fi

if ! command -v go >/dev/null 2>&1; then
	printf '%s\n' "install.sh: error: 'go' not found in PATH; Go 1.27 or newer is required to build Spixr." >&2
	exit 1
fi

if [ -z "${VERSION:-}" ]; then
	VERSION=$(sed -n 's/^[[:space:]]*var version = "\([^"]*\)".*$/\1/p' "$MAIN_GO" | sed -n '1p')
	if [ -z "$VERSION" ]; then
		die "could not determine version from $MAIN_GO; set VERSION explicitly"
	fi
fi

tmpdir=
cleanup() {
	if [ -n "$tmpdir" ] && [ -d "$tmpdir" ]; then
		rm -rf -- "$tmpdir"
	fi
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

tmpdir=$(mktemp -d "${TMPDIR:-/tmp}/spixr-build.XXXXXX") || die "could not create a temporary build directory"
case $tmpdir in
	/*) ;;
	*) tmpdir=$(pwd)/$tmpdir ;;
esac

printf 'Building Spixr %s...\n' "$VERSION"
if ! (cd "$REPO_ROOT" && go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$tmpdir/spixr" ./cmd/spixr); then
	printf '%s\n' "install.sh: error: go build failed." >&2
	printf '%s\n' "  Spixr requires Go 1.27+, a C compiler, pkg-config, and Wayland/X11/EGL development libraries." >&2
	exit 1
fi

install -d -- "$BINDIR"
install -m 0755 -- "$tmpdir/spixr" "$BIN_PATH"

if [ "$no_desktop" -eq 0 ]; then
	install -d -- "$APPS_DIR"
	install -m 0644 -- "$DESKTOP_SRC" "$DESKTOP_PATH"
	install -d -- "$ICON_DIR"
	install -m 0644 -- "$ICON_SRC" "$ICON_PATH"
fi

if [ "$install_man" -eq 1 ]; then
	install -d -- "$MAN_DIR"
	install -m 0644 -- "$MAN_SRC" "$MAN_PATH"
fi

# Refresh desktop and icon caches when the tools are available. These are
# best-effort: missing tools, missing directories, or failures never abort.
if [ -d "$APPS_DIR" ] && command -v update-desktop-database >/dev/null 2>&1; then
	update-desktop-database "$APPS_DIR" >/dev/null 2>&1 || true
fi
if [ -d "$HICOLOR_DIR" ] && command -v gtk-update-icon-cache >/dev/null 2>&1; then
	gtk-update-icon-cache -q -t -f "$HICOLOR_DIR" >/dev/null 2>&1 || true
fi

printf '\nInstalled Spixr %s\n' "$VERSION"
printf '  %-9s %s\n' "binary:" "$BIN_PATH"
if [ "$no_desktop" -eq 0 ]; then
	printf '  %-9s %s\n' "desktop:" "$DESKTOP_PATH"
	printf '  %-9s %s\n' "icon:" "$ICON_PATH"
fi
if [ "$install_man" -eq 1 ]; then
	printf '  %-9s %s\n' "man page:" "$MAN_PATH"
fi

case ":${PATH:-}:" in
	*":$BINDIR:"*) ;;
	*)
		printf '\n%s is not in your PATH. To run spixr from a shell, add it:\n' "$BINDIR"
		# shellcheck disable=SC2016 # $PATH is meant literally in the printed hint.
		printf '  export PATH="%s:$PATH"\n' "$BINDIR"
		;;
esac

printf "\nRun 'spixr --help' for command-line options; press '?' in the viewer for the keymap.\n"
