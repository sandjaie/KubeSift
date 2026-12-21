/*
Purpose: Compose the real cluster list, Settings and independently owned live tabs.
Used by: The production React entry point.
Responsibilities: Preserve appearance/layout and keep global navigation separate from connection targets.
Important: Startup loads local summaries only; development validation and synthetic fixtures are excluded.
*/
import { useCallback, useEffect, useRef, useState, type CSSProperties } from "react";
import { Events } from "@wailsio/runtime";
import { Service } from "../bindings/internal/desktop";
import { useConnections } from "./connections/useConnections";
import { ClusterList } from "./connections/ClusterList";
import { ConnectionControls } from "./connections/ConnectionControls";
import { api as connectionAPI, type CatalogEntry } from "./connections/api";
import { HelmSourcesSettings } from "./settings/HelmSourcesSettings";
import { SettingsPage } from "./settings/SettingsPage";
import { SourcesSettings } from "./settings/SourcesSettings";
import { TrustSettings } from "./settings/TrustSettings";
import { defaultPreferences, loadPreferences, savePreferences, type Preferences } from "./settings/preferences";
import { ClusterTabs } from "./workspace/ClusterTabs";
import { NamespaceControl } from "./workspace/NamespaceControl";
import { HelmWorkspace } from "./helm/HelmWorkspace";
import { useHelm } from "./helm/useHelm";
import { HelmActionDialog } from "./helm/HelmActionDialog";
import { helmManagementAPI } from "./helm/managementApi";
import { HelmOperationResults, useHelmOperationResults } from "./helm/HelmOperationResults";
import type { HelmAction } from "./helm/managementState";
import type { Target as HelmTarget } from "../bindings/internal/helmmanager/models";
import type { RecordRef } from "../bindings/internal/helmreader/models";
import { useProjects } from "./openshift/useProjects";
import { WorkflowWorkspace, destination, type Workflow } from "./openshift/WorkflowWorkspace";
import { ProjectsWorkspace } from "./openshift/ProjectsWorkspace";
import { Workspace } from "./workspace/Workspace";
import { CommandPalette } from "./workspace/CommandPalette";
import { commandForKey } from "./workspace/commands";
import { Modal } from "./ui/ReviewDialog";
import { ResizeHandle } from "./ui/ResizeHandle";
import brandIcon from "../../build/branding/kubesift.svg?url";
import { ActionReview } from "./ai/ActionReview";
import { InvestigationPanel } from "./ai/InvestigationPanel";
import { useLogSessions } from "./sessions/useLogSessions";
import { PodLogs } from "./sessions/PodLogs";
import { InteractiveSessions } from "./sessions/InteractiveSessions";
import { forwardStart, terminalStart, useInteractiveSessions } from "./sessions/useInteractiveSessions";
import { sameConnection } from "./sessions/interactiveState";
import { TerminalStart } from "./sessions/TerminalStart";
import { ForwardStart } from "./sessions/ForwardStart";
import { useWorkloads } from "./workloads/useWorkloads";
import type { ResourceDetail, ResourceRef } from "./workloads/model";
import { requestEditor, settleCreateEditor, type EditorSession, type EditorDestination } from "./operations/editState";
import { CreateDialog } from "./operations/CreateDialog";
import { ApplyResponseDialog } from "./operations/ApplyDialog";
import { applyEditorHidden, settleApplyEditor } from "./operations/applyState";
import { EditDialog } from "./operations/EditDialog";
import { listOperationResults, closeApply, closeEdit, type CreatedResourceOpening } from "./operations/api";
import { OperationResults, useOperationResults } from "./operations/OperationResults";
import { useAISettings } from "./ai/useAISettings";
import { AIProvidersSettings } from "./settings/AIProvidersSettings";
import { UnavailableAssignments, AssignmentDialog } from "./settings/ClusterAssignments";
import { general, useChat } from "./ai/useChat";
import "./styles.css";
type ChatMode = "hidden" | "sidebar" | "expanded";
export default function App() {
  const controller = useConnections();
  const logs = useLogSessions();
  const interactive = useInteractiveSessions();
  const [dockOpen, setDockOpen] = useState(false);
  const [dockSession, setDockSession] = useState("");
  const [startSession, setStartSession] = useState<{ kind: "terminal" | "forward"; data: ResourceDetail; tab: string; cluster: string }>();
  const { state } = controller;
  const [manageTarget, setManageTarget] = useState<CatalogEntry>();
  const aiSettings = useAISettings(state.sources);
  const [page, changePage] = useState<"clusters" | "workspace" | "settings">("clusters");
  const [chatMode, setChatMode] = useState<ChatMode>("hidden");
  const aiOpen = chatMode !== "hidden",
    expanded = chatMode === "expanded";
  function setPage(next: typeof page) {
    setChatMode((mode) => (mode === "expanded" ? "sidebar" : mode));
    changePage(next);
  }
  function hideChat() {
    setChatMode("hidden");
    aiButton.current?.focus();
  }
  const [collapsedResourceGroups, setCollapsedResourceGroups] = useState<string[]>([]);
  const [hiddenNavigation, setHiddenNavigation] = useState<Record<string, boolean>>({});
  const aiButton = useRef<HTMLButtonElement>(null);
  const [palette, setPalette] = useState(false);
  const [trustTarget, setTrustTarget] = useState<CatalogEntry | null>(null);
  const [preferences, setPreferences] = useState(defaultPreferences);
  const prefsRef = useRef(preferences);
  prefsRef.current = preferences;
  const [settingsError, setSettingsError] = useState("");
  const [saving, setSaving] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const queue = useRef(Promise.resolve());
  function persist(value: Preferences) {
    setPreferences(value);
    setSaving(true);
    queue.current = queue.current
      .then(() => savePreferences(value))
      .then(() => setSettingsError(""))
      .catch(() =>
        setSettingsError("Could not save preferences. Check the local configuration file and permissions; your choice is only in memory."),
      )
      .finally(() => setSaving(false));
  }
  function resize(field: "navigationWidth" | "aiWidth" | "dockHeight" | "detailWidthPercent" | "detailHeightPercent", value: number) {
    const next = { ...prefsRef.current, [field]: value };
    prefsRef.current = next;
    setPreferences(next);
  }
  function commitSize() {
    if (loaded && !settingsError) persist(prefsRef.current);
  }
  useEffect(() => {
    void loadPreferences()
      .then(setPreferences)
      .catch(() =>
        setSettingsError("Preferences could not be loaded. In-memory defaults are active; the existing file has not been overwritten."),
      )
      .finally(() => setLoaded(true));
  }, []);
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const apply = () => {
      document.documentElement.dataset.theme =
        preferences.appearance === "system" ? (media.matches ? "dark" : "light") : preferences.appearance;
    };
    apply();
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [preferences.appearance]);
  const [startupError, setStartupError] = useState("");
  useEffect(() => {
    void Service.Ping()
      .then(() => Service.FrontendReady())
      .catch(() => setStartupError("Desktop bridge unavailable"));
  }, []);
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (!expanded && commandForKey(event) === "palette") {
        event.preventDefault();
        setPalette(true);
      }
    };
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  }, [expanded]);
  const active = state.active ? state.tabs[state.active] : null;
  const [helmDestinations, setHelmDestinations] = useState<
    Record<string, { mode: "helm" | "resource" | "projects"; source?: string; projectKey?: string; workflow?: Workflow }>
  >({});
  const helmDestination = state.active ? helmDestinations[state.active] : undefined;
  const showingHelm = helmDestination?.mode === "helm";
  const helmNamespace = helmDestination?.source ?? active?.namespace ?? "default";
  const helmConnection = active?.view?.state === "connected" || active?.view?.state === "restricted" ? active.view.ref : undefined;
  const projectBrowser = useProjects(
    helmConnection,
    Object.values(state.tabs).map((t) => t.view?.ref),
  );
  const projectCaps = projectBrowser.inventory?.caps;
  const projectKey = JSON.stringify([state.active, helmConnection?.id, helmConnection?.generation]);
  const workflowResources = projectBrowser.workflows?.resources ?? [];
  const workflowNames = [...new Set(workflowResources.map(destination))];
  const workflow =
    !active?.projectUnavailable &&
    helmDestination?.projectKey === projectKey &&
    helmDestination?.workflow &&
    workflowNames.includes(helmDestination.workflow)
      ? helmDestination.workflow
      : undefined;
  function openWorkflow(name: string) {
    const tab = state.active;
    if (tab && workflowNames.includes(name as Workflow))
      setHelmDestinations((old) => ({ ...old, [tab]: { mode: "resource", projectKey, workflow: name as Workflow } }));
    setPage("workspace");
  }
  const showingProjects =
    ((helmDestination?.mode === "projects" && helmDestination?.projectKey === projectKey) || !!active?.projectUnavailable) &&
    !!projectCaps?.projects;
  const navigationEpoch = useRef(0);
  useEffect(() => {
    navigationEpoch.current++;
    return () => {
      navigationEpoch.current++;
    };
  }, [page, projectKey, showingProjects, showingHelm, workflow]);
  function openProjects() {
    const tab = state.active;
    if (tab) setHelmDestinations((old) => ({ ...old, [tab]: { mode: "projects", projectKey } }));
    setPage("workspace");
  }
  async function useProject(name: string, uid = "", current = () => true, onLost?: (error: string) => void) {
    if (!state.active) return;
    const epoch = ++navigationEpoch.current;
    if (
      await controller.selectNamespace(state.active, name, { uid, onLost, valid: () => current() && navigationEpoch.current === epoch })
    ) {
      leaveHelm(state.active);
      workloads.selectKind("Pod");
    }
  }
  const helm = useHelm(
    state.active ?? "",
    active?.projectUnavailable ? undefined : (helmConnection ?? undefined),
    helmNamespace,
    showingHelm && page === "workspace" && active?.namespace === helmNamespace,
  );
  useEffect(() => {
    if (!showingHelm || !helmDestination?.source || active?.namespace !== helmDestination.source || !state.active) return;
    const tab = state.active;
    setHelmDestinations((old) => ({ ...old, [tab]: { mode: "helm" } }));
  }, [showingHelm, helmDestination?.source, active?.namespace, state.active]);
  const workloads = useWorkloads(
    state.active ?? "",
    active?.projectUnavailable ? null : (active?.view?.ref ?? null),
    active?.namespace ?? "default",
    page === "workspace" && !showingHelm && !showingProjects && !workflow,
    (tab, namespace) => void controller.selectNamespace(tab, namespace),
    active?.projectUID,
  );
  const chatTarget =
    page === "workspace" && active
      ? { general: false, cluster: { sourceID: active.entry.sourceId, snapshotID: active.entry.snapshotId, context: active.entry.context } }
      : general;
  const showHints = !chatTarget.general && !showingHelm && !showingProjects && !workflow;
  const [visibleResource, setVisibleResource] = useState<{ resource: ResourceRef; plural: string }>();
  const onVisibleResource = useCallback(
    (resource?: ResourceRef, plural = "") => setVisibleResource(resource ? { resource, plural } : undefined),
    [],
  );
  const dedicated = showHints && workloads.kind !== "APIResources";
  const visible = showingHelm ? undefined : dedicated ? workloads.selection?.resource : visibleResource?.resource;
  const investigationScope =
    active &&
    helmConnection &&
    !chatTarget.general &&
    !active.projectUnavailable &&
    (!visible || sameConnection(visible.connection, helmConnection))
      ? {
          connection: helmConnection,
          namespace: showingHelm ? helmNamespace : active.namespace,
          projectUID: active.projectUID ?? "",
          selection: visible ?? null,
          selectionPlural: dedicated || !visible ? "" : (visibleResource?.plural ?? ""),
          clusterWide: false,
        }
      : undefined;
  const [logHint, setLogHint] = useState<{ resource: ResourceRef; name: string }>();
  const [historyHint, setHistoryHint] = useState<import("./metrics/HistoricalUsage").HistoryHint>();
  const inputHint = workloads.activeSection === "Logs" ? logHint : workloads.activeSection === "Overview" ? historyHint : undefined;
  const matchedHint =
    dedicated &&
    inputHint &&
    visible &&
    visible.kind === inputHint.resource.kind &&
    visible.apiVersion === inputHint.resource.apiVersion &&
    visible.uid === inputHint.resource.uid &&
    visible.name === inputHint.resource.name &&
    visible.namespace === inputHint.resource.namespace &&
    sameConnection(visible.connection, inputHint.resource.connection)
      ? inputHint
      : undefined;
  const chat = useChat(
    aiSettings,
    chatTarget,
    {
      target: chatTarget,
      screen: dedicated ? workloads.activeSection : "",
      kind: showHints ? workloads.kind : "",
    },
    investigationScope,
    matchedHint?.name,
    matchedHint && matchedHint === historyHint ? historyHint.window : "",
    !!helmConnection && !!active?.projectUnavailable,
  );
  const clusterScoped = showingProjects || (!workflow && !showingHelm && workloads.clusterScoped);
  function leaveHelm(tab: string) {
    setHelmDestinations((old) => {
      if (!old[tab]) return old;
      const next = { ...old };
      delete next[tab];
      return next;
    });
  }
  const [editor, setEditor] = useState<EditorSession<EditorDestination>>();
  const origin = editor && state.tabs[editor.tab];
  const inOriginWorkspace = !!editor && editor.tab === state.active && page === "workspace";
  const editorHidden =
    editor?.mode === "apply" ? applyEditorHidden(editor.suspended, !!origin, inOriginWorkspace) : !!editor?.suspended || !inOriginWorkspace;
  const originConnection =
    origin?.view?.state === "connected" || origin?.view?.state === "restricted" ? (origin.view.ref ?? undefined) : undefined;
  const operationResults = useOperationResults((result) => {
    if (result.state !== "accepted" && !(result.action === "node" && result.state !== "executing")) return;
    if (result.resource.kind === "Project") {
      if (result.action === "delete") {
        for (const [key, t] of Object.entries(state.tabs))
          if (t.projectUID === result.resource.uid && sameConnection(result.resource.connection, t.view?.ref)) {
            controller.commit({
              type: "projectLost",
              key,
              uid: result.resource.uid,
              epoch: t.epoch,
              error: "Project deletion accepted. Select a Project to continue.",
            });
          }
      }
      if (sameConnection(result.resource.connection, helmConnection)) projectBrowser.refresh();
      return;
    }
    workloads.refreshOperationTarget(result.resource, result.action === "delete");
  });
  function resumeEditor() {
    if (!editor || editor.submitting) return;
    if (state.tabs[editor.tab]) {
      controller.commit({ type: "focus", key: editor.tab });
      setPage("workspace");
    }
    setEditor({ ...editor, suspended: false });
  }
  const [resultsOpen, setResultsOpen] = useState<boolean | string>(false);
  const helmResults = useHelmOperationResults();
  const [helmAction, setHelmAction] = useState<{
    id: string;
    tab: string;
    action: HelmAction;
    target: HelmTarget;
    context: string;
    revision?: RecordRef;
  }>();
  const [openingHelmResult, setOpeningHelmResult] = useState<{ tab: string; target: HelmTarget }>();
  const helmActionValid =
    !!helmAction &&
    helmAction.tab === state.active &&
    page === "workspace" &&
    showingHelm &&
    !!helmConnection &&
    sameConnection(helmAction.target.connection, helmConnection) &&
    helmAction.target.namespace === helmNamespace &&
    helmAction.target.driver === helm.driver;
  useEffect(() => {
    if (helmAction && !helmActionValid) setHelmAction(undefined);
  }, [helmActionValid]);
  useEffect(() => {
    if (
      !openingHelmResult ||
      !helm.ready ||
      state.active !== openingHelmResult.tab ||
      helmNamespace !== openingHelmResult.target.namespace ||
      !helmConnection ||
      !sameConnection(helmConnection, openingHelmResult.target.connection)
    )
      return;
    helm.selectRelease(openingHelmResult.target.releaseName, openingHelmResult.target.driver === "configmap" ? "configmap" : "secret");
    setOpeningHelmResult(undefined);
  }, [openingHelmResult, helm.ready, state.active, helmNamespace, helmConnection]);
  const findHelmTab = (target: HelmTarget) =>
    Object.entries(state.tabs).find(([, tab]) => tab.view?.ref && sameConnection(tab.view.ref, target.connection))?.[0];
  function openHelmResult(target: HelmTarget) {
    const tab = findHelmTab(target);
    if (!tab) return;
    controller.commit({ type: "focus", key: tab });
    setPage("workspace");
    setHelmDestinations((old) => ({ ...old, [tab]: { mode: "helm", source: target.namespace } }));
    setOpeningHelmResult({ tab, target });
    void controller.selectNamespace(tab, target.namespace);
    setResultsOpen(false);
  }

  const [openingOperationTarget, setOpeningOperationTarget] = useState<{
    ref: ResourceRef;
    tab: string;
    created?: CreatedResourceOpening;
  } | null>(null);
  const operationConnectionKey = (ref: ResourceRef["connection"]) => JSON.stringify([ref.id, ref.generation]);
  const findOperationTab = (resource: ResourceRef) =>
    Object.entries(state.tabs).find(
      ([, tab]) => tab.view?.ref && operationConnectionKey(tab.view.ref) === operationConnectionKey(resource.connection),
    )?.[0];
  useEffect(() => {
    if (!openingOperationTarget || showingHelm || page !== "workspace" || state.active !== openingOperationTarget.tab || !workloads.ready)
      return;
    setOpeningOperationTarget(null);
    workloads.openOperationTarget(openingOperationTarget.ref, openingOperationTarget.created);
  }, [openingOperationTarget, showingHelm, page, state.active, workloads.ready]);
  function choose(entry: CatalogEntry) {
    setPage("workspace");
    void controller.connect(entry);
  }
  const [closeTarget, setCloseTarget] = useState<{ key: string; entries: string[]; reconnect: boolean } | null>(null);
  function close(key: string) {
    if (editor?.tab === key && !editor.submitting) {
      setEditor({ ...editor, suspended: false, closing: true });
      return;
    }
    closeTab(key);
  }
  function completeTabClose(key: string, reconnect = false) {
    void Promise.all([logs.store.closeTab(key), interactive.store.closeTab(key)])
      .then(() => {
        workloads.close(key);
        helm.closeTab(key);
        leaveHelm(key);
        return reconnect ? controller.retry(key) : controller.cancel(key);
      })
      .catch(() => setStartupError("Could not close the tab’s sessions. Retry cleanup."));
  }
  function closeTab(key: string, reconnect = false) {
    const sessions = interactive.entries.filter((entry) => entry.tab === key);
    const labels = [
      ...logs.sessions.filter((entry) => entry.tab === key).map((entry) => `Logs · ${entry.request.resource.name} · ${entry.status}`),
      ...sessions.map((entry) => `${entry.kind === "terminal" ? "Terminal" : "Forward"} · ${entry.target.resource.name} · ${entry.state}`),
    ];
    const ref = state.tabs[key]?.view?.ref;
    const pending = interactive.store.countTab(key) - sessions.length;
    if (pending > 0) labels.push(`${pending} session start${pending === 1 ? "" : "s"} in progress`);
    void Promise.all([helmManagementAPI.ListHelmResults(), listOperationResults()]).then(
      ([results, operations]) => {
        for (const r of operations ?? [])
          if (r.node && !r.finishedAt && ref && sameConnection(r.resource.connection, ref))
            labels.push(r.node.action + " · " + r.resource.name + " · cancellation stops future work; submitted changes may remain");
        for (const result of results ?? []) {
          if (result.state === "running" && ref && sameConnection(result.target.connection, ref))
            labels.push(
              `Helm ${result.action} · ${result.target.namespace}/${result.target.releaseName} · cancellation requested; partial changes may remain`,
            );
        }
        if (labels.length) setCloseTarget({ key, entries: labels, reconnect });
        else completeTabClose(key, reconnect);
      },
      () => setStartupError("Could not check active operations. Retry closing or reconnecting the tab."),
    );
  }
  useEffect(() => {
    interactive.store.syncConnections((tab, ref) => {
      const view = state.tabs[tab]?.view;
      return (view?.state === "connected" || view?.state === "restricted") && sameConnection(ref, view.ref);
    });
  }, [interactive.store, state.tabs]);
  const sessionOrigin = startSession && state.tabs[startSession.tab]?.view;
  const canStartSession =
    startSession &&
    page === "workspace" &&
    state.active === startSession.tab &&
    (sessionOrigin?.state === "connected" || sessionOrigin?.state === "restricted") &&
    sameConnection(startSession.data.resource.connection, sessionOrigin.ref);
  useEffect(() => {
    if (startSession && !canStartSession) setStartSession(undefined);
  }, [startSession, canStartSession]);
  useEffect(() => {
    for (const session of logs.sessions) {
      const ref = state.tabs[session.tab]?.view?.ref;
      if (
        !ref ||
        ref.id !== session.request.resource.connection.id ||
        ref.generation !== session.request.resource.connection.generation ||
        state.tabs[session.tab]?.view?.state !== "connected"
      )
        logs.store.disconnected(session.tab);
    }
  }, [state.tabs, logs.store, logs.sessions]);
  useEffect(
    () =>
      Events.On("open-settings", () => {
        settings();
      }),
    [page],
  );
  function settings() {
    if (page !== "settings") setTrustTarget(null);
    setPage("settings");
  }
  return (
    <div
      className="product"
      style={
        {
          "--nav-width": `${preferences.navigationWidth}px`,
          "--ai-width": `${preferences.aiWidth}px`,
          "--dock-height": `${preferences.dockHeight}px`,
        } as CSSProperties
      }
    >
      <header className="topbar compact-header">
        <button className="brand" aria-label="KubeSift clusters" onClick={() => setPage("clusters")}>
          <img src={brandIcon} width={23} height={23} alt="" /> KubeSift
        </button>
        <ClusterTabs
          tabs={state.tabs}
          active={page === "workspace" ? state.active : null}
          onSelect={(key) => {
            controller.commit({ type: "focus", key });
            setPage("workspace");
          }}
          onClose={close}
        />
        {page === "workspace" && helmDestination?.mode === "resource" && (
          <button
            onClick={() => {
              const tab = state.active;
              if (!tab) return;
              setPage("workspace");
              setHelmDestinations((old) => ({ ...old, [tab]: { mode: "helm", source: helmDestination.source } }));
              if (helmDestination.source && active?.namespace !== helmDestination.source) {
                void controller.selectNamespace(tab, helmDestination.source);
              }
            }}
          >
            Back to release
          </button>
        )}
        {editor && editorHidden && (
          <button disabled={editor.submitting} onClick={resumeEditor}>
            {editor.submitting
              ? "Submitting operation…"
              : editor.mode === "create"
                ? "Resume create draft"
                : editor.mode === "apply"
                  ? editor.observation
                    ? "View apply response"
                    : "Resume apply draft"
                  : "Resume YAML edit"}
          </button>
        )}
        <button
          onClick={() => {
            operationResults.refresh();
            helmResults.refresh();
            setResultsOpen(true);
          }}
        >
          Operation results
          {operationResults.pending || helmResults.pending || helmResults.results.some((result) => result.state === "running")
            ? " · Running"
            : operationResults.results.length + helmResults.results.length
              ? ` (${operationResults.results.length + helmResults.results.length})`
              : ""}
        </button>
        <button aria-pressed={page === "clusters"} onClick={() => setPage("clusters")}>
          View clusters
        </button>
        <button
          aria-pressed={page === "settings"}
          onClick={() => (page === "settings" ? setPage(active ? "workspace" : "clusters") : settings())}
        >
          {page === "settings" ? "Back to workspace" : "Settings"}
        </button>
        <button
          ref={aiButton}
          className="primary"
          aria-expanded={aiOpen}
          aria-controls="ai-investigation-panel"
          onClick={() => {
            if (!aiOpen) {
              void chat.open();
              requestAnimationFrame(() => document.querySelector<HTMLElement>(".chat-panel")?.focus());
            }
            if (aiOpen) hideChat();
            else setChatMode("sidebar");
          }}
        >
          {aiOpen ? "Hide AI" : "Ask AI"}
        </button>
      </header>
      {editor?.mode === "create" && (
        <CreateDialog
          key={editor.id}
          destination={editor}
          context={origin?.entry.context ?? "Original connection"}
          connection={originConnection}
          suspended={!editor.replacement && !editor.closing && editorHidden}
          closing={editor.closing || !!editor.replacement}
          replacing={!!editor.replacement}
          onSuspend={() => setEditor({ ...editor, suspended: true })}
          onCancelClose={() => setEditor({ ...editor, closing: false, replacement: undefined })}
          onClose={() => {
            setEditor(editor.replacement ? requestEditor(undefined, editor.replacement) : undefined);
            if (editor.closing) closeTab(editor.tab);
          }}
          onConfirm={(token) => {
            setEditor({ ...editor, suspended: true, submitting: true });
            setResultsOpen(true);
            void operationResults.submit("create", token, "").then((result) => {
              setEditor((current) => settleCreateEditor(current, editor.id, result?.state === "accepted"));
            });
          }}
        />
      )}
      {editor?.mode === "apply" && editor.observation && !editorHidden && (
        <ApplyResponseDialog
          observation={editor.observation}
          onClose={() => {
            setEditor(undefined);
            if (editor.closing) closeTab(editor.tab);
          }}
        />
      )}
      {editor && editor.mode !== "create" && !(editor.mode === "apply" && editor.observation) && (
        <EditDialog
          key={editor.mode === "apply" ? editor.id : JSON.stringify([editor.tab, editor.target])}
          apply={editor.mode === "apply"}
          target={editor.target}
          context={origin?.entry.context ?? "Original connection"}
          connection={originConnection}
          suspended={!editor.replacement && !editor.closing && editorHidden}
          reveal={editor.reveal}
          closing={editor.closing || !!editor.replacement}
          replacing={!!editor.replacement}
          onSuspend={() => setEditor({ ...editor, suspended: true })}
          onCancelClose={() => setEditor({ ...editor, closing: false, replacement: undefined })}
          onClose={() => {
            setEditor(editor.replacement ? requestEditor(undefined, editor.replacement) : undefined);
            if (editor.closing) closeTab(editor.tab);
          }}
          onConfirm={(token, draftID, reviewedServerYAML) => {
            if (editor.mode === "apply") {
              setEditor({ ...editor, suspended: true, submitting: true });
              setResultsOpen(true);
              void operationResults.submit("apply", token, "").then((result) => {
                const accepted = result?.state === "accepted";
                if (accepted) closeApply(draftID);
                const observed =
                  result && "observedYAML" in result && typeof result.observedYAML === "string" ? result.observedYAML : undefined;
                const observation =
                  accepted && result && "responseChanged" in result && result.responseChanged && reviewedServerYAML !== undefined
                    ? { before: observed ? reviewedServerYAML : "", observed }
                    : undefined;
                setEditor((current) => settleApplyEditor(current, editor.id, accepted, observation));
              });
              return;
            }
            void operationResults.submit("edit", token, "").finally(() => closeEdit(draftID));
            setEditor(undefined);
            setResultsOpen(true);
          }}
        />
      )}
      {helmAction && (
        <HelmActionDialog
          key={helmAction.id}
          action={helmAction.action}
          target={helmAction.target}
          contextLabel={helmAction.context}
          revision={helmAction.revision}
          valid={helmActionValid}
          onClose={() => setHelmAction(undefined)}
          onConfirm={(token) => {
            void helmResults.submit(token);
            setHelmAction(undefined);
            setResultsOpen(true);
          }}
        />
      )}
      {resultsOpen && (
        <OperationResults
          selectedID={typeof resultsOpen === "string" ? resultsOpen : undefined}
          helmSelected={helmResults.results.some((row) => row.id === resultsOpen)}
          results={operationResults.results}
          pending={operationResults.pending}
          error={operationResults.error}
          onClose={() => setResultsOpen(false)}
          onRefresh={operationResults.refresh}
          canOpen={(ref) => !!findOperationTab(ref)}
          onTarget={(ref, created) => {
            const tab = findOperationTab(ref);
            if (!tab) return;
            leaveHelm(tab);
            controller.commit({ type: "focus", key: tab });
            setPage("workspace");
            setOpeningOperationTarget({ ref, tab, created });
          }}
        >
          <HelmOperationResults
            results={typeof resultsOpen === "string" ? helmResults.results.filter((row) => row.id === resultsOpen) : helmResults.results}
            pending={helmResults.pending}
            error={helmResults.error}
            onRefresh={helmResults.refresh}
            onCancel={(id) => void helmResults.cancel(id)}
            canOpen={(target) => !!findHelmTab(target)}
            onTarget={openHelmResult}
          />
        </OperationResults>
      )}
      <div hidden={expanded} className="identity-bar compact-identity">
        {page === "workspace" && active ? (
          <>
            <button
              aria-label="Toggle resource navigation"
              aria-expanded={!hiddenNavigation[state.active!]}
              title="Show or hide resources"
              onClick={() => setHiddenNavigation((old) => ({ ...old, [state.active!]: !old[state.active!] }))}
            >
              ☰
            </button>
            <strong title={active.entry.sourceDisplay}>{active.entry.context}</strong>
            {clusterScoped && <span className="muted">Cluster-scoped</span>}
            <NamespaceControl
              key={JSON.stringify([state.active, active.view?.ref?.id, active.view?.ref?.generation, workloads.kind])}
              browse={
                active.view?.ref &&
                !projectCaps?.projects &&
                !clusterScoped &&
                !showingHelm &&
                !workflow &&
                !showingProjects &&
                workloads.kind !== "APIResources" &&
                workloads.kind !== "Event" &&
                workloads.ready
                  ? { connection: active.view.ref, kind: workloads.kind, onOpen: workloads.openOperationTarget }
                  : undefined
              }
              namespace={active.namespace}
              project={projectCaps?.projects}
              verified={!!active.projectUID && !active.projectUnavailable}
              names={
                projectCaps?.projects
                  ? (projectBrowser.inventory?.items.map((p) => p.resource.name) ?? [])
                  : (active.view?.namespaces ?? [])
              }
              complete={projectCaps?.projects ? false : (active.view?.namespacesComplete ?? false)}
              disabled={
                !projectBrowser.inventory ||
                (!!projectCaps?.projects && !projectCaps.get) ||
                clusterScoped ||
                !active.view?.ref ||
                active.view.state === "connecting" ||
                (!!active.view.problem && active.view.problem.code !== "forbidden")
              }
              onSelect={(namespace) =>
                projectCaps?.projects
                  ? void useProject(
                      namespace,
                      (namespace === active.namespace && !active.projectUnavailable ? active.projectUID : undefined) ??
                        projectBrowser.inventory?.items.find((p) => p.resource.name === namespace)?.resource.uid,
                    )
                  : void controller.selectNamespace(state.active!, namespace)
              }
            />
            <span className="spacer" />
            <ConnectionControls
              key={`connection-${state.active}`}
              tab={active}
              onRetry={() => closeTab(state.active!, true)}
              onCancel={() => close(state.active!)}
              onReview={() => {
                setTrustTarget(active.entry);
                setPage("settings");
              }}
            />
          </>
        ) : (
          <>
            <strong>{page === "settings" ? "Settings" : "Clusters"}</strong>
            <span className="muted">{Object.keys(state.tabs).length} open contexts</span>
          </>
        )}
        {startupError && <span role="alert">{startupError}</span>}
      </div>
      {startSession &&
        canStartSession &&
        (startSession.kind === "terminal" ? (
          <TerminalStart
            data={startSession.data}
            cluster={startSession.cluster}
            onClose={() => setStartSession(undefined)}
            onStart={async (request, signal) => {
              const entry = await interactive.store.open(
                startSession.tab,
                startSession.cluster,
                request.target.resource,
                terminalStart(request),
                signal,
              );
              setDockSession(entry.session.id);
              setDockOpen(true);
            }}
          />
        ) : (
          <ForwardStart
            data={startSession.data}
            cluster={startSession.cluster}
            onClose={() => setStartSession(undefined)}
            onStart={async (request, signal) => {
              const entry = await interactive.store.open(
                startSession.tab,
                startSession.cluster,
                request.target.resource,
                forwardStart(request),
                signal,
              );
              setDockSession(entry.session.id);
              setDockOpen(true);
            }}
          />
        ))}
      <div className={expanded ? "main-columns chat-expanded" : "main-columns"}>
        <div className="page-body" {...(expanded ? { inert: "" } : {})}>
          {page === "settings" ? (
            <SettingsPage
              ai={<AIProvidersSettings controller={aiSettings} />}
              onClusters={() => setPage("clusters")}
              preferences={preferences}
              error={settingsError}
              saving={saving || !loaded}
              onChange={persist}
              onReset={() => persist(defaultPreferences())}
            >
              <SourcesSettings controller={controller} />
              <HelmSourcesSettings />
              <TrustSettings
                key={trustTarget ? JSON.stringify([trustTarget.sourceId, trustTarget.context]) : "general"}
                controller={controller}
                target={trustTarget}
                onConnect={(entry) => {
                  setPage("workspace");
                  const key = JSON.stringify([entry.sourceId, entry.context]);
                  if (state.tabs[key]) closeTab(key, true);
                  else void controller.connect(entry);
                }}
              />
            </SettingsPage>
          ) : page === "workspace" && active ? (
            <>
              {(active.error || active.view?.problem || active.pollFailed) && (
                <div role="alert" className="connection-problem">
                  {active.error ||
                    active.view?.problem?.message ||
                    (active.pollFailed ? "Status unavailable; displayed data may be stale." : "")}
                </div>
              )}
              {workloads.navigationError && !workloads.selection && (
                <div role="alert" className="connection-problem">
                  {workloads.navigationError}
                </div>
              )}
              {Object.entries(projectBrowser.workflows?.problems ?? {}).map(([group, problem]) => (
                <p key={group} role="alert">
                  {group} · {problem} <button onClick={projectBrowser.refresh}>Retry discovery</button>
                </p>
              ))}
              {workloads.kind === "APIResources" && projectBrowser.inventory?.error && !projectCaps && (
                <p role="alert">
                  OpenShift discovery · {projectBrowser.inventory.error}{" "}
                  <button onClick={projectBrowser.refresh}>Retry Project discovery</button>
                </p>
              )}
              <Workspace
                onHistory={setHistoryHint}
                onVisibleResource={onVisibleResource}
                key={state.active}
                tab={active}
                navigationOpen={!hiddenNavigation[state.active!]}
                collapsedResourceGroups={collapsedResourceGroups}
                onToggleResourceGroup={(group) =>
                  setCollapsedResourceGroups((current) =>
                    current.includes(group) ? current.filter((item) => item !== group) : [...current, group],
                  )
                }
                controller={workloads}
                onProjects={projectCaps?.projects ? openProjects : undefined}
                workflows={workflowNames}
                workflow={workflow}
                onWorkflow={openWorkflow}
                projectsPane={
                  workflow && helmConnection ? (
                    <WorkflowWorkspace
                      onVisibleResource={onVisibleResource}
                      openGeneric={(d) => {
                        leaveHelm(state.active!);
                        workloads.selectKind("APIResources");
                        workloads.setCatalogRoute({ group: d.group, version: d.version, descriptor: d, namespace: "" });
                      }}
                      results={operationResults.results}
                      actions={projectBrowser.workflows?.buildActions ?? {}}
                      logs={logs}
                      submit={operationResults.submit}
                      key={JSON.stringify([projectKey, active.namespace, active.projectUID, workflow])}
                      connection={helmConnection}
                      namespace={active.namespace}
                      projectUID={active.projectUID ?? ""}
                      resources={workflowResources.filter((d) => destination(d) === workflow)}
                      split={{
                        widthPercent: preferences.detailWidthPercent,
                        heightPercent: preferences.detailHeightPercent,
                        onResize: (axis, value) => resize(axis === "x" ? "detailWidthPercent" : "detailHeightPercent", value),
                        onCommit: commitSize,
                      }}
                    />
                  ) : (
                    showingProjects &&
                    helmConnection &&
                    projectBrowser.inventory &&
                    projectCaps && (
                      <ProjectsWorkspace
                        onVisibleResource={onVisibleResource}
                        key={projectKey}
                        unavailableUID={active?.projectUnavailable ? active.projectUID : undefined}
                        connection={helmConnection}
                        caps={projectCaps}
                        items={projectBrowser.inventory.items}
                        partial={projectBrowser.inventory.partial}
                        error={projectBrowser.inventory.error}
                        refresh={projectBrowser.refresh}
                        useProject={(p, current, onLost) => void useProject(p.resource.name, p.resource.uid, current, onLost)}
                        submit={operationResults.submit}
                        split={{
                          widthPercent: preferences.detailWidthPercent,
                          heightPercent: preferences.detailHeightPercent,
                          onResize: (axis, value) => resize(axis === "x" ? "detailWidthPercent" : "detailHeightPercent", value),
                          onCommit: commitSize,
                        }}
                      />
                    )
                  )
                }
                helmPane={
                  (showingHelm && (
                    <HelmWorkspace
                      helm={helm}
                      canManage={!!helmConnection}
                      onAction={(action, revision) => {
                        if (!state.active || !helmConnection) return;
                        setHelmAction({
                          id: crypto.randomUUID(),
                          tab: state.active,
                          action,
                          target: {
                            connection: helmConnection,
                            namespace: helmNamespace,
                            driver: helm.driver,
                            releaseName: revision?.releaseName ?? "",
                          },
                          context: active.entry.context,
                          revision,
                        });
                      }}
                      namespace={helmNamespace}
                      widthPercent={preferences.detailWidthPercent}
                      heightPercent={preferences.detailHeightPercent}
                      onResize={(axis, value) => resize(axis === "x" ? "detailWidthPercent" : "detailHeightPercent", value)}
                      onCommit={commitSize}
                      onOpen={({ address, resource, source }) => {
                        const tab = state.active;
                        if (!tab) return;
                        setHelmDestinations((old) => ({ ...old, [tab]: { mode: "resource", source: helmNamespace } }));
                        setOpeningOperationTarget({ tab, ref: resource, created: { action: "helm", target: address, source } });
                      }}
                    />
                  )) ||
                  undefined
                }
                onHelm={() => {
                  const tab = state.active;
                  if (tab) setHelmDestinations((old) => ({ ...old, [tab]: { mode: "helm" } }));
                }}
                onResourceDestination={() => {
                  if (state.active) leaveHelm(state.active);
                }}
                operationResults={operationResults.results}
                onInteractive={(kind, data) => {
                  if (state.active) setStartSession({ kind, data, tab: state.active, cluster: active.entry.context });
                }}
                onCreate={
                  editor?.submitting
                    ? undefined
                    : () => {
                        const tab = state.active;
                        if (tab && active.view?.ref) {
                          const destination = {
                            mode: "create" as const,
                            id: crypto.randomUUID(),
                            tab,
                            connection: active.view.ref,
                            namespace: workloads.clusterScoped ? "" : active.namespace,
                          };
                          setEditor((current) => requestEditor(current, destination));
                        }
                      }
                }
                onEdit={
                  editor?.submitting
                    ? undefined
                    : (target, reveal = false) => {
                        const tab = state.active;
                        if (tab) setEditor((current) => requestEditor(current, { tab, target, reveal }));
                      }
                }
                onApply={
                  editor?.submitting
                    ? undefined
                    : (target) => {
                        const tab = state.active;
                        if (!tab) return;
                        const id = crypto.randomUUID();
                        setEditor((current) => requestEditor(current, { mode: "apply", id, tab, target, reveal: false }));
                      }
                }
                onOperation={(action, token, acknowledgement) => {
                  const releaseDeletion = action === "delete" ? workloads.holdDeletionSelection() : undefined;
                  operationResults.submit(action, token, acknowledgement, releaseDeletion);
                  setResultsOpen(true);
                }}
                logs={
                  workloads.selection?.resource.kind === "Pod" && workloads.activeSection === "Logs" ? (
                    <PodLogs
                      onContainer={setLogHint}
                      key={JSON.stringify(workloads.selection.resource)}
                      resource={workloads.selection.resource}
                      tab={state.active!}
                      label={active.entry.context}
                      controller={logs}
                    />
                  ) : undefined
                }
                detailWidthPercent={preferences.detailWidthPercent}
                detailHeightPercent={preferences.detailHeightPercent}
                onDetailResize={(axis, value) => resize(axis === "x" ? "detailWidthPercent" : "detailHeightPercent", value)}
                navigationWidth={preferences.navigationWidth}
                onResize={(n) => resize("navigationWidth", n)}
                onCommitSize={commitSize}
              />
            </>
          ) : (
            <>
              {" "}
              <ClusterList
                aiView={aiSettings.view}
                onManage={setManageTarget}
                sources={state.sources}
                connections={state.tabs}
                loading={state.loading}
                error={state.error}
                onSelect={choose}
                onSettings={settings}
              />
              <UnavailableAssignments controller={aiSettings} />{" "}
            </>
          )}
        </div>
        <div id="ai-investigation-panel" hidden={!aiOpen} className="ai-host">
          {!expanded && (
            <ResizeHandle
              label="AI panel width"
              reverse
              value={preferences.aiWidth}
              min={300}
              max={560}
              onChange={(n) => resize("aiWidth", n)}
              onCommit={commitSize}
            />
          )}
          <InvestigationPanel
            onResults={(id) => {
              helmResults.refresh();
              operationResults.refresh();
              setResultsOpen(id ?? true);
            }}
            visible={aiOpen}
            expanded={expanded}
            onExpand={(on) => setChatMode(on ? "expanded" : "sidebar")}
            chat={chat}
            onRecover={(action) => {
              const pinned = chat.current?.view.target ?? chat.wanted;
              const found = Object.entries(state.tabs).find(
                ([, tab]) => tab.entry.sourceId === pinned.cluster.sourceID && tab.entry.context === pinned.cluster.context,
              );
              if (!found) {
                setPage("clusters");
                setChatMode("sidebar");
                return;
              }
              const [id, tab] = found;
              if (action === "manage") {
                setManageTarget(tab.entry);
                return;
              }
              controller.commit({ type: "focus", key: id });
              setPage("workspace");
              setChatMode("sidebar");
              if (action === "reconnect") closeTab(id, true);
            }}
            settings={aiSettings}
            onSettings={() => {
              setChatMode("hidden");
              settings();
              requestAnimationFrame(() => document.getElementById("ai-providers")?.focus());
            }}
            onClose={hideChat}
          />
        </div>
      </div>
      {chat.configurationReviews.map((review) => (
        <ActionReview
          key={review.step.stepID}
          {...review}
          suspended={!aiOpen || review.suspended}
          onResult={() => {
            operationResults.refresh();
            helmResults.refresh();
          }}
          onAccepted={operationResults.reportAcceptedMutation}
        />
      ))}
      {chat.action && chat.current && (
        <ActionReview
          key={chat.action.stepID}
          step={chat.action}
          cluster={chat.current.view.target.cluster.context}
          onClose={chat.closeAction}
          onResult={() => {
            operationResults.refresh();
            helmResults.refresh();
          }}
          holdDeletion={workloads.holdDeletionSelection}
          onAccepted={operationResults.reportAcceptedMutation}
        />
      )}
      {manageTarget && (
        <AssignmentDialog
          controller={aiSettings}
          entry={manageTarget}
          onLabel={async (entry, label) => {
            await connectionAPI.SetLabel(entry.sourceId, entry.snapshotId, entry.context, label);
            await controller.refreshSources();
          }}
          onClose={() => setManageTarget(undefined)}
        />
      )}
      <div className="chat-dock-host" hidden={expanded}>
        <InteractiveSessions
          controller={interactive}
          logs={logs}
          expanded={dockOpen}
          selected={dockSession}
          height={preferences.dockHeight}
          onResize={(height) => resize("dockHeight", height)}
          onCommit={commitSize}
          onToggle={() => setDockOpen((value) => !value)}
          onSelect={setDockSession}
        />
      </div>
      {closeTarget && (
        <Modal title={closeTarget.reconnect ? "Reconnect cluster?" : "Close cluster tab?"} onCancel={() => setCloseTarget(null)}>
          <p>
            {closeTarget.reconnect ? "Reconnect" : "Close"} {state.tabs[closeTarget.key]?.entry.context} and stop these sessions and
            operations?
          </p>
          <ul>
            {closeTarget.entries.map((entry, index) => (
              <li key={index}>{entry}</li>
            ))}
          </ul>
          <button
            className="primary"
            onClick={() => {
              const key = closeTarget.key;
              setCloseTarget(null);
              completeTabClose(key, closeTarget.reconnect);
            }}
          >
            {closeTarget.reconnect ? "Stop work and reconnect" : "Close tab and sessions"}
          </button>
        </Modal>
      )}
      {logs.sessions
        .filter((session) => session.status === "cleanup-error")
        .map((session) => (
          <div role="alert" key={session.id}>
            {session.error}
            <button
              onClick={() => {
                void logs.store
                  .close(session.id)
                  .catch(() => setStartupError("Log cleanup failed; reconnect the cluster to end its readers."));
              }}
            >
              Retry cleanup
            </button>
          </div>
        ))}
      {palette && (
        <CommandPalette
          workflows={workflowNames}
          onWorkflow={openWorkflow}
          projects={projectCaps?.projects ? openProjects : undefined}
          available={false}
          onCommand={() => setPage("clusters")}
          onClose={() => setPalette(false)}
        />
      )}
    </div>
  );
}
