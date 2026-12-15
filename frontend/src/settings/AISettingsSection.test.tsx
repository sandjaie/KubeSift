// @vitest-environment happy-dom
/*
Purpose: Verify AI section hierarchy and shortcuts.
Used by: Settings regression tests.
Responsibilities: Ensure the shared provider target appears before Appearance.
Important: Navigation has no provider side effects.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { SettingsPage } from "./SettingsPage";
import { AIProvidersSettings } from "./AIProvidersSettings";
import { ClusterAssignments } from "./ClusterAssignments";
import type { AIController } from "../ai/useAISettings";
import { defaultPreferences } from "./preferences";
vi.mock("../../bindings/internal/desktop", () => ({ AIService: {}, PreferencesService: {} }));
test("groups AI before Appearance", async () => {
  const host = document.createElement("div"),
    root = createRoot(host);
  const c = { view: { profiles: [], rows: [] }, discover: vi.fn() } as unknown as AIController;
  await act(async () =>
    root.render(
      <SettingsPage
        preferences={defaultPreferences()}
        error=""
        saving={false}
        onReset={vi.fn()}
        onChange={vi.fn()}
        ai={
          <>
            <AIProvidersSettings controller={c} />
            <ClusterAssignments controller={c} onClusters={vi.fn()} />
          </>
        }
      />,
    ),
  );
  expect(Array.from(host.querySelectorAll("h2"), (h) => h.textContent)).toEqual(["AI", "Appearance"]);
  expect(Array.from(host.querySelectorAll("h3"), (h) => h.textContent)).toEqual(["Providers", "Cluster assignments"]);
  expect(host.querySelectorAll("#ai-providers")).toHaveLength(1);
  expect(c.discover).not.toHaveBeenCalled();
  await act(async () => root.unmount());
});

test("Settings identifies the running version and numeric build", async () => {
  const host = document.createElement("div");
  const root = createRoot(host);
  await act(async () =>
    root.render(<SettingsPage preferences={defaultPreferences()} error="" saving={false} onReset={vi.fn()} onChange={vi.fn()} />),
  );
  expect(host.textContent).toMatch(/KubeSift \d+\.\d+\.\d+\.\d{3,}/);
  await act(async () => root.unmount());
});
