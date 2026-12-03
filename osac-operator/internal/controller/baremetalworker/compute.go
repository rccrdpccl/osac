// Copyright (c) 2026 Red Hat Inc.
// SPDX-License-Identifier: Apache-2.0

package baremetalworker

import (
	"context"
	"fmt"

	"github.com/osac-project/osac/osac-operator/api/v1alpha1"
	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
)

const workerKindCompute = "ComputeInstance"

type computeStrategy struct{ fulfillment computeFulfillment }

func (computeStrategy) Kind() string                 { return workerKindCompute }
func (computeStrategy) CreateRejectedReason() string { return "ComputeInstanceCreateRejected" }

func (s computeStrategy) CheckInstanceType(ctx context.Context, _ *v1alpha1.ClusterOrder, cluster *privatev1.Cluster, nr v1alpha1.NodeRequest) (bool, error) {
	ref := cluster.GetSpec().GetNodeSets()[nr.NodeSet].GetComputeInstanceType()
	if ref.GetId() == "" || ref.GetName() != nr.ComputeInstance.InstanceType {
		return false, fmt.Errorf("node set %q does not match the cluster's compute instance type", nr.NodeSet)
	}
	it, err := s.fulfillment.GetInstanceType(ctx, ref.GetId())
	return it != nil, err
}

func observeCompute(vm *privatev1.ComputeInstance) *workerInstance {
	parent := vm.GetStatus().GetCluster().GetId()
	return &workerInstance{
		instanceResource: vm,
		deleting:         vm.GetMetadata().GetDeletionTimestamp() != nil || vm.GetStatus().GetState() == privatev1.ComputeInstanceState_COMPUTE_INSTANCE_STATE_DELETING,
		clusterID:        &parent,
		// No MACs until ComputeInstance exposes them. Never guess an Agent.
	}
}

func (s computeStrategy) Create(ctx context.Context, co *v1alpha1.ClusterOrder, cluster *privatev1.Cluster, nr v1alpha1.NodeRequest, name string, image *privatev1.DiskImageReference, ignition string) (*workerInstance, error) {
	ref := cluster.GetSpec().GetNodeSets()[nr.NodeSet].GetComputeInstanceType()
	spec := privatev1.ComputeInstanceSpec_builder{
		Template: privatev1.ComputeInstanceTemplateReference_builder{
			Id: "osac.templates.ocp_virt_vm", Tenant: sharedTenant, Shared: true,
		}.Build(),
		InstanceType:   ref,
		DiskImage:      image,
		SshKey:         cluster.GetSpec().GetSshKey(),
		UserDataSource: privatev1.UserDataSource_builder{Inline: &ignition}.Build(),
	}
	if na := cluster.GetSpec().GetNetworkAttachment(); na != nil {
		spec.NetworkAttachments = []*privatev1.ComputeNetworkAttachment{
			privatev1.ComputeNetworkAttachment_builder{Subnet: na.GetSubnet(), SecurityGroups: na.GetSecurityGroups()}.Build(),
		}
	}
	vm := privatev1.ComputeInstance_builder{
		Metadata: privatev1.Metadata_builder{
			Name: name, Tenant: cluster.GetMetadata().GetTenant(), Project: cluster.GetMetadata().GetProject(),
			Labels:      map[string]string{clusterOrderLabel: co.Name},
			Annotations: map[string]string{ownerReferenceAnnotation: "ClusterOrder/" + co.Name},
		}.Build(),
		Spec: spec.Build(),
		Status: privatev1.ComputeInstanceStatus_builder{
			Cluster: privatev1.ClusterLocalReference_builder{Id: cluster.GetId()}.Build(),
			NodeSet: &nr.NodeSet,
		}.Build(),
	}.Build()
	created, err := s.fulfillment.CreateComputeInstance(ctx, vm)
	if err != nil {
		return nil, err
	}
	return observeCompute(created), nil
}

func (s computeStrategy) Get(ctx context.Context, id string) (*workerInstance, error) {
	vm, err := s.fulfillment.GetComputeInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	return observeCompute(vm), nil
}

func (s computeStrategy) List(ctx context.Context, filter string) ([]*workerInstance, error) {
	vms, err := s.fulfillment.ListComputeInstances(ctx, filter)
	if err != nil {
		return nil, err
	}
	return observeInstances(vms, observeCompute), nil
}

func (s computeStrategy) Delete(ctx context.Context, id string) error {
	return s.fulfillment.DeleteComputeInstance(ctx, id)
}
