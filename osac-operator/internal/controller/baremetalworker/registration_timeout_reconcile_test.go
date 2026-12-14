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
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/tools/events"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
)

var _ = It("applies the configured registration timeout to the legacy window", func() {
	fixed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	co := &v1alpha1.ClusterOrder{ObjectMeta: metav1.ObjectMeta{Name: "order", Namespace: "osac"}}
	r := &Reconciler{
		recorder:                  events.NewFakeRecorder(10),
		agentRegistrationTimeouts: agentRegistrationTimeouts{timeout: 45 * time.Minute},
	}
	legacyWorker := func(startedAgo time.Duration) v1alpha1.WorkerStatus {
		w := newWorkerStatus("standard", "standard", "worker", "worker-id", workerPhaseWaitingForAgent)
		started := metav1.NewTime(fixed.Add(-startedAgo))
		w.AttemptStartedAt = &started
		return w
	}

	got := r.checkAgentRegistrationTimeout(
		context.Background(), co, []v1alpha1.WorkerStatus{legacyWorker(44 * time.Minute)}, nil, fixed)
	Expect(got[0].Phase).To(Equal(workerPhaseWaitingForAgent), "window shortened before the configured bound")

	got = r.checkAgentRegistrationTimeout(
		context.Background(), co, []v1alpha1.WorkerStatus{legacyWorker(46 * time.Minute)}, nil, fixed)
	Expect(got[0].Phase).To(Equal(workerPhaseFailed))
	Expect(got[0].LastFailureReason).To(Equal(eventReasonAgentRegistrationTimeout))
	Expect(got[0].LastFailureMessage).To(ContainSubstring("45m0s"), "message=%q", got[0].LastFailureMessage)
})

var _ = It("applies the per-instance-type registration override to the legacy window", func() {
	fixed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	co := &v1alpha1.ClusterOrder{ObjectMeta: metav1.ObjectMeta{Name: "order", Namespace: "osac"}}
	r := &Reconciler{
		recorder: events.NewFakeRecorder(20),
		agentRegistrationTimeouts: agentRegistrationTimeouts{
			timeout:        45 * time.Minute,
			byInstanceType: map[string]time.Duration{"physical-large": 90 * time.Minute},
		},
	}
	started := metav1.NewTime(fixed.Add(-46 * time.Minute))
	physical := newWorkerStatus("standard", "physical-large", "worker-physical", "worker-physical-id", workerPhaseWaitingForAgent)
	physical.AttemptStartedAt = &started
	standard := newWorkerStatus("standard", "standard", "worker-standard", "worker-standard-id", workerPhaseWaitingForAgent)
	standard.AttemptStartedAt = &started

	got := r.checkAgentRegistrationTimeout(
		context.Background(), co, []v1alpha1.WorkerStatus{physical, standard}, nil, fixed)
	Expect(got[0].Phase).To(Equal(workerPhaseWaitingForAgent), "instance-type override not applied")
	Expect(got[1].Phase).To(Equal(workerPhaseFailed), "global window not applied to the standard worker")
})

var _ = It("expires a missing Agent at the attempt deadline even with networking pending", func() {
	start := metav1.NewTime(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	co := &v1alpha1.ClusterOrder{Spec: v1alpha1.ClusterOrderSpec{SupportsAutomaticCaaSEndpoints: true}}
	r := &Reconciler{recorder: events.NewFakeRecorder(10)}
	o := indexWorkerBMIs(nil)
	o.agents = &unstructured.UnstructuredList{}
	w := newWorkerStatus("workers", "physical", "worker", "worker-id", workerPhaseWaitingForAgent)
	w.AttemptStartedAt = &start
	check := func(elapsed time.Duration) v1alpha1.WorkerStatus {
		return r.checkAgentRegistrationTimeout(context.Background(), co, []v1alpha1.WorkerStatus{w}, o, start.Add(elapsed))[0]
	}
	Expect(check(60*time.Minute - time.Second).Phase).To(Equal(workerPhaseWaitingForAgent))
	failed := check(60 * time.Minute)
	Expect(failed.Phase).To(Equal(workerPhaseFailed))
	Expect(failed.LastFailureReason).To(Equal(eventReasonAgentRegistrationTimeout))
	Expect(failed.StallReason).To(BeEmpty())
})

var _ = It("does not restart the clock after a late network handoff or honor a later pre-upgrade deadline", func() {
	start := metav1.NewTime(time.Now().Add(-46 * time.Minute).Truncate(time.Second))
	handoff := start.Add(44 * time.Minute)
	r, co, w, o := workerNetworkProofFixture(handoff)
	r.recorder = events.NewFakeRecorder(10)
	r.agentRegistrationTimeouts = agentRegistrationTimeouts{byInstanceType: map[string]time.Duration{"physical": 45 * time.Minute}}
	co.Spec.SupportsAutomaticCaaSEndpoints = true
	published := metav1.NewTime(handoff)
	co.Status.Conditions = []metav1.Condition{{Type: string(v1alpha1.ClusterOrderConditionManagementPublicationReady),
		Status: metav1.ConditionTrue, LastTransitionTime: published}}
	co.Status.APIDNSRecordsPublishedTime = &published
	co.Status.Jobs = []v1alpha1.NetworkJobStatus{{Task: "publish_public_dns_api",
		Manager: v1alpha1.NetworkJobManagerNone, State: v1alpha1.NetworkJobStateSucceeded}}
	o.agents = &unstructured.UnstructuredList{}
	w.InstanceType = "physical"
	w.AttemptStartedAt = &start
	oldDeadline := metav1.NewTime(handoff.Add(45 * time.Minute))
	w.RegistrationDeadline = &oldDeadline
	got, _, err := r.reconcileObservedAgents(context.Background(), co, []v1alpha1.WorkerStatus{w}, o)
	Expect(err).NotTo(HaveOccurred())
	Expect(got[0].Phase).To(Equal(workerPhaseFailed))
	Expect(got[0].LastFailureReason).To(Equal(eventReasonAgentRegistrationTimeout))
	Expect(got[0].RegistrationDeadline.Time).To(Equal(start.Add(45 * time.Minute)))
})
