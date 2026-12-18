/*
Purpose: Present reviewed operation feedback across workload and cluster navigation.
Used by: The app header and result dialog.
Responsibilities: Recover native results and distinguish acceptance, rejection, staleness and uncertainty.
Important: Refreshing results or targets never calls Execute.
*/
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { message } from "../connections/api";
import { Modal } from "../ui/ReviewDialog";
import { isResourceKind, type ResourceRef } from "../workloads/model";
import {
  executeNode,
  executeProjectRequest,
  executeRoute,
  executeBuildAction,
  executeOperator,
  cancelDrain,
  getOperationResult,
  checkDeleteTarget,
  executeCreate,
  executeApply,
  inspectCreateName,
  executeDelete,
  executeEdit,
  executeRestart,
  executeRollback,
  executeScale,
  listOperationResults,
  type CreateObservation,
  type DeleteObservation,
  type CreatedResourceOpening,
  type OperationAction,
  type OperationResult,
} from "./api";

import { rollbackAcceptedText } from "./rollbackState";

const submissions = {
  "install-operator": (t: string, ack: string) => executeOperator("install-operator", t, ack),
  "approve-plan": (t: string, ack: string) => executeOperator("approve-plan", t, ack),
  "remove-subscription": (t: string, ack: string) => executeOperator("remove-subscription", t, ack),
  "remove-csv": (t: string, ack: string) => executeOperator("remove-csv", t, ack),

  "start-build": (t: string, ack: string) => executeBuildAction("start-build", t, ack),
  rebuild: (t: string, ack: string) => executeBuildAction("rebuild", t, ack),
  "cancel-build": (t: string, ack: string) => executeBuildAction("cancel-build", t, ack),

  "create-route": (t: string, a: string) => executeRoute("create-route", t, a),
  "edit-route": (t: string, a: string) => executeRoute("edit-route", t, a),
  "delete-route": (t: string, a: string) => executeRoute("delete-route", t, a),
  node: executeNode,
  "request-project": executeProjectRequest,
  apply: executeApply,
  create: executeCreate,
  delete: executeDelete,
  edit: executeEdit,
  restart: executeRestart,
  rollback: executeRollback,
  scale: executeScale,
};
const actionLabel: Record<string, string> = {
  "request-project": "Request project",
  "create-route": "Create Route",
  "edit-route": "Edit Route",
  "delete-route": "Delete Route",
  apply: "Apply configuration",
  create: "Create resource",
  delete: "Delete",
  edit: "Edit YAML",
  restart: "Restart",
  rollback: "Roll back",
  scale: "Scale",
};

export function useOperationResults(onResult: (result: Pick<OperationResult, "resource" | "state" | "action" | "edit">) => void) {
  const [results, setResults] = useState<OperationResult[]>([]);
  const [pending, setPending] = useState(0);
  const [error, setError] = useState("");
  const query = useRef(0);
  const acceptedMutations = useRef(new Set<string>());
  const onFinish = useRef(onResult);
  onFinish.current = onResult;
  const reportAcceptedMutation = useCallback((result: OperationResult) => {
    const seen = acceptedMutations.current;
    if ((result.action === "node" ? !result.finishedAt : result.state !== "accepted") || seen.has(result.operationID)) return;
    seen.add(result.operationID);
    if (seen.size > 128) {
      const oldest = seen.values().next().value;
      if (oldest !== undefined) seen.delete(oldest);
    }
    onFinish.current(result);
  }, []);
  const refresh = useCallback(() => {
    const request = ++query.current;
    void listOperationResults().then(
      (rows) => {
        if (request !== query.current) return;
        const next = rows ?? [];
        for (const row of next) {
          if (
            row.action === "scale" ||
            row.action === "restart" ||
            row.action === "node" ||
            row.action === "delete" ||
            row.action === "edit" ||
            row.action === "rollback" ||
            row.action === "apply"
          )
            reportAcceptedMutation(row);
        }
        setResults(next);
      },
      () => {
        if (request === query.current) setError("Operation results could not be read. Refresh results to check again.");
      },
    );
  }, [reportAcceptedMutation]);
  const tracking = pending > 0 || results.some((row) => row.state === "executing");
  useEffect(() => {
    refresh();
    if (!tracking) return;
    const timer = window.setInterval(refresh, 1000);
    return () => window.clearInterval(timer);
  }, [refresh, tracking]);
  const submit = (action: OperationAction, token: string, acknowledgement: string, releaseDeletion?: (recoverable: boolean) => void) => {
    setError("");
    setPending((count) => count + 1);
    const execute = submissions[action];
    return execute(token, acknowledgement)
      .then(
        (result) => {
          if (
            (action === "scale" ||
              action === "restart" ||
              action === "delete" ||
              action === "edit" ||
              action === "rollback" ||
              action === "apply") &&
            "action" in result
          )
            reportAcceptedMutation(result);
          else onFinish.current({ ...result, action });
          releaseDeletion?.(false);
          return result;
        },
        (failure) => {
          releaseDeletion?.(true);
          setError(message(failure) + " Check Operation results for a recorded outcome.");
        },
      )
      .finally(() => {
        refresh();
        setPending((count) => count - 1);
      });
  };
  return { results, pending, error, refresh, submit, reportAcceptedMutation };
}

