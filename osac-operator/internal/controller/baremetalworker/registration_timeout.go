/*
Copyright (c) 2026 Red Hat Inc.

Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the
License. You may obtain a copy of the License at

  http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
"AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
language governing permissions and limitations under the License.
*/

package baremetalworker

import (
	"encoding/json"
	"os"
	"time"

	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/osac-project/osac/osac-operator/helpers"
)

const (
	envAgentRegistrationTimeout          = "OSAC_CLUSTER_WORKERS_AGENT_REGISTRATION_TIMEOUT"
	envAgentRegistrationTimeoutOverrides = "OSAC_CLUSTER_WORKERS_AGENT_REGISTRATION_TIMEOUT_OVERRIDES"
)

// defaultAgentRegistrationTimeout is the default window a bare-metal worker
// has to register its Assisted Service Agent. It accommodates physical hosts
// whose Metal3 inspection, provisioning and boot exceed faster profiles.
const defaultAgentRegistrationTimeout = 60 * time.Minute

// agentRegistrationTimeouts configures how long a bare-metal worker may wait
// for its Assisted Service Agent to register before the registration bound
// expires. timeout is the default window; byInstanceType overrides it per
// worker instance type, for example physical profiles that need a longer
// window than virtual machines.
type agentRegistrationTimeouts struct {
	timeout        time.Duration
	byInstanceType map[string]time.Duration
}

// defaultAgentRegistrationTimeouts returns the production-safe registration
// timeouts.
func defaultAgentRegistrationTimeouts() agentRegistrationTimeouts {
	return agentRegistrationTimeouts{
		timeout:        defaultAgentRegistrationTimeout,
		byInstanceType: map[string]time.Duration{},
	}
}

// SetAgentRegistrationTimeoutsFromEnv configures the registration window and
// per-instance-type overrides. Call it during setup, before the reconciler is
// started. Invalid values are ignored.
func (r *Reconciler) SetAgentRegistrationTimeoutsFromEnv() {
	r.agentRegistrationTimeouts = defaultAgentRegistrationTimeouts()
	timeouts := &r.agentRegistrationTimeouts
	timeouts.timeout = helpers.GetEnvWithDefault(
		envAgentRegistrationTimeout,
		timeouts.timeout,
		func(value time.Duration) bool { return value > 0 },
	)

	rawOverrides := os.Getenv(envAgentRegistrationTimeoutOverrides)
	if rawOverrides == "" {
		return
	}
	log := ctrllog.Log.WithName("setup")
	var encodedOverrides map[string]string
	if err := json.Unmarshal([]byte(rawOverrides), &encodedOverrides); err != nil {
		log.Error(err, "invalid agent registration timeout overrides; ignoring",
			"envVar", envAgentRegistrationTimeoutOverrides)
		return
	}
	for instanceType, encodedDuration := range encodedOverrides {
		duration, err := time.ParseDuration(encodedDuration)
		if err != nil || duration <= 0 {
			log.Info("invalid agent registration timeout override; ignoring",
				"instanceType", instanceType, "value", encodedDuration)
			continue
		}
		timeouts.byInstanceType[instanceType] = duration
	}
}

// forWorker returns the effective registration window for a worker's
// instance type, falling back to the package default when unset.
func (t agentRegistrationTimeouts) forWorker(instanceType string) time.Duration {
	if override, found := t.byInstanceType[instanceType]; found && override > 0 {
		return override
	}
	if t.timeout > 0 {
		return t.timeout
	}
	return defaultAgentRegistrationTimeout
}
