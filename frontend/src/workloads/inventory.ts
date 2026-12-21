/*
Purpose: Dispatch one inventory page to its native resource reader.
Used by: The workspace and explicit multi-namespace browsing.
Responsibilities: Keep resource selection and request cancellation consistent.
Important: Each page is scoped to one connection generation and namespace.
*/
import type { ConnectionRef } from "../bridge";
import { readRequest, workloadAPI as api } from "./api";
import { isWorkloadKind, type ResourceKind, type KindState } from "./model";
import { isConfigurationKind } from "../configuration/model";
import { isAccessControlKind } from "../access-control/model";
import { isStorageKind } from "../storage/model";
import { isAvailabilityKind } from "../availability/model";
import { isClusterKind } from "../cluster/model";

export function readInventory(connection: ConnectionRef, namespace: string, kind: Exclude<ResourceKind, "APIResources">, cursor: string) {
  return readRequest<NonNullable<KindState["page"]>>((id) => {
    const req = { connection, namespace, kind, cursor };
    if (kind === "Event") return api.ReadEventInventory(id, req);
    if (isClusterKind(kind)) return api.ReadClusterResources(id, req);
    if (isWorkloadKind(kind)) return api.ReadWorkloads(id, req);
    if (isAvailabilityKind(kind)) return api.ReadAvailability(id, req);
    if (isStorageKind(kind)) return api.ReadStorage(id, req);
    if (isAccessControlKind(kind)) return api.ReadAccessControl(id, req);
    return isConfigurationKind(kind) ? api.ReadConfiguration(id, req) : api.ReadNetworking(id, req);
  });
}
