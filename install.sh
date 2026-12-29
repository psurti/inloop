#!/bin/sh
# Installs the newest release of inloop on macOS and Linux. README.md has the command.
#
#   INLOOP_INSTALL_DIR  the folder to install to, instead of ~/.local/bin
#   INLOOP_VERSION      the version to install, such as v0.3.0, instead of the newest
#
# It runs as "curl ... | sh", so everything is in functions that the last line calls. If
# the download breaks off, nothing runs. Commands that could read this script as their
# input get /dev/null.

set -eu

repo=psurti/inloop
tmp=
new=

fail() {
	printf 'Nothing was installed or changed: %s\n' "$1" >&2
	exit 1
}

clean() {
	if [ -n "$tmp" ]; then rm -rf "$tmp"; fi
	if [ -n "$new" ]; then rm -f "$new"; fi
}

# system prints the end of the archive's name, as in the Makefile.
system() {
	os=$(uname -s)
	cpu=$(uname -m)
	case $cpu in
	arm64 | aarch64) cpu=arm ;;
	x86_64 | amd64) cpu=intel ;;
	esac
	# Under Rosetta, uname calls an Arm Mac x86_64.
	if [ "$os $cpu" = "Darwin intel" ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || :)" = 1 ]; then
		cpu=arm
	fi
	case "$os $cpu" in
	"Darwin arm") echo macos-arm64 ;;
	"Darwin intel") echo macos-x86_64 ;;
	"Linux arm") echo linux-aarch64 ;;
	"Linux intel") echo linux-x86_64 ;;
	*) fail "there is no release for $os on $cpu." ;;
	esac
}

# download NAME puts a file of the release into $tmp. It first tries without a login. That
# cannot work while the repository is private, so then it asks gh.
download() {
	if [ -n "$version" ]; then
		url=https://github.com/$repo/releases/download/$version/$1
	else
		url=https://github.com/$repo/releases/latest/download/$1
	fi
	# The answer's number tells an error of GitHub from one of the network.
	if code=$(curl -fsSL --connect-timeout 15 --speed-limit 1000 --speed-time 30 \
		-o "$tmp/$1" -w '%{http_code}' "$url" 2>"$tmp/error" </dev/null); then
		return
	fi
	case $code in
	[45]??) ;;
	*) fail "the download of $url failed. $(cat "$tmp/error")" ;;
	esac

	why="GitHub answered $code for $url."
	case $code in
	40[134])
		why="$why Either there is no such release, or the repository is private."
		install=" If you have access to it, install GitHub's command gh from https://cli.github.com, run 'gh auth login', and try again."
		login="If you are not logged in, run 'gh auth login' and try again."
		;;
	*)
		install=" Try again later."
		login="Try again later."
		;;
	esac
	command -v gh >/dev/null 2>&1 || fail "$why$install"
	rm -f "$tmp/$1"
	# ${version:+...} leaves the argument out if there is no version.
	if ! gh release download ${version:+"$version"} -R "github.com/$repo" -p "$1" -D "$tmp" 2>"$tmp/error" </dev/null; then
		fail "$why gh could not download ${version:-the newest release} either: $(cat "$tmp/error")
$login"
	fi
}

# checksum prints the SHA-256 of a file.
checksum() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum <"$1"
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 <"$1"
	else
		fail "it needs sha256sum or shasum to check the download."
	fi | awk '{ print $1 }'
}

main() {
	version=${INLOOP_VERSION:-}
	case $version in
	"") ;;
	*[!0-9A-Za-z.-]*) fail "INLOOP_VERSION must look like v0.3.0." ;;
	v[0-9]*) ;;
	*) fail "INLOOP_VERSION must look like v0.3.0." ;;
	esac
	dir=${INLOOP_INSTALL_DIR:-}
	if [ -z "$dir" ]; then
		[ -n "${HOME:-}" ] || fail "HOME is not set. Set INLOOP_INSTALL_DIR to a folder."
		dir=$HOME/.local/bin
	fi
	command -v curl >/dev/null 2>&1 || fail "it needs curl."
	archive=inloop-$(system).tar.gz

	# dash runs the trap of EXIT after a signal only if the signal has one that exits.
	trap clean EXIT
	trap 'exit 129' HUP
	trap 'exit 130' INT
	trap 'exit 143' TERM
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/inloop.XXXXXX") || fail "a temporary folder could not be made."

	echo "Downloading $archive, ${version:-the newest release}"
	download checksums.txt
	download "$archive"
	want=$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")
	[ -n "$want" ] || fail "checksums.txt does not name $archive."
	got=$(checksum "$tmp/$archive")
	[ -n "$got" ] || exit 1 # checksum has said why
	[ "$got" = "$want" ] || fail "the checksum of $archive is wrong. Try again."
	tar -xzf "$tmp/$archive" -C "$tmp" inloop || fail "$archive could not be unpacked."

	other="Set INLOOP_INSTALL_DIR to another folder."
	mkdir -p -- "$dir" || fail "the folder $dir could not be made. $other"
	dir=$(CDPATH='' cd -- "$dir" && pwd) || fail "the folder $dir could not be opened. $other"
	[ ! -d "$dir/inloop" ] || fail "$dir/inloop is a folder. $other"
	# The program starts from its new folder, because /tmp may forbid that. Renaming it
	# there replaces an old one in one step, even while that runs.
	new=$(mktemp "$dir/.inloop.XXXXXX") || fail "the folder $dir cannot be written to. $other"
	cp "$tmp/inloop" "$new" || fail "the program could not be copied to $dir."
	chmod 755 "$new"
	says=$("$new" --version </dev/null) || fail "the downloaded program does not start."
	replaced=
	if [ -e "$dir/inloop" ]; then replaced=yes; fi
	mv -f "$new" "$dir/inloop" || fail "$dir/inloop could not be replaced."
	new=

	echo "Installed $says as $dir/inloop"
	if [ -n "$replaced" ]; then echo "Restart any inloop that is open."; fi
	notes
}

# notes says what is left to do. It changes no files of the shell.
notes() {
	found=$(command -v inloop || :)
	case ":$PATH:" in
	*":$dir:"* | *":$dir/:"*) ;;
	*)
		cat <<-END

			$dir is not in your PATH. Add this line to ~/.zshrc or ~/.bashrc:

			    export PATH="$dir:\$PATH"
		END
		;;
	esac
	case $found in
	"" | "$dir/inloop" | "$dir//inloop") ;;
	*)
		cat <<-END

			Another inloop comes first in your PATH: $found
			Remove it, or put $dir before its folder.
		END
		;;
	esac
	# Up to v0.3.0, revisions came after -r, which later means review.
	revisions=-r
	case $("$dir/inloop" --help 2>&1 </dev/null || :) in
	*"inloop show "*) revisions=show ;;
	esac
	cat <<-END

		Short names for ~/.zshrc or ~/.bashrc, if you like:

		    alias il='inloop'  # your current changes
		    alias ilv='inloop review'  # pull requests on GitHub
		    alias ilb='inloop $revisions main...HEAD'  # this branch. Change main if yours has another name
		    alias ill='inloop $revisions HEAD~1 HEAD'  # the last commit
	END
}

main
