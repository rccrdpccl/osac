/*
Copyright (c) 2025 Red Hat Inc.

Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with the
License. You may obtain a copy of the License at

  http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
"AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
language governing permissions and limitations under the License.
*/

package servers

import (
	"context"

	grpccodes "google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	privatev1 "github.com/osac-project/osac/proto/gen/osac/private/v1"
)

func (s *PrivateClustersServer) prepareUpdatedNodeSetHardware(ctx context.Context, name string,
	existing, nodeSet *privatev1.ClusterNodeSet, mask *fieldmaskpb.FieldMask, sizeOnlyNodeSets bool) error {
	if existing == nil {
		if sizeOnlyNodeSets {
			return grpcstatus.Errorf(grpccodes.InvalidArgument,
				"node_sets.%s cannot be added with a size-only update", name)
		}
		if ref := nodeSet.GetComputeInstanceType(); ref != nil {
			return s.validateComputeNodeType(ctx, name, ref)
		}
		return s.validateNewBareMetalNodeType(ctx, name, nodeSet.GetBaremetalInstanceType())
	}

	if stored := existing.GetComputeInstanceType(); stored != nil {
		requested := nodeSet.GetComputeInstanceType()
		if sizeOnlyNodeSets && requested == nil {
			requested = stored
		}
		if nodeSet.HasBaremetalInstanceType() || refKey(requested) != refKey(stored) {
			return grpcstatus.Errorf(grpccodes.InvalidArgument, "cannot change compute_instance_type for node set %q", name)
		}
		nodeSet.SetComputeInstanceType(cloneMessage(stored))
		return nil
	}
	if nodeSet.HasComputeInstanceType() {
		return grpcstatus.Errorf(grpccodes.InvalidArgument, "cannot change backend of node set %q", name)
	}

	existingKey := refKey(existing.GetBaremetalInstanceType())
	updatedKey := refKey(nodeSet.GetBaremetalInstanceType())
	if updatedKey != "" && updatedKey != existingKey {
		return grpcstatus.Errorf(grpccodes.InvalidArgument,
			"cannot change baremetal_instance_type for node set '%s' from '%s' to '%s': baremetal_instance_type is immutable",
			name, existingKey, updatedKey)
	}
	if updatedKey == existingKey || (s.isUpdatingOnlySizes(mask) && updatedKey == "") {
		// Keep the stored hardware reference when unchanged. Size-only masks
		// also need the stored fabric interface.
		nodeSet.SetBaremetalInstanceType(cloneMessage(existing.GetBaremetalInstanceType()))
		if sizeOnlyNodeSets {
			nodeSet.SetFabricInterface(existing.GetFabricInterface())
		}
	}
	return nil
}

func (s *PrivateClustersServer) validateNewBareMetalNodeType(ctx context.Context, name string, ref *privatev1.BareMetalInstanceTypeReference) error {
	if refKey(ref) == "" {
		return nil
	}
	kind := "node_sets." + name + ".baremetal_instance_type"
	resolved, err := getReferenceResource(ctx, s.bareMetalInstanceTypesDao, ref.GetId())
	if err != nil {
		return resourceLookupError(err, kind, ref.GetId(), "", grpccodes.InvalidArgument)
	}
	return validateResourceNotDeleted(kind, refKey(ref), "", resolved.GetMetadata())
}

func (s *PrivateClustersServer) validateComputeNodeType(ctx context.Context, name string, ref *privatev1.InstanceTypeReference) error {
	source := " in node_sets." + name + ".compute_instance_type"
	// Serialize admission with type deletion until the referencing cluster is stored.
	resolved, err := getShareLockedReferenceResource(ctx, s.instanceTypesDao, ref.GetId())
	if err != nil {
		return resourceLookupError(err, "instance type", ref.GetId(), source, grpccodes.InvalidArgument)
	}
	_, err = validateResolvedInstanceType(resolved, ref.GetId(), source)
	return err
}
