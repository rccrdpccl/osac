-- Copyright (c) 2026 Red Hat Inc.
-- SPDX-License-Identifier: Apache-2.0

-- Both worker types use the same creation-only attribution and cluster
-- deletion ordering. Reuse the checks installed by migration 125.
create or replace function owner_reference_source_tables(target_table text) returns text[] as $$
  select case when target_table = 'clusters' then array['bare_metal_instances', 'compute_instances'] end;
$$ language sql immutable;

create or replace function owner_reference_target_table(source_table text) returns text as $$
  select case when source_table = any(owner_reference_source_tables('clusters')) then 'clusters' end;
$$ language sql immutable;

create or replace function owner_reference_path(source_table text) returns text as $$
  select case when owner_reference_target_table(source_table) = 'clusters' then 'status.cluster' end;
$$ language sql immutable;

create or replace function owner_reference_set_once_paths(source_table text) returns text[] as $$
  select case when owner_reference_target_table(source_table) = 'clusters' then array['status.cluster', 'status.node_set'] end;
$$ language sql immutable;

create trigger check_owner_reference
  before insert or update on compute_instances
  for each row execute function check_owner_reference();

create index compute_instances_owner_reference on compute_instances
  (((data #> '{status,cluster}') ->> 'id'))
  where data #> '{status,cluster}' is not null;

-- Keep the SQL history contract in sync with the protobuf annotations.
create or replace function metering_tracked_fields(source_table text) returns jsonb as $$
  select case source_table
    when 'compute_instances' then $tracked$
      [
        {"path": "status.instance_type", "kind": "varies", "transition_time": "status.instance_type_transition_time"},
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.boot_disk.size_gib", "kind": "constant"},
        {"path": "spec.catalog_item", "kind": "constant"},
        {"path": "spec.disk_image", "kind": "constant"},
        {"path": "status.cluster", "kind": "fixed_once_set", "owner_resource": "Cluster"},
        {"path": "status.node_set", "kind": "fixed_once_set"}
      ]
    $tracked$::jsonb
    when 'clusters' then $tracked$
      [
        {"path": "spec.version", "kind": "varies", "transition_time": "status.version_transition_time"},
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.template", "kind": "constant"}
      ]
    $tracked$::jsonb
    when 'bare_metal_instances' then $tracked$
      [
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.catalog_item", "kind": "constant"},
        {"path": "spec.instance_type", "kind": "constant"},
        {"path": "status.cluster", "kind": "fixed_once_set", "owner_resource": "Cluster"},
        {"path": "status.node_set", "kind": "fixed_once_set"}
      ]
    $tracked$::jsonb
    when 'volumes' then $tracked$
      [
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.storage_tier", "kind": "constant"},
        {"path": "status.protocol", "kind": "constant"},
        {"path": "status.provisioned_size_gib", "kind": "fixed_once_set"},
        {"path": "status.vendor_volume_id", "kind": "fixed_once_set"}
      ]
    $tracked$::jsonb
    when 'external_ips' then $tracked$
      [
        {"path": "status.address", "kind": "fixed_once_set"},
        {"path": "status.attached", "kind": "varies", "transition_time": "status.attachment_transition_time"},
        {"path": "status.attribution", "kind": "varies", "transition_time": "status.attachment_transition_time"},
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.pool", "kind": "constant"}
      ]
    $tracked$::jsonb
    when 'nat_gateways' then $tracked$
      [
        {"path": "status.state", "kind": "varies", "transition_time": "status.state_transition_time"},
        {"path": "spec.external_ip", "kind": "constant"},
        {"path": "spec.virtual_network", "kind": "constant"}
      ]
    $tracked$::jsonb
  end;
$$ language sql immutable;
