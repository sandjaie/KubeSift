/*
Purpose: Share the committed configuration.
Used by: Workspace settings and cluster navigation.
Responsibilities: Refresh on source changes and serialize writes.
Important: Never publish an older read over a newer commit.
*/
import { useCallback, useEffect, useRef, useState } from "react";
import type { SourceResult } from "../connections/api";
import type { AIView } from "../../bindings/internal/desktop/models";
import type { Change } from "../../bindings/internal/ai/models";
import { api } from "./api";

export function failure(e: unknown) {
  const message = e instanceof Error ? e.message : typeof e === "string" ? e : "";
  return /^(Invalid provider|Enter a |Settings or sources changed|Key missing|Keychain unavailable|AI configuration unavailable|Credential rejected|Model listing|Rate limited|Catalog request|Invalid model catalog|Discovery timed out|Catalog unreachable|Reassign or disable|Make another profile)[a-zA-Z ,.-]+$/.test(
    message,
  )
    ? message
    : "Unable to complete this operation. Check your settings and retry.";
}
export function useAISettings(sources: SourceResult[]) {
  const [view, setView] = useState<AIView>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const generation = useRef(0),
    writing = useRef(false);
  const refresh = useCallback(async () => {
    const epoch = ++generation.current;
    setLoading(true);
    try {
      const next = await api.GetAISettings();
      if (epoch === generation.current) {
        setView(next);
        setError("");
      }
    } catch (e) {
      if (epoch === generation.current) {
        setError(failure(e));
        setView(undefined);
      }
    } finally {
      if (epoch === generation.current) setLoading(false);
    }
  }, []);
  useEffect(() => {
    void refresh();
    return () => {
      generation.current++;
    };
  }, [refresh, sources]);
  async function apply(fields: Partial<Change> & Pick<Change, "action">, base = view) {
    if (!base || writing.current || loading) return "Wait for settings to refresh and retry.";
    writing.current = true;
    setSaving(true);
    const epoch = ++generation.current;
    try {
      const next = await api.ApplyAIChange({
        target: { sourceID: "", snapshotID: "", context: "" },
        mode: "",
        draft: null,
        profileID: "",
        ...fields,
        expectedRevision: base.revision,
        sourceRevision: base.sourceRevision,
      });
      if (epoch === generation.current) setView(next);
      else await refresh();
      return "";
    } catch (e) {
      const message = failure(e);
      if (message.startsWith("Settings or sources changed")) await refresh();
      return message;
    } finally {
      writing.current = false;
      setSaving(false);
    }
  }
  return { sources, view, error, loading, saving, refresh, apply, discover: api.DiscoverAIModels, cancel: api.CancelAIDiscovery };
}
export type AIController = ReturnType<typeof useAISettings>;
