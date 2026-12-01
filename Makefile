# Development deployment helpers for an existing OpenShift hub.
# Set OSAC_DEV_HUB_KUBECONFIG to a reachable hub with osac-deps and osac-infra.
# Images are pushed to IMAGE_PREFIX; log into the registry before building.
# Set AAP_LICENSE_FILE to your subscription manifest (license.zip).
#
#   make osac-dev-prep        build and push images, upload the license, and
#                             rebuild chart dependencies
#   make osac-dev-deploy      deploy the tags prep recorded without rebuilding
#   make osac-dev-aap-project serve this worktree as the AAP config-as-code
#                             project (deploy does it too)
#   make osac-dev-watch       rebuild and redeploy on each source change
#   make osac-dev-delete      uninstall the release and archive server

OSAC_DEV_ENV ?= tools/dev-env

OSAC_DEV_HUB_KUBECONFIG ?=
CLUSTER_NAME            ?= osac-dev
CLUSTER_DOMAIN          ?=
FORCE                   ?=
OSAC_INSTALLER          ?= osac-installer
HELM                    ?= helm
PLATFORM                ?= openshift
PROFILE                 ?= full-ci
NS                      ?= osac
SKAFFOLD                ?= skaffold
IMAGE_PREFIX            ?= quay.io/rh_ee_rpiccoli
AAP_LICENSE_FILE        ?=
ARTIFACTS_FILE          ?= $(HOME)/.cache/osac-dev/builds.json
SKAFFOLD_ARGS           ?=

export OSAC_DEV_HUB_KUBECONFIG CLUSTER_NAME CLUSTER_DOMAIN OSAC_INSTALLER \
	PLATFORM PROFILE NS HELM SKAFFOLD IMAGE_PREFIX AAP_LICENSE_FILE ARTIFACTS_FILE
export OSAC_DEV_FORCE := $(FORCE)

# Export empty project overrides so Skaffold does not pass a literal <no value>.
export OSAC_DEV_AAP_PROJECT_GIT_BRANCH := $(OSAC_DEV_AAP_PROJECT_GIT_BRANCH)
export OSAC_DEV_AAP_PROJECT_ARCHIVE_URI := $(OSAC_DEV_AAP_PROJECT_ARCHIVE_URI)

.PHONY: osac-dev-prep osac-dev-deploy osac-dev-aap-project osac-dev-watch \
	osac-dev-delete help

help: ## Show available targets
	@grep -E '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-28s\033[0m %s\n", $$1, $$2}'

osac-dev-prep: ## Build and push every image, upload the AAP license, rebuild chart dependencies
	@$(OSAC_DEV_ENV)/osac.sh prep $(SKAFFOLD_ARGS)

osac-dev-deploy: ## Deploy OSAC with the images prep recorded and wait for the rollout
	@$(OSAC_DEV_ENV)/osac.sh deploy $(SKAFFOLD_ARGS)

osac-dev-aap-project: ## Serve this worktree as the config-as-code project, print its URL
	@$(OSAC_DEV_ENV)/aap-project.sh

osac-dev-watch: ## Rebuild and redeploy OSAC on every change (skaffold dev)
	@$(OSAC_DEV_ENV)/osac.sh dev $(SKAFFOLD_ARGS)

osac-dev-delete: ## Uninstall the osac Helm release (keeps osac-deps/osac-infra)
	@$(OSAC_DEV_ENV)/osac.sh delete $(SKAFFOLD_ARGS)
