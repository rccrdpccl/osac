// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package baremetalworker

import (
	"context"
	"testing"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
)

// Both services have an instance with the same ID. Only the node set, never
// the ID, determines which service's resource and status the worker observes.
type sameIDInstances struct {
	FulfillmentClient
	vm *privatev1.ComputeInstance
	bm *privatev1.BareMetalInstance
}

func (f sameIDInstances) ListComputeInstances(context.Context, string) ([]*privatev1.ComputeInstance, error) {
	return []*privatev1.ComputeInstance{f.vm}, nil
}
func (f sameIDInstances) ListBareMetalInstances(context.Context, string) ([]*privatev1.BareMetalInstance, error) {
	return []*privatev1.BareMetalInstance{f.bm}, nil
}

func TestListWorkerInstancesWithSameID(t *testing.T) {
	f := sameIDInstances{
		vm: privatev1.ComputeInstance_builder{
			Id: "worker",
			Status: privatev1.ComputeInstanceStatus_builder{
				State: privatev1.ComputeInstanceState_COMPUTE_INSTANCE_STATE_DELETING,
			}.Build(),
		}.Build(),
		bm: privatev1.BareMetalInstance_builder{Id: "worker"}.Build(),
	}
	r := &Reconciler{fulfillment: f}
	for _, tc := range []struct {
		name     string
		request  v1alpha1.NodeRequest
		want     instanceResource
		deleting bool
	}{
		{"vm", v1alpha1.NodeRequest{ComputeInstance: &v1alpha1.ComputeNodeSpec{}}, f.vm, true},
		{"bare metal", v1alpha1.NodeRequest{BareMetal: &v1alpha1.BareMetalNodeSpec{}}, f.bm, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			co := &v1alpha1.ClusterOrder{}
			first, second := tc.request, tc.request
			first.NodeSet, second.NodeSet = "workers", "extra-workers"
			co.Spec.NodeRequests = []v1alpha1.NodeRequest{first, second}
			fs, err := r.newFSClient(co)
			if err != nil {
				t.Fatal(err)
			}
			items, err := fs.List(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 {
				t.Fatalf("got %d instances, want 1", len(items))
			}
			if got := items[0]; got.instanceResource != tc.want || got.deleting != tc.deleting {
				t.Errorf("observed %T (deleting=%t), want original %T (deleting=%t)", got.instanceResource, got.deleting, tc.want, tc.deleting)
			}
		})
	}
}
