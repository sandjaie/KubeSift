/*
Purpose: Route one native dialog through its Sift plan key.
Used by: ActionReview and the native action dialogs.
Responsibilities: Replace only preparation and revocation while preserving read cancellation.
Important: Confirmation is handled by the single review owner.
*/
import type { PlanKey } from "../../bindings/internal/ai/models";
import type { ActionInput, ActionPreview } from "../../bindings/internal/desktop/models";
import { readRequest } from "../workloads/api";
import { api } from "./api";

export function reviewAdapter(key: PlanKey) {
  function prepare<K extends keyof ActionPreview>(kind: K, input: ActionInput) {
    return readRequest(async (id) => {
      const value = (await api.PrepareAction(id, key, input))[kind];
      if (!value) throw new Error("The reviewed action changed.");
      return value;
    });
  }
  function open<K extends "edit" | "create" | "apply">(kind: K) {
    return readRequest(async (id) => {
      const draft = await api.OpenActionDraft(id, key);
      const value = draft[kind];
      if (!value) throw new Error("The requested draft is unavailable.");
      return { ...value, suggested: draft.suggested };
    });
  }
  return {
    open,
    prepareHelm: (helm: NonNullable<ActionInput["helm"]>) => prepare("helm", { helm }),
    readHelm: (handle: string, section: string, offset: number) =>
      readRequest((id) => api.ReadActionSection(id, key, handle, section, offset)),
    reviseHelm: (handle: string) => api.ReviseActionChart(key, handle),
    prepareProject: (project: NonNullable<ActionInput["project"]>) => prepare("project", { project }),
    prepareBuild: (build: NonNullable<ActionInput["build"]>) => prepare("workflow", { build }),
    prepareOperator: (operator: NonNullable<ActionInput["operator"]>) => prepare("workflow", { operator }),
    prepareRoute: (route: NonNullable<ActionInput["route"]>) => prepare("workflow", { route }),
    prepareNode: (node: NonNullable<ActionInput["node"]>) => prepare("node", { node }),
    prepareEdit: (edit: NonNullable<ActionInput["edit"]>) => prepare("edit", { edit }),
    prepareCreate: (create: NonNullable<ActionInput["create"]>) => prepare("create", { create }),
    prepareApply: (apply: NonNullable<ActionInput["apply"]>) => prepare("apply", { apply }),
    prepareScale: (scale: NonNullable<ActionInput["scale"]>) => prepare("scale", { scale }),
    prepareDelete: (input: NonNullable<ActionInput["delete"]>) => prepare("delete", { delete: input }),
    prepareRestart: (restart: NonNullable<ActionInput["restart"]>) => prepare("restart", { restart }),
    prepareRollback: (rollback: NonNullable<ActionInput["rollback"]>) => prepare("rollback", { rollback }),
    revoke: (token: string) => {
      void api.RevokeAction(key, token).catch(() => {});
    },
  };
}
export type ActionAdapter = ReturnType<typeof reviewAdapter>;
