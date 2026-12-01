#!/usr/bin/env bash
# shellcheck shell=bash
# Shared defaults and helpers for the Skaffold development deployment.

set -euo pipefail

: "${CLUSTER_NAME:=osac-dev}"
: "${OSAC_DEV_FORCE:=}"
: "${OSAC_DEV_HUB_KUBECONFIG:=}"
: "${CLUSTER_DOMAIN:=}"

# Installer and release inputs.
: "${OSAC_INSTALLER:=osac-installer}"
: "${PLATFORM:=openshift}"
: "${PROFILE:=full-ci}"
: "${NS:=osac}"
: "${HELM:=helm}"

# Image tags recorded by `osac.sh prep` and replayed by `osac.sh deploy`.
: "${ARTIFACTS_FILE:=${HOME}/.cache/osac-dev/builds.json}"

DEV_ENV_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO_ROOT=$(cd "${DEV_ENV_DIR}/../.." && pwd)

# osac-installer checkout: absolute paths pass through, relative ones are
# resolved against the repository root.
installer_dir() {
	case ${OSAC_INSTALLER} in
	/*) printf '%s\n' "${OSAC_INSTALLER}" ;;
	*) printf '%s\n' "${REPO_ROOT}/${OSAC_INSTALLER}" ;;
	esac
}

log() { printf '>> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

# The scripts escalate with sudo themselves, and the local state — the hub
# kubeconfig, the image-tag cache, cluster-tool's client files — is keyed to
# $HOME. Native root is self-consistent: everything lands in /root, and
# cluster-tool (which keys its writes on SUDO_USER) agrees. Running through
# sudo from a normal user is not: sudo points $HOME at /root while
# cluster-tool writes the kubeconfig into the invoking user's home, and the
# scripts would read the wrong one. So every context is allowed except that
# one.
require_user_context() {
	if [ "$(id -u)" -eq 0 ] && [ -n "${SUDO_USER:-}" ] &&
		[ "${SUDO_USER}" != "root" ]; then
		die "run this as your normal user, or as root directly, not through sudo;
       \$HOME would point at /root while cluster-tool writes the hub kubeconfig
       into the invoking user's home"
	fi
}

# Expand a leading ~/ so file tests work on a quoted path.
expand_path() {
	case $1 in
	"~/"*) printf '%s\n' "${HOME}/${1:2}" ;;
	*) printf '%s\n' "$1" ;;
	esac
}

kubectl_bin() {
	local bin
	if bin=$(command -v kubectl 2>/dev/null); then
		printf '%s\n' "${bin}"
	elif bin=$(command -v oc 2>/dev/null); then
		printf '%s\n' "${bin}"
	fi
}

# Kubeconfig of the hub: the one handed to us, else the one cluster-tool writes.
hub_kubeconfig() {
	if [ -n "${OSAC_DEV_HUB_KUBECONFIG}" ]; then
		expand_path "${OSAC_DEV_HUB_KUBECONFIG}"
	else
		printf '%s\n' "${HOME}/.kube/${CLUSTER_NAME}.kubeconfig"
	fi
}
