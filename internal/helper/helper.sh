#!/bin/sh
# specs-agentic-mode-helper: the part of specs-agentic-mode (sam) that runs as
# root. `sam install` puts it in /usr/local/libexec as root:wheel 0755, and a
# sudoers rule lets the user run it, and nothing else, without a password.
#
# It accepts only:
#
#   pmset <-a|-b|-c> <key> <integer> [<key> <integer>]...
#   ssh on|off
#   sleepnow
#   wake-at "<MM/dd/yy HH:mm:ss>"
#   wake-cancel
#
# Anything else exits 64 before running anything.
HELPER_VERSION=1

set -eu
PATH=/usr/bin:/bin:/usr/sbin:/sbin
export PATH

OWNER=specs-agentic-mode
SSH_SERVICE=system/com.openssh.sshd
SSH_PLIST=/System/Library/LaunchDaemons/ssh.plist

usage() {
	echo "specs-agentic-mode-helper: $*" >&2
	exit 64
}

# is_uint: digits only, at most 5 of them.
is_uint() {
	case $1 in
	'' | *[!0-9]*) return 1 ;;
	esac
	[ ${#1} -le 5 ]
}

ssh_running() {
	launchctl print "$SSH_SERVICE" >/dev/null 2>&1
}

# ssh_set turns Remote Login on or off. systemsetup needs Full Disk Access on
# current macOS; launchd doesn't, so it's the fallback.
ssh_set() {
	if out=$(systemsetup -f -setremotelogin "$1" 2>&1) &&
		! printf '%s' "$out" | grep -qi 'full disk access'; then
		return 0
	fi

	if [ "$1" = on ]; then
		launchctl enable "$SSH_SERVICE"
		launchctl bootstrap system "$SSH_PLIST" 2>/dev/null || ssh_running
	else
		launchctl bootout "$SSH_SERVICE" 2>/dev/null || ! ssh_running
		launchctl disable "$SSH_SERVICE"
	fi
}

[ $# -ge 1 ] || usage "no command"

command=$1
shift

case $command in
pmset)
	[ $# -ge 3 ] || usage "pmset needs a power source, a key and a value"
	source=$1
	shift
	case $source in
	-a | -b | -c) ;;
	*) usage "pmset: $source is not -a, -b or -c" ;;
	esac
	[ $(($# % 2)) -eq 0 ] || usage "pmset: a key without a value"
	i=0
	for arg in "$@"; do
		if [ $((i % 2)) -eq 0 ]; then
			case $arg in
			sleep | standby | disksleep | powernap | displaysleep | disablesleep) ;;
			*) usage "pmset: $arg is not a setting sam changes" ;;
			esac
		else
			is_uint "$arg" || usage "pmset: $arg is not a whole number"
		fi
		i=$((i + 1))
	done
	exec pmset "$source" "$@"
	;;
ssh)
	[ $# -eq 1 ] || usage "ssh needs on or off"
	case $1 in
	on | off) ssh_set "$1" ;;
	*) usage "ssh: $1 is not on or off" ;;
	esac
	;;
sleepnow)
	[ $# -eq 0 ] || usage "sleepnow takes no arguments"
	exec pmset sleepnow
	;;
wake-at)
	[ $# -eq 1 ] || usage "wake-at needs a date"
	case $1 in
	[0-9][0-9]/[0-9][0-9]/[0-9][0-9]\ [0-9][0-9]:[0-9][0-9]:[0-9][0-9]) ;;
	*) usage "wake-at: $1 is not MM/dd/yy HH:mm:ss" ;;
	esac
	exec pmset schedule wake "$1" "$OWNER"
	;;
wake-cancel)
	[ $# -eq 0 ] || usage "wake-cancel takes no arguments"
	# pmset -g sched lists " [0]  wake at 12/31/2026 03:00:00 by 'owner'";
	# cancelling takes the date the way it was scheduled, with a 2-digit year.
	pmset -g sched |
		awk -v owner="'$OWNER'" '$2 == "wake" && $3 == "at" && $6 == "by" && $7 == owner {
			split($4, d, "/")
			printf "%02d/%02d/%02d %s\n", d[1], d[2], d[3] % 100, $5
		}' |
		while IFS= read -r at; do
			pmset schedule cancel wake "$at" "$OWNER"
		done
	;;
*)
	usage "unknown command: $command"
	;;
esac
