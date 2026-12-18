/*
Purpose: Own one native review independently of the chat layout.
Used by: The application workspace when an engineer selects Review change.
Responsibilities: Load the bound target, reuse manual dialogs and refresh Results.
Important: Only the native confirm callback can consume a handle. Never retry submission.
*/
import { useEffect, useMemo, useRef, useState } from "react";
import type { PlanKey } from "../../bindings/internal/ai/models";
import type { ActionSeed } from "../../bindings/internal/desktop/models";
import type { WorkloadController } from "../workloads/useWorkloads";
import type { OperationResult } from "../operations/api";
import type { RolloutHistoryPage } from "../availability/model";
import { ControllerRevisions } from "../availability/ControllerRevisions";
import { message } from "../connections/api";
import { CreateDialog } from "../operations/CreateDialog";
import { EditDialog } from "../operations/EditDialog";
import { ApplyResponseDialog } from "../operations/ApplyDialog";
import { fixedEditTarget, sameEditTarget } from "../operations/editState";
import type { ApplyObservation } from "../operations/applyState";
import { NodeActionDialog } from "../operations/NodeActionDialog";
import { ScaleDialog } from "../operations/ScaleDialog";
import { RestartDialog } from "../operations/RestartDialog";
import { DeleteDialog } from "../operations/DeleteDialog";
import { Modal } from "../ui/ReviewDialog";
import { workloadAPI, readRequest } from "../workloads/api";
import { api } from "./api";
import { reviewAdapter } from "./reviewAdapter";

type ActionReviewProps = {
  step: PlanKey;
  cluster: string;
  onClose: () => void;
  onResult: () => void;
  suspended?: boolean;
  onSuspend?: () => void;
  onSubmit?: () => void;
  holdDeletion?: WorkloadController["holdDeletionSelection"];
  onAccepted?: (result: OperationResult) => void;
};