const outcomes: Record<string, string> = {
  executing: "Submitting",
  accepted: "Accepted by Kubernetes",
  stale: "Target changed",
  rejected: "Rejected",
  "cancelled-before-send": "Cancelled before submission",
  unknown: "Outcome unknown",
};
export function OperationResults({
  selectedID,
  helmSelected,
  results,
  pending,
  error,
  onClose,
  onRefresh,
  onTarget,
  canOpen,
  children,
}: {
  children?: ReactNode;
  selectedID?: string;
  helmSelected?: boolean;
  results: OperationResult[];
  pending: number;
  error: string;
  onClose: () => void;
  onRefresh: () => void;
  onTarget: (ref: ResourceRef, created?: CreatedResourceOpening) => void;
  canOpen: (ref: ResourceRef) => boolean;
}) {
  const visible = selectedID ? results.filter((row) => row.operationID === selectedID) : results;
  return (
    <Modal title="Operation results" onCancel={onClose}>
      <button onClick={onRefresh}>Refresh results</button>
      {pending > 0 && (
        <p role="status">
          {pending} operation submission{pending === 1 ? "" : "s"} pending.
        </p>
      )}
      {error && <p role="alert">{error}</p>}
      {!selectedID && !results.length && !pending && <p>No operation results in this app session.</p>}
      {selectedID && !helmSelected && !visible.length && <p role="status">The original result is unavailable. Refresh to check again.</p>}
      {visible.map((row) => (
        <section key={row.operationID} className="scale-result">
          <h3>
            {row.node?.action ?? actionLabel[row.action] ?? row.action} · {outcomes[row.state] ?? row.state}
          </h3>
          {row.node && <NodeResult row={row} />}
          <p className="frozen-target">
            {row.cluster} / {row.resource.namespace || "Cluster scope"} / {row.resource.kind} / {row.resource.name}
          </p>
          {row.scale && (
            <>
              <p>
                Desired replicas before review: {row.scale.before}. Requested: {row.scale.requested}.
                {row.scale.reported != null && ` API reported: ${row.scale.reported}.`}
              </p>
              {row.state === "accepted" && <p>Pod readiness and whether the count persists are separate from API acceptance.</p>}
            </>
          )}
          {row.restart && (
            <>
              <p>
                Requested annotation <code>{row.restart.requestedAt}</code>
              </p>
              {row.restart.responseDiffers && <p className="warning">The server response differs from the reviewed spec.</p>}
              {row.state === "accepted" && <p>Kubernetes accepted the template patch. Pod replacement and readiness are separate.</p>}
            </>
          )}
          {row.rollback && (
            <>
              <p>
                Revision {row.rollback.revision} · {row.rollback.sourceName}
              </p>
              {row.state === "accepted" && <p>{rollbackAcceptedText}</p>}
            </>
          )}
          {row.delete && (
            <>
              <p>
                {row.delete.propagation} propagation · {row.delete.gracePolicy} grace
              </p>
              {row.state === "accepted" && <p>Kubernetes accepted deletion. The workload and its dependents may still be present.</p>}
            </>
          )}
          {row.action === "request-project" && row.resource.uid && (
            <p>
              Returned Project UID {row.resource.uid} · version {row.create?.resourceVersion}
            </p>
          )}
          {row.create && row.state === "accepted" && <p>Kubernetes created this resource. Opening it requires read permission.</p>}
          {row.apply && (
            <p>
              Field manager: <code>{row.apply.manager}</code>
              {row.apply.force ? " · Takeover requested" : ""}.
            </p>
          )}
          {row.installedCSV && (
            <p>
              Installed CSV {row.installedCSV.name} · {row.installedCSV.uid}. Its removal needs a separate review.
            </p>
          )}
          {row.returnedBuild && (
            <p>
              Returned Build {row.returnedBuild.namespace}/{row.returnedBuild.name} · UID {row.returnedBuild.uid}. Refresh Builds to observe
              its phase.
            </p>
          )}
          {row.problem?.message && <p>{row.problem.message}</p>}
          <time dateTime={row.finishedAt ?? row.startedAt}>{new Date(row.finishedAt ?? row.startedAt).toLocaleTimeString()}</time>{" "}
          {row.action === "request-project" ? (
            (row.state === "accepted" || row.state === "unknown") && (
              <TargetCheck create operationID={row.operationID} canCheck={canOpen(row.resource)} />
            )
          ) : row.delete ? (
            row.finishedAt && <TargetCheck operationID={row.operationID} canCheck={canOpen(row.resource)} />
          ) : row.create && row.state !== "accepted" ? (
            row.finishedAt &&
            row.state === "unknown" && <TargetCheck create operationID={row.operationID} canCheck={canOpen(row.resource)} />
          ) : (
            <button
              disabled={!canOpen(row.resource) || (!!row.edit && !isResourceKind(row.resource.kind)) || (!!row.create && !row.resource.uid)}
              onClick={() => {
                onTarget(
                  row.resource,
                  row.apply
                    ? { target: row.apply.target, operationID: row.operationID, action: "apply" }
                    : row.create
                      ? { target: row.create.target, operationID: row.operationID }
                      : undefined,
                );
                onClose();
              }}
            >
              {row.create ? "Open resource" : row.rollback ? "Check workload" : "Open target / refresh"}
            </button>
          )}
        </section>
      ))}
      {(!selectedID || helmSelected) && children}
    </Modal>
  );
}

