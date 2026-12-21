#!/bin/sh
# Remove Spixr files installed by install.sh. User config and recent-folder
# state are never touched.
set -eu

usage() {
	cat <<'EOF'
Usage: uninstall.sh [OPTIONS]

Remove the Spixr executable, desktop entry, icon, and manual page from the
installation prefix. Configuration and recent-folder state are left untouched.

Options:
  --prefix DIR     installation prefix (default: $PREFIX or $HOME/.local)
  --bindir DIR     directory containing the spixr executable (default: PREFIX/bin)
  -h, --help       show this help and exit

Environment:
  PREFIX           default installation prefix
EOF
}

usage_error() {
	printf 'uninstall.sh: %s\n' "$1" >&2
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

PREFIX=${PREFIX:-}
BINDIR=
prefix_set=0
bindir_set=0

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
	if [ -z "${HOME:-}" ]; then
		printf '%s\n' "uninstall.sh: error: HOME is not set; use --prefix DIR" >&2
		exit 1
	fi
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

removed=0
absent=0
failed=0

remove_path() {
	_target=$1
	if [ -e "$_target" ] || [ -L "$_target" ]; then
		if rm -f -- "$_target"; then
			printf 'Removed:     %s\n' "$_target"
			removed=$((removed + 1))
		else
			printf 'uninstall.sh: error: could not remove %s\n' "$_target" >&2
			failed=$((failed + 1))
		fi
	else
		printf 'Not present: %s\n' "$_target"
		absent=$((absent + 1))
	fi
}

remove_path "$BIN_PATH"
remove_path "$DESKTOP_PATH"
remove_path "$ICON_PATH"
remove_path "$MAN_PATH"

# Best-effort cache refresh; never fail because of a missing tool or directory.
if [ -d "$APPS_DIR" ] && command -v update-desktop-database >/dev/null 2>&1; then
	update-desktop-database "$APPS_DIR" >/dev/null 2>&1 || true
fi
if [ -d "$HICOLOR_DIR" ] && command -v gtk-update-icon-cache >/dev/null 2>&1; then
	gtk-update-icon-cache -q -t -f "$HICOLOR_DIR" >/dev/null 2>&1 || true
fi

if [ "$failed" -gt 0 ]; then
	printf '\nUninstall finished with errors: %d removed, %d not present, %d failed.\n' "$removed" "$absent" "$failed"
	printf 'Configuration and recent-folder state were left untouched.\n'
	exit 1
fi

printf '\nUninstalled Spixr: %d removed, %d not present.\n' "$removed" "$absent"
printf 'Configuration and recent-folder state were left untouched.\n'
exit 0
