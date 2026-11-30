// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package baremetalworker

import (
	"context"
	"fmt"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
)

// instanceFSClient is the worker lifecycle's CaaS-side port. Only the backend
// knows which typed fulfillment operations to call.
type instanceFSClient interface {
	Kind() string
	CreateRejectedReason() string
	// CheckInstanceType resolves the node set profile through the selected service.
	CheckInstanceType(context.Context, *v1alpha1.ClusterOrder, *privatev1.Cluster, v1alpha1.NodeRequest) (bool, error)
	Create(context.Context, *v1alpha1.ClusterOrder, *privatev1.Cluster, v1alpha1.NodeRequest, string, *privatev1.DiskImageReference, string) (*workerInstance, error)
	Get(context.Context, string) (*workerInstance, error)
	List(context.Context, string) ([]*workerInstance, error)
	Delete(context.Context, string) error
}

// workerRun is local to one Reconcile invocation. Concurrent orders never
// share a backend selection, including on retries and during finalization.
type workerRun struct {
	*Reconciler
	instances instanceFSClient
}

func (r *Reconciler) newFSClient(co *v1alpha1.ClusterOrder) (instanceFSClient, error) {
	var kind string
	for i, nr := range co.Spec.NodeRequests {
		var selected string
		switch {
		case !nr.HasWorkerBackend():
			// Legacy orders with only unmanaged node requests are not ours.
		case nr.BareMetal != nil && nr.ComputeInstance == nil:
			selected = workerKindBMI
		case nr.ComputeInstance != nil && nr.BareMetal == nil:
			selected = workerKindCompute
		default:
			return nil, fmt.Errorf("node set %q must select exactly one worker backend", nr.NodeSet)
		}
		if i > 0 && kind != selected {
			return nil, fmt.Errorf("mixed worker backends are not supported: node set %q selects %s, expected %s", nr.NodeSet, selected, kind)
		}
		kind = selected
	}
	// Never interpret NotFound from the wrong API as evidence of deletion.
	for _, w := range co.Status.Workers {
		if !isWorkerKind(w.Kind) {
			continue
		}
		// During deletion a legacy order may have lost its desired sets.
		// Its remaining journal entries must still agree on the backend.
		if kind == "" && !co.DeletionTimestamp.IsZero() {
			kind = w.Kind
		}
		if w.Kind != kind {
			return nil, fmt.Errorf("worker %q backend %s differs from its order", w.Name, w.Kind)
		}
	}
	switch kind {
	case workerKindCompute:
		return computeStrategy{r.fulfillment}, nil
	case workerKindBMI:
		return bareMetalStrategy{r.fulfillment}, nil
	default:
		return nil, nil // no managed workers or node sets
	}
}

func isWorkerKind(kind string) bool { return kind == workerKindBMI || kind == workerKindCompute }

// instanceResource is implemented directly by both fulfillment instance messages.
type instanceResource interface {
	GetId() string
	GetMetadata() *privatev1.Metadata
}

// workerInstance retains the native resource. Only the status facts consumed
// by recovery, correlation and teardown differ between fulfillment APIs.
type workerInstance struct {
	instanceResource
	deleting  bool
	macs      []string
	clusterID *string // nil for legacy BMIs without a parent reference
}

func observeInstances[T any](items []T, observe func(T) *workerInstance) []*workerInstance {
	out := make([]*workerInstance, 0, len(items))
	for _, item := range items {
		out = append(out, observe(item))
	}
	return out
}

type bareMetalStrategy struct{ fulfillment bareMetalFulfillment }

func (bareMetalStrategy) Kind() string                 { return workerKindBMI }
func (bareMetalStrategy) CreateRejectedReason() string { return eventReasonBMICreateRejected }

func (s bareMetalStrategy) CheckInstanceType(ctx context.Context, co *v1alpha1.ClusterOrder, _ *privatev1.Cluster, nr v1alpha1.NodeRequest) (bool, error) {
	it, err := s.fulfillment.GetBareMetalInstanceType(ctx, nr.BareMetal.InstanceType)
	if err != nil || it == nil {
		return false, err
	}
	if na := co.Spec.NetworkAttachment; na != nil && na.SubnetRef != "" && nr.FabricInterface == "" {
		return false, fmt.Errorf("node request %q has no stored fabric interface for network attachment", nr.NodeSet)
	}
	return true, nil
}

func observeBareMetal(bmi *privatev1.BareMetalInstance) *workerInstance {
	var parent *string
	if id := bmi.GetStatus().GetCluster().GetId(); id != "" {
		parent = &id
	}
	return &workerInstance{
		clusterID:        parent,
		instanceResource: bmi,
		deleting:         bmi.GetMetadata().GetDeletionTimestamp() != nil || bmi.GetStatus().GetState() == privatev1.BareMetalInstanceState_BARE_METAL_INSTANCE_STATE_DELETING,
		macs:             nicMACs(bmi),
	}
}

func (s bareMetalStrategy) Create(ctx context.Context, co *v1alpha1.ClusterOrder, cluster *privatev1.Cluster, nr v1alpha1.NodeRequest, name string, image *privatev1.DiskImageReference, ignition string) (*workerInstance, error) {
	req, err := buildBMICreateRequest(co, cluster.GetMetadata().GetTenant(), cluster, nr, name, image, ignition)
	if err != nil {
		return nil, err
	}
	bmi, err := s.fulfillment.CreateBareMetalInstance(ctx, req)
	if err != nil {
		return nil, err
	}
	return observeBareMetal(bmi), nil
}

func (s bareMetalStrategy) Get(ctx context.Context, id string) (*workerInstance, error) {
	bmi, err := s.fulfillment.GetBareMetalInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	return observeBareMetal(bmi), nil
}

func (s bareMetalStrategy) List(ctx context.Context, filter string) ([]*workerInstance, error) {
	bmis, err := s.fulfillment.ListBareMetalInstances(ctx, filter)
	if err != nil {
		return nil, err
	}
	return observeInstances(bmis, observeBareMetal), nil
}

func (s bareMetalStrategy) Delete(ctx context.Context, id string) error {
	return s.fulfillment.DeleteBareMetalInstance(ctx, id)
}
