// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package baremetalworker

import (
	"context"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	ctrl "sigs.k8s.io/controller-runtime"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
)

type instanceGetResult struct {
	instance *workerInstance
	err      error
}

// workerObservation lives for one invocation only. List omission is not evidence
// of deletion, and unknown fallback Get results are remembered just like success.
// The indexes are built during observation and are never repaired after a
// mutation: a create/delete/bind ends the invocation and a fresh observation
// supplies the next one.
type workerObservation struct {
	byID   map[string]*workerInstance
	byName map[string][]*workerInstance
	gets   map[string]instanceGetResult
	agents *unstructured.UnstructuredList
}

func indexWorkerInstances(instances []*workerInstance) *workerObservation {
	o := &workerObservation{
		byID:   make(map[string]*workerInstance),
		byName: make(map[string][]*workerInstance),
		gets:   make(map[string]instanceGetResult),
	}
	for _, instance := range instances {
		id, name := instance.GetId(), instance.GetMetadata().GetName()
		o.byID[id] = instance
		o.byName[name] = append(o.byName[name], instance)
	}
	return o
}

func (o *workerObservation) getInstance(ctx context.Context, backend instanceBackend, id string) (*workerInstance, error) {
	if instance, ok := o.byID[id]; ok {
		return instance, nil
	}
	if got, ok := o.gets[id]; ok {
		return got.instance, got.err
	}
	instance, err := backend.Get(ctx, id)
	o.gets[id] = instanceGetResult{instance: instance, err: err}
	return instance, err
}

func (o *workerObservation) exactOwnedName(co *v1alpha1.ClusterOrder, tenant, name string) (*workerInstance, error) {
	candidates := o.byName[name]
	if len(candidates) > 1 {
		return nil, fmt.Errorf("ambiguous worker instance name %q", name)
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	instance := candidates[0]
	if err := checkWorkerBMI(co, tenant, name, instance); err != nil {
		return nil, err
	}
	return instance, nil
}

func (r *Reconciler) observeWorkerResources(ctx context.Context, co *v1alpha1.ClusterOrder) (*workerObservation, ctrl.Result, error) {
	filter := fmt.Sprintf(`this.metadata.labels["%s"] == "%s"`, clusterOrderLabel, co.Name)
	instances, err := r.instances(co).List(ctx, filter)
	if err != nil {
		return nil, ctrl.Result{}, fmt.Errorf("observing worker instances: %w", err)
	}
	o := indexWorkerInstances(instances)
	o.agents, err = r.listAgents(ctx, co)
	return o, ctrl.Result{}, err
}

func (r *Reconciler) workerMACResolver(backend instanceBackend, o *workerObservation) MACResolver {
	if r.macResolver != nil {
		return r.macResolver
	}

	return func(ctx context.Context, id string) []string {
		instance, err := o.getInstance(ctx, backend, id)
		if err != nil {
			return nil
		}
		return instance.macs
	}
}

// observeExistingWorkers verifies all recorded IDs, including protected lifecycle
// states, then combines identity repair and quiet early Agent projection in one pass.
// The returned slice is a complete replacement calculated from co's authoritative
// invocation snapshot; it is never merged into a newer status object.
func (r *Reconciler) observeExistingWorkers(ctx context.Context, co *v1alpha1.ClusterOrder, tenant string, o *workerObservation) ([]v1alpha1.WorkerStatus, error) {
	if err := validateWorkerBMIReferences(co); err != nil {
		return nil, err
	}
	now := time.Now()
	workers := append([]v1alpha1.WorkerStatus(nil), co.Status.Workers...)
	for i := 0; i < len(workers); i++ {
		w := workers[i]
		if !isWorkerKind(w.Kind) {
			continue
		}
		var state bmiState
		if w.BareMetalInstance.ID != "" || eligibleForBMIRecovery(w) {
			var err error
			state, err = r.verifyRecordedBMI(ctx, co, tenant, w, o)
			if err != nil {
				return nil, err
			}
		}
		candidate := reconcileBMI(w, state)
		if candidate == nil {
			workers = append(workers[:i], workers[i+1:]...)
			i--
			continue
		}
		// Legacy optional-field migration: a pre-existing attempt gets one durable
		// origin, preferably from the backing BMI's own creation timestamp. It is
		// persisted before any side effect and never refreshed, so grace is granted
		// exactly once and parent age is never used as the registration clock.
		if candidate.AttemptStartedAt == nil && eligibleForAgentObservation(*candidate) {
			origin, fromBMI := attemptOrigin(state.instance, now)
			candidate.AttemptStartedAt = &origin
			if !fromBMI {
				ctrllog.FromContext(ctx).Info("backfilled attempt start for legacy worker",
					"worker", candidate.Name, "reason", "no usable instance creation timestamp")
			}
		}
		workers[i] = *candidate
	}
	// The pure helper is the single Agent-phase projection owner; this stage only
	// supplies the snapshot and never re-derives phases elsewhere.
	if o.agents != nil {
		var err error
		workers, err = projectAgentWorkerPhases(co, workers, o.agents)
		if err != nil {
			return nil, err
		}
	}
	projectReadySince(workers, now)
	// Readiness telemetry belongs to this single projection boundary. It is
	// emitted only for an actual Binding -> Ready observation; the caller
	// persists the projection afterwards or returns a conflict without
	// pretending the transition happened.
	r.observeAgentReadiness(ctx, co, co.Status.Workers, workers)
	return workers, nil
}

// attemptOrigin returns the durable registration origin to backfill for a
// pre-existing worker. The backing BMI's creation timestamp is used when it is
// plausible; otherwise the supplied observation time is used and the boolean
// reports that a compatibility fallback happened.
func attemptOrigin(instance *workerInstance, now time.Time) (metav1.Time, bool) {
	if instance == nil {
		return metav1.NewTime(now), false
	}
	if ts := instance.GetMetadata().GetCreationTimestamp(); ts != nil && ts.GetSeconds() > 0 && ts.CheckValid() == nil {
		return metav1.NewTime(ts.AsTime()), true
	}
	return metav1.NewTime(now), false
}

// observeDeletionWorkers recovers names in every lifecycle state, verifies all
// recorded IDs, and changes only identity. It never resets history, projects
// Agent phases, reserves capacity or provisions resources.
func (r *Reconciler) observeDeletionWorkers(ctx context.Context, co *v1alpha1.ClusterOrder, tenant string, o *workerObservation) ([]v1alpha1.WorkerStatus, error) {
	if err := validateWorkerBMIReferences(co); err != nil {
		return nil, err
	}
	workers := append([]v1alpha1.WorkerStatus(nil), co.Status.Workers...)
	for i := range workers {
		if !isWorkerKind(workers[i].Kind) {
			continue
		}
		state, err := r.verifyRecordedBMI(ctx, co, tenant, workers[i], o)
		if err != nil {
			return nil, err
		}
		if workers[i].BareMetalInstance.ID == "" && state.instance != nil {
			workers[i].BareMetalInstance.ID = state.instance.GetId()
		}
	}
	return workers, nil
}
