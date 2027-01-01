#!/bin/sh
# Installs shardpilot for you alone, without administrator rights:
#
#   curl -fsSL https://github.com/shardpilot/shardpilot-cli/raw/main/install.sh | sh
#
# It takes the archive of this computer from the latest release, compares it with SHA256SUMS of that release, and puts the program into
# ~/.local/bin. It changes nothing else: no shell profile, no PATH.
set -eu

{ # Half a download has no closing brace and runs nothing.
stop() {
	echo "shardpilot was not installed: $1" >&2
	exit 1
}

sum() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi
}

main() {
	from=${SHARDPILOT_DOWNLOAD_URL:-https://github.com/shardpilot/shardpilot-cli/releases/latest/download}
	case $(uname -s) in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	MINGW* | MSYS* | CYGWIN*) # Git Bash on Windows
		exec powershell.exe -NoProfile -Command "irm ${SHARDPILOT_DOWNLOAD_URL:-https://github.com/shardpilot/shardpilot-cli/raw/main}/install.ps1 | iex"
		;;
	*) stop "there is no build for $(uname -s)" ;;
	esac
	case $(uname -m) in
	arm64 | aarch64) arch=arm64 ;;
	x86_64 | amd64) arch=amd64 ;;
	*) stop "there is no build for $(uname -m)" ;;
	esac
	file=shardpilot_${os}_$arch.tar.gz
	bin=$HOME/.local/bin
	[ ! -d "$bin/shardpilot" ] || stop "$bin/shardpilot is a folder"
	mkdir -p "$bin"
	tmp=$(mktemp -d "$bin/.shardpilot.XXXXXX") # the same disk, so that the last step is one move
	trap 'rm -f "$tmp/$file" "$tmp/SHA256SUMS" "$tmp/shardpilot" && rmdir "$tmp"' EXIT
	trap 'exit 130' INT TERM HUP
	for one in "$file" SHA256SUMS; do
		curl -fsSL --retry 3 -o "$tmp/$one" "$from/$one" || stop "$from/$one did not come"
	done
	wanted=$(awk -v file="$file" '$2 == file || $2 == "*" file {print $1}' "$tmp/SHA256SUMS")
	got=$(sum "$tmp/$file" | cut -d ' ' -f 1)
	[ -n "$wanted" ] && [ "$wanted" = "$got" ] || stop "$file is not the file of the release. Try again in a minute"
	tar -xzf "$tmp/$file" -C "$tmp" shardpilot
	version=$("$tmp/shardpilot" version) || stop "the program does not run on this computer"
	mv -f "$tmp/shardpilot" "$bin/shardpilot"
	echo "Installed: $version, in $bin/shardpilot"
	echo "To work with colleagues, sign in next: \"$bin/shardpilot\" work connect"
	echo "That opens a page in the browser and waits up to ten minutes for the yes of the person."
}

main
}
