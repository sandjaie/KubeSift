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
import { HelmActionDialog } from "../helm/HelmActionDialog";
import { listHelm } from "../helm/api";
import type { HelmAction } from "../helm/managementState";
import type { RecordRef } from "../../bindings/internal/helmreader/models";
import { ProjectAction } from "../openshift/ProjectsWorkspace";
import { BuildReview } from "../openshift/BuildControls";
import { OperatorReview } from "../openshift/OperatorControls";
import { RouteAction } from "../openshift/RouteAction";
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
  const workflow = { adapter, close: cancel, submit: (_action: string, token: string, ack: string) => confirm(token, ack) };
  if (seed.action === "request-project" || seed.action === "delete-project") {
    return (
      <ProjectAction
        {...workflow}
        mode={seed.action === "delete-project" ? "delete" : "request-project"}
        connection={resource.connection}
        project={seed.project ?? undefined}
        fixedName={resource.name}
      />
    );
  }
  if (seed.query && seed.workflow && (seed.action === "start-build" || seed.action === "rebuild" || seed.action === "cancel-build")) {
    return <BuildReview {...workflow} action={seed.action} target={seed.query} item={seed.workflow} />;
  }
  if (
    seed.query &&
    (seed.action === "install-operator" ||
      seed.action === "approve-plan" ||
      seed.action === "remove-subscription" ||
      seed.action === "remove-csv")
  ) {
    return (
      <OperatorReview
        {...workflow}
        action={seed.action}
        target={seed.query}
        item={seed.workflow ?? undefined}
        removalID={seed.removalID ?? ""}
      />
    );
  }
  if (seed.query && (seed.action === "create-route" || seed.action === "edit-route" || seed.action === "delete-route")) {
    return <RouteAction {...workflow} action={seed.action} target={seed.query} item={seed.workflow ?? undefined} />;
  }
  const helm = helmActions[seed.action];
  if (helm)
    return (
      <ReleaseReview
        action={helm}
        resource={resource}
        cluster={cluster}
        adapter={adapter}
        onClose={cancel}
        onConfirm={(token) => confirm(token, "")}
      />
    );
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

const helmActions: Record<string, HelmAction | undefined> = {
  "helm-install": "install",
  "helm-upgrade": "upgrade",
  "helm-rollback": "rollback",
  "helm-uninstall": "uninstall",
};

function ReleaseReview({
  action,
  resource,
  cluster,
  adapter,
  onClose,
  onConfirm,
}: {
  action: HelmAction;
  resource: ActionSeed["resource"];
  cluster: string;
  adapter: ReturnType<typeof reviewAdapter>;
  onClose: () => void;
  onConfirm: (token: string) => void;
}) {
  const [driver, setDriver] = useState("secret");
  const [selected, setSelected] = useState(false);
  const [revision, setRevision] = useState<RecordRef>();
  const [error, setError] = useState("");
  const target = useMemo(
    () => ({ connection: resource.connection, namespace: resource.namespace, releaseName: resource.name, driver }),
    [resource, driver],
  );
  useEffect(() => {
    if (!selected || action === "install") return;
    let active = true;
    const request = listHelm({ scope: target, snapshotID: "", page: 0 });
    void request.promise.then(
      (page) => {
        if (!active) return;
        const row = page.items?.find((v) => v.record.releaseName === target.releaseName);
        if (row && !row.problem) setRevision(row.record);
        else setError("The requested release could not be verified in this storage driver.");
      },
      (e) => {
        if (active) setError(message(e));
      },
    );
    return () => {
      active = false;
      request.cancel();
    };
  }, [action, target, selected]);
  if (selected && (action === "install" || revision)) {
    return (
      <HelmActionDialog
        valid
        contextLabel={cluster}
        action={action}
        target={target}
        revision={revision}
        adapter={adapter}
        onClose={onClose}
        onConfirm={onConfirm}
      />
    );
  }
  return (
    <Modal title="Select Helm storage" onCancel={onClose}>
      <p className="frozen-target">
        {cluster} / {target.namespace} / {target.releaseName}
      </p>
      <label>
        Storage driver{" "}
        <select
          value={driver}
          disabled={selected && !error}
          onChange={(e) => {
            setSelected(false);
            setError("");
            setDriver(e.target.value);
          }}
        >
          <option value="secret">Secret</option>
          <option value="configmap">ConfigMap</option>
        </select>
      </label>
      {error && <p role="alert">{error}</p>}
      <button disabled={selected} onClick={() => setSelected(true)}>
        Review release
      </button>
    </Modal>
  );
}
