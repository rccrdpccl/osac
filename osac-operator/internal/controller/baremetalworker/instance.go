// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package baremetalworker

import (
	"context"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
)

// instanceBackend is the worker lifecycle's CaaS-side port. Only the backend
// knows which typed fulfillment operations to call.
type instanceBackend interface {
	Create(context.Context, *v1alpha1.ClusterOrder, *privatev1.Cluster, v1alpha1.NodeRequest, string, *privatev1.DiskImageReference, string) (*workerInstance, error)
	Get(context.Context, string) (*workerInstance, error)
	List(context.Context, string) ([]*workerInstance, error)
	Delete(context.Context, string) error
}

func (r *Reconciler) instances(co *v1alpha1.ClusterOrder) instanceBackend {
	if co.UsesComputeWorkers() {
		return computeStrategy{r.fulfillment}
	}
	return bareMetalStrategy{r.fulfillment}
}

func workerKindForRequest(nr v1alpha1.NodeRequest) string {
	if nr.ComputeInstance != nil {
		return workerKindCompute
	}
	return workerKindBMI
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
	clusterID string
}

func observeInstances[T any](items []T, observe func(T) *workerInstance) []*workerInstance {
	out := make([]*workerInstance, 0, len(items))
	for _, item := range items {
		out = append(out, observe(item))
	}
	return out
}

type bareMetalStrategy struct{ fulfillment FulfillmentClient }

func observeBareMetal(bmi *privatev1.BareMetalInstance) *workerInstance {
	return &workerInstance{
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