const observationText: Record<string, string> = {
  forbidden: "Access denied. The original target could still exist.",
  present: "The original resource is present.",
  terminating: "The original resource is terminating.",
  absent: "The original resource is absent. Dependents may still be present.",
  replaced: "An object with a different UID now uses this name.",
  unavailable: "Target status is unavailable.",
};

const createObservationText: Record<string, string> = {
  verified: "The named Project matches the UID returned at submission.",
  replaced: "A different UID now uses this name.",
  present: "An object currently uses this name. Its presence does not establish what this create request did.",
  absent: "No object currently uses this name. The create outcome remains unknown.",
  unavailable: "The name could not be inspected. The create outcome remains unknown.",
};

function TargetCheck({ operationID, canCheck, create = false }: { operationID: string; canCheck: boolean; create?: boolean }) {
  const [observation, setObservation] = useState<DeleteObservation | CreateObservation>();
  const [error, setError] = useState("");
  const [checking, setChecking] = useState(false);
  const active = useRef<{ cancel: () => void } | null>(null);
  useLayoutEffect(
    () => () => {
      const request = active.current;
      active.current = null;
      request?.cancel();
    },
    [],
  );
  function check() {
    if (active.current || !canCheck) return;
    const request = create ? inspectCreateName(operationID) : checkDeleteTarget(operationID);
    active.current = request;
    setChecking(true);
    setError("");
    void request.promise.then(
      (value) => {
        if (active.current !== request) return;
        active.current = null;
        setChecking(false);
        setObservation(value);
      },
      (failure) => {
        if (active.current !== request) return;
        active.current = null;
        setChecking(false);
        setError(message(failure));
      },
    );
  }
  return (
    <>
      <button onClick={check} disabled={checking || !canCheck}>
        {create ? "Inspect name" : "Check target"}
      </button>
      {checking && <p role="status">Checking the original target…</p>}
      {error && <p role="alert">{error}</p>}
      {observation && (
        <p role="status">
          {(create ? createObservationText : observationText)[observation.state]}{" "}
          <time dateTime={observation.checkedAt}>{new Date(observation.checkedAt).toLocaleTimeString()}</time>
        </p>
      )}
    </>
  );
}

function NodeResult({ row }: { row: OperationResult }) {
  const [open, setOpen] = useState(false),
    [detail, setDetail] = useState<OperationResult>(),
    [error, setError] = useState("");
  useEffect(() => {
    if (!open) return;
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    async function load() {
      try {
        const next = await getOperationResult(row.operationID);
        if (active) {
          setDetail(next);
          setError("");
          if (!next.finishedAt) timer = setTimeout(load, 1000);
        }
      } catch {
        if (active) setError("Detailed progress is unavailable or expired.");
      }
    }
    void load();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [open, row.operationID]);
  const progress = detail?.node ?? row.node;
  return (
    <>
      <p>
        Observed scheduling: {row.node?.cordoned == null ? "unknown" : row.node.cordoned ? "cordoned" : "uncordoned"}. {row.node?.reason}
      </p>
      <p>
        {Object.entries(row.node?.counts ?? {})
          .map(([k, v]) => k + " " + v)
          .join(" · ")}
      </p>
      {row.node?.action === "drain" && (
        <>
          <button onClick={() => setOpen(!open)} aria-expanded={open}>
            Pod progress
          </button>
          {!row.finishedAt && (
            <button onClick={() => void cancelDrain(row.operationID).catch(() => setError("Cancellation could not be sent."))}>
              Cancel drain
            </button>
          )}
          {open && progress?.detailsExpired && <p>Detailed Pod progress expired. Counts remain available.</p>}
          {open && (
            <ul>
              {progress?.rows?.map((r) => (
                <li key={r.uid}>
                  {r.namespace}/{r.name} · {r.state} · {r.reason}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </>
  );
}