export function ActionReview({
  step,
  cluster,
  onClose,
  onResult,
  holdDeletion,
  onAccepted,
  suspended = false,
  onSuspend,
  onSubmit,
}: ActionReviewProps) {
  const [response, setResponse] = useState<ApplyObservation>();
  const [unresolved, setUnresolved] = useState<string>();
  const [reveal, setReveal] = useState(false);
  const [seed, setSeed] = useState<ActionSeed>();
  const [error, setError] = useState("");
  const [history, setHistory] = useState<RolloutHistoryPage>();
  const [cursor, setCursor] = useState("");
  const submitted = useRef(false);
  const adapter = useMemo(() => reviewAdapter(step), [step]);
  useEffect(() => {
    let active = true;
    void api.OpenAction(step).then(
      (v) => {
        if (active) setSeed(v);
      },
      (e) => {
        if (active) setError(message(e));
      },
    );
    return () => {
      active = false;
    };
  }, [step]);
  useEffect(() => {
    if (seed?.action !== "rollback") return;
    let active = true;
    const request = readRequest((id) => workloadAPI.ReadRolloutHistory(id, { resource: seed.resource, cursor }));
    void request.promise.then(
      (data) => {
        if (active) setHistory(data);
      },
      (e) => {
        if (active) setError(message(e));
      },
    );
    return () => {
      active = false;
      request.cancel();
    };
  }, [seed, cursor]);
  function cancel() {
    if (submitted.current) return;
    void api.DismissAction(step, false).catch(() => {});
    onClose();
  }
  const [submitting, setSubmitting] = useState(false);
  function confirm(handle: string, ack: string, reviewed?: string, localDraft?: string) {
    if (submitted.current || !handle) return;
    submitted.current = true;
    onSubmit?.();
    const release = seed?.action === "delete" ? holdDeletion?.(seed.resource) : undefined;
    setSubmitting(true);
    void api
      .ConfirmAction(step, handle, ack)
      .then(
        ({ operation, apply }) => {
          if (apply) {
            onAccepted?.(apply);
            if (apply.state === "accepted" && apply.responseChanged && reviewed !== undefined) {
              if (seed && sameEditTarget(fixedEditTarget(seed.resource), fixedEditTarget(apply.resource))) {
                setResponse({ before: apply.observedYAML ? reviewed : "", observed: apply.observedYAML || undefined });
                return;
              }
            }
          }
          if (operation) onAccepted?.(operation);
          if (localDraft !== undefined && (apply ?? operation)?.state !== "accepted") {
            setUnresolved(localDraft);
            return;
          }
          release?.(false);
          onClose();
        },
        () => {
          release?.(true);
          if (localDraft !== undefined) {
            setUnresolved(localDraft);
            return;
          }
          setError("Confirmation could not be verified. Check Results before requesting another change.");
        },
      )
      .finally(onResult);
  }
  function execute(review: { token: string }, ack: string) {
    confirm(review.token, ack);
  }
  if (suspended && (error || !seed || submitting)) return null;
  if (response) return <ApplyResponseDialog observation={response} onClose={onClose} />;
  if (unresolved !== undefined && seed)
    return (
      <Modal title="Submitted YAML" onCancel={onClose} closeLabel="Close draft">
        <p className="frozen-target">
          {cluster} / {seed.resource.namespace || "Cluster scope"} / {seed.resource.kind} / {seed.resource.name}
        </p>
        <p>
          Acceptance was not confirmed. Check Operation results and the current resource before requesting another change. Closing discards
          this local copy.
        </p>
        <textarea readOnly aria-label="Submitted YAML" className="yaml-view edit-source" value={unresolved} spellCheck={false} />
      </Modal>
    );
  if (error || !seed || submitting) {
    return (
      <Modal title="Review change" onCancel={submitted.current ? onClose : cancel} closeLabel={submitted.current ? "Close" : "Cancel"}>
        {error ? (
          <p role="alert">{error}</p>
        ) : (
          <p role="status">
            {submitting ? "Submitting the confirmed change. Check Results for the outcome." : "Checking the original target…"}
          </p>
        )}
      </Modal>
    );
  }
  const { resource } = seed;
  const editor = {
    adapter,
    context: cluster,
    connection: resource.connection,
    suspended,
    onSuspend: onSuspend ?? cancel,
    closing: false,
    replacing: false,
    onCancelClose: () => {},
    onClose: cancel,
  };
  if (seed.action === "create") {
    return (
      <CreateDialog
        {...editor}
        destination={{
          mode: "create",
          tab: step.threadID,
          id: step.stepID,
          connection: resource.connection,
          namespace: resource.namespace,
        }}
        onConfirm={(token, text) => confirm(token, "", undefined, text)}
      />
    );
  }
  if (seed.action === "edit" || seed.action === "apply") {
    if (resource.kind === "Secret" && resource.apiVersion === "v1" && !reveal) {
      if (suspended) return null;
      return (
        <Modal title="Reveal YAML" onCancel={cancel}>
          <p className="frozen-target">
            {cluster} / {resource.namespace} / Secret / {resource.name}
          </p>
          <p>Secret values will be visible in the local editor. Sift will not receive them.</p>
          <button onClick={() => setReveal(true)}>Reveal YAML locally</button>
        </Modal>
      );
    }
    return (
      <EditDialog
        {...editor}
        apply={seed.action === "apply"}
        target={fixedEditTarget(resource)}
        reveal={false}
        onConfirm={(token, _draft, server, text) => confirm(token, "", server, text)}
      />
    );
  }
  const source = {
    resource: seed.resource,
    resourceVersion: seed.version,
    job: null,
    objectJSON: JSON.stringify({ spec: { replicas: seed.desired } }),
    fetchedAt: "",
  };
  const props = { source, cluster, adapter, onDismiss: cancel, onExecute: execute };
  switch (seed.action) {
    case "cordon":
    case "uncordon":
    case "drain":
      return <NodeActionDialog {...props} action={seed.action} onExecute={confirm} />;
    case "scale":
      return <ScaleDialog {...props} suggested={seed.replicas ?? undefined} />;
    case "restart":
      return <RestartDialog {...props} />;
    case "delete":
      return <DeleteDialog {...props} />;
    case "rollback":
      return (
        <Modal title="Select a retained revision" onCancel={cancel}>
          <p className="frozen-target">
            {cluster} / {seed.resource.namespace} / {seed.resource.kind} / {seed.resource.name}
          </p>
          {seed.revision && <p>Suggested revision {seed.revision}</p>}
          {history ? (
            <ControllerRevisions
              key={cursor}
              data={history}
              resource={seed.resource}
              context={cluster}
              canReview
              adapter={adapter}
              onNext={(next) => {
                setHistory(undefined);
                setCursor(next);
              }}
              onConfirm={(token) => confirm(token, "")}
            />
          ) : (
            <p role="status">Reading owned revisions…</p>
          )}
        </Modal>
      );
    default:
      return (
        <Modal title="Review unavailable" onCancel={cancel}>
          This change is unavailable for this target.
        </Modal>
      );
  }
}
