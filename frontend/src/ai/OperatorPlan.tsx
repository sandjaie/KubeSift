/*
Purpose: Show the ordered native plan and the current decision in either chat layout.
Used by: Ask AI run activity and provider settings.
Responsibilities: Keep proposal text separate from native action and evidence states.
Important: Reviewing the plan never confirms a change.
*/
import { useState } from "react";
import { api } from "./api";
import type { PlanView } from "../../bindings/internal/ai/models";

export const responsibility =
  "AI can make mistakes. Review the target, proposed changes and possible impact before you approve. You are responsible for the operations you authorize.";

type OperatorPlanProps = {
  plan: PlanView;
  onReview?: () => void;
  onReject?: () => void;
  onContinue?: () => void;
  onResults?: (resultID?: string) => void;
  limits?: string;
};

export function OperatorPlan({ plan, onReview, onReject, onContinue, onResults, limits }: OperatorPlanProps) {
  const [missing, setMissing] = useState("");
  async function openResult(button: HTMLButtonElement) {
    const id = await api.ActionResultID(plan.key).catch(() => "");
    if (!button.isConnected) return;
    if (id) {
      setMissing("");
      onResults?.(id);
    } else setMissing(plan.key.stepID);
  }
  return (
    <section className="ai-confirm operator-plan" aria-label="Remediation plan">
      <strong>{plan.goal}</strong>
      <ol>
        {plan.steps?.map((step, i) => (
          <li key={i} aria-current={i === plan.current ? "step" : undefined}>
            <span>{step.summary}</span>
            <small>
              {step.state === "Planned" ? "Suggested · no action queued" : step.state}
              {step.effect && " · " + step.effect}
            </small>
            {i !== plan.current && step.reason && <small>{step.reason}</small>}
            {step.resultID && onResults && (
              <button className="chat-link" onClick={() => onResults(step.resultID)}>
                Results
              </button>
            )}
          </li>
        ))}
      </ol>
      {plan.outline?.length ? (
        <details>
          <summary>Suggested steps · no actions queued</summary>
          <ol>
            {plan.outline.map((step, i) => (
              <li key={i}>{step}</li>
            ))}
          </ol>
        </details>
      ) : null}
      {plan.action !== "scale" && (
        <strong>
          {plan.action} · {plan.target}
        </strong>
      )}
      {(plan.action !== "scale" || plan.canReview) && <p>{plan.reason}</p>}
      {plan.detail && (
        <p>
          {plan.detail} {plan.evidenceID && "[" + plan.evidenceID + "]"}
        </p>
      )}
      {plan.canReview && (
        <>
          {plan.action === "scale" && (
            <p>
              More replicas need additional resources. Fewer replicas can terminate Pods and reduce capacity. At zero, no replicas remain.
              Readiness is checked separately.
            </p>
          )}
          <small>{responsibility}</small>
          <small>Stop ends this turn. A submitted change can still finish in Operation results.</small>
          {!onReview && <small>Return to the original workspace and scope to review.</small>}
          <div className="ai-line">
            <button className="primary" disabled={!onReview} onClick={onReview}>
              Review change
            </button>
            {plan.canReject && (
              <button disabled={!onReject} onClick={onReject}>
                Reject
              </button>
            )}
          </div>
        </>
      )}
      {plan.canContinue && onContinue && (
        <>
          <small>Recheck the original result without repeating the change. {limits}</small>
          <button onClick={onContinue}>Continue</button>
        </>
      )}
      {(plan.state === "Submitting" || plan.state === "Check Results") && onResults && (
        <button className="chat-link" onClick={(event) => void openResult(event.currentTarget)}>
          Results
        </button>
      )}
      {missing && missing === plan.key.stepID && (
        <small role="status">The original result is not available yet. Check again shortly.</small>
      )}
    </section>
  );
}
