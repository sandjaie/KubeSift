/*
Purpose: Verify local scope decisions.
Used by: KubeSift Ask AI.
Responsibilities: Match exact tabs and avoid accidental context changes.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { test, expect } from "vitest";
import { sameTarget, sameScope } from "./turn";
test("same label in another source is a different workspace", () => {
  const a = { general: false, cluster: { context: "same", sourceID: "a", snapshotID: "one" } };
  expect(sameTarget(a, { ...a, cluster: { ...a.cluster, sourceID: "b" } })).toBe(false);
  expect(sameScope(undefined, undefined)).toBe(true);
});
