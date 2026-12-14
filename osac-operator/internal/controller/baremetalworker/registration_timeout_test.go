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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = DescribeTable("SetAgentRegistrationTimeoutsFromEnv", func(global, overrides string, want time.Duration, byType map[string]time.Duration) {
	GinkgoT().Setenv("OSAC_CLUSTER_WORKERS_AGENT_REGISTRATION_TIMEOUT", global)
	GinkgoT().Setenv("OSAC_CLUSTER_WORKERS_AGENT_REGISTRATION_TIMEOUT_OVERRIDES", overrides)

	var r Reconciler
	r.SetAgentRegistrationTimeoutsFromEnv()
	Expect(r.agentRegistrationTimeouts.timeout).To(Equal(want))
	Expect(r.agentRegistrationTimeouts.byInstanceType).To(Equal(byType))
},
	Entry("defaults to 60m when unconfigured", "", "", time.Hour, map[string]time.Duration{}),
	Entry("accepts a global timeout and ignores only invalid overrides", "45m",
		`{"physical":"90m","bad":"later","zero":"0s"}`, 45*time.Minute, map[string]time.Duration{"physical": 90 * time.Minute}),
	Entry("retains the global timeout when the override map is malformed", "45m", "not-json", 45*time.Minute, map[string]time.Duration{}),
	Entry("retains valid overrides when the global timeout is invalid", "-5m",
		`{"fast":"10m"}`, time.Hour, map[string]time.Duration{"fast": 10 * time.Minute}),
)

var _ = It("defaults the agent registration window to 60 minutes", func() {
	timeouts := defaultAgentRegistrationTimeouts()
	Expect(timeouts.timeout).To(Equal(60 * time.Minute))
	Expect(timeouts.byInstanceType).To(BeEmpty())
})

var _ = It("selects the per-instance-type registration override when present", func() {
	timeouts := agentRegistrationTimeouts{
		timeout:        45 * time.Minute,
		byInstanceType: map[string]time.Duration{"physical-large": 90 * time.Minute},
	}
	Expect(timeouts.forWorker("standard")).To(Equal(45 * time.Minute))
	Expect(timeouts.forWorker("physical-large")).To(Equal(90 * time.Minute))
	Expect(timeouts.forWorker("")).To(Equal(45 * time.Minute))
})

var _ = It("ignores non-positive registration overrides and falls back to the global window", func() {
	timeouts := agentRegistrationTimeouts{
		timeout:        45 * time.Minute,
		byInstanceType: map[string]time.Duration{"broken": 0, "negative": -time.Minute},
	}
	Expect(timeouts.forWorker("broken")).To(Equal(45 * time.Minute))
	Expect(timeouts.forWorker("negative")).To(Equal(45 * time.Minute))
})

var _ = It("falls back to the package default registration window when unset", func() {
	timeouts := agentRegistrationTimeouts{}
	Expect(timeouts.forWorker("standard")).To(Equal(defaultAgentRegistrationTimeout))
})
