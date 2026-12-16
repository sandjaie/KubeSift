# Cluster selection and Azure CLI access

## Intent and approach

Selecting a cluster should feel like selecting a working CLI context. The user chose the existing searchable Clusters page over a second dropdown. Reuse that page, its tabs, colours and connection states. Keep the current compact header.

```text
KubeSift   [open cluster tabs]    Operation results    View clusters    Settings    Ask AI
```

Place **View clusters** immediately before **Settings**. Keep it available with crowded tabs. The brand and the single Settings shortcut lead to the same page. Operation results keeps its session history and progress behavior.

## One Clusters page

Keep the existing searchable cluster cards. Clicking a card opens or focuses its tab. Show the real context name, optional label, namespace, connection state and effective model. Keep source information available to distinguish identical names from different files. Give each card a separate **Manage** action. It opens controls for that cluster without connecting or changing the active tab.

- Edit or clear a custom label. Keep the existing 30-character limit, search and tab display. Keep the real context name visible.
- Choose **Application default**, a saved provider profile and model, or **Disable AI**. Allow choosing a different model for that cluster using the existing model picker without changing the shared profile. Show the effective provider and model before saving. Bind an override to the selected profile and target identity. Preserve existing assignments. Never silently change credentials or models. Clearing the override restores the profile model. Returning to the application default clears the explicit choice.
- Keep disconnected and unavailable assignments manageable here. Keep stale identity checks and explicit confirmation. Never connect, discover models, send a chat or invoke a helper merely by opening Manage. Only load models on an explicit request, preserving destination confirmation and manual entry.

## Settings

Keep one **View clusters** shortcut. Remove the standalone Cluster labels and Cluster assignments lists and the general helper context selector. Do not duplicate the cluster catalog. Keep provider credentials, application default, appearance, Helm and kubeconfig file management here. Show the effective default file and counts, reload, add, disable and remove actions. Preserve scoped impact confirmations for changes that affect existing assignments or tabs. Preserve trusted program revocation under Advanced. Only show executable review in response to a specific connection that requires it.

## Connection rules

The default source stores an empty path in settings. Adding its actual file separately can therefore create two entries with different trust rules. Compare the effective single default file with added files. Prevent exact duplicates, including equivalent file paths. When both are already enabled and resolve to the same file and context, show the default entry once. Explain the duplicate in Settings and offer explicit management. Preserve separate records, labels, AI policies, trust and open tabs. Never silently change an existing tab’s identity, reassign credentials or enable AI through deduplication. Keep distinct contexts and merged kubeconfig sources separate.

Use the [standard AKS connection](2026-12-14-azure-helper-design.md) for eligible default contexts. Reuse the signed-in Azure CLI without a helper prompt or app-managed sign-in. A missing or expired session should give an actionable message. Preserve the [credential helper boundary](../../security/security-model.html#credential-helper-trust) for other programs and overrides. Never approve an executable just because a context has an AKS name.

## Verification and boundaries

Use synthetic files and fake token responses. Cover a repeated default file, symlinks, an independent file with the same context name, disabled and stale sources, AI disabled on one copy, tab focus, header overflow, label changes, isolation between two clusters sharing a provider, model clearing, stale settings and custom helper review. Verify the normal launch separately from the local-only AI test launcher. No corporate cluster or provider calls, changes to user sources, new clusters, release or changes to investigation behavior.
