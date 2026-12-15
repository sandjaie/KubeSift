# Cluster selection and Azure CLI access

## Intent and approach

Selecting a cluster should feel like selecting a working CLI context. The user chose the existing searchable Clusters page over a second dropdown. Reuse that page, its tabs, colours and connection states. Keep the current compact header.

```text
KubeSift   [open cluster tabs]    Operation results    View clusters    Settings    Ask AI
```

Move **View clusters** from the AI assignments section to immediately before **Settings**. Keep it available with crowded tabs. The brand still opens the same page. One click on a cluster opens or focuses its tab. Keep the namespace and connection state visible. Identical names from different files still need a visible source distinction. Operation results keeps its existing session history and progress behavior.

## Settings

- **Kubeconfig files** shows where clusters come from, how many contexts each file provides and how to reload or add a file. Explain the default path. Put optional environment labels in each cluster’s details under its source. Preserve saved labels and identity checks.
- **AI → AI profiles by cluster** controls provider selection or disabling AI. Keep those controls distinct from connecting and make the list collapsible. Preserve all assignments and explicit disablement.
- **Advanced → Credential helpers** keeps trusted program management and revocation available. Direct review from a blocked custom connection opens the relevant controls. Explain which local program needs permission.

## Connection rules

The default source stores an empty path in settings. Adding its actual file separately can therefore create two entries with different trust rules. Compare the effective single default file with added files. Prevent exact duplicates, including equivalent file paths. When both are already enabled and resolve to the same file and context, show the default entry once. Explain the duplicate in Settings and offer explicit management. Preserve separate records, labels, AI policies, trust and open tabs. Never silently change an existing tab’s identity, reassign credentials or enable AI through deduplication. Keep distinct contexts and merged kubeconfig sources separate.

Use the [standard AKS connection](2026-12-14-azure-helper-design.md) for eligible default contexts. Reuse the signed-in Azure CLI without a helper prompt or app-managed sign-in. A missing or expired session should give an actionable message. Preserve the [credential helper boundary](../../security/security-model.html#credential-helper-trust) for other programs and overrides. Never approve an executable just because a context has an AKS name.

## Verification and boundaries

Use synthetic files and fake token responses. Cover a repeated default file, symlinks, an independent file with the same context name, disabled and stale sources, AI disabled on one copy, tab focus, header overflow and custom helper review. Verify the normal launch separately from the local-only AI test launcher. No corporate cluster or provider calls, changes to user sources, new clusters, release or AI feature work.
