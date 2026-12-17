# Phase 2A.1 · AI provider configuration

## Intent and boundary

A user can open Settings, choose Add API Key, select Claude, OpenAI or OpenRouter, enter one credential, choose a model and save. A second profile can point at a company gateway and serve only selected clusters. Users can see where a future request would go before any investigation exists.

This increment delivers local configuration, model discovery and routing. It brings OpenAI and OpenRouter **configuration** forward from [Phase 2C](../../roadmap/roadmap.html#phase-2c). Inference compatibility, streaming, tool use and diagnosis still need separate evidence. Follow the [security model](../../security/security-model.html), [workspace UX](../../ux/workflows.html) and [architecture decisions](../../architecture/decisions.html).

No generation requests, cluster evidence collection, AI chat, billing probes, automatic model choice, telemetry or hosted KubeSift service. No subscription login, CLI credential import, AWS credential chain, arbitrary headers or gateway-specific protocol translation. An upstream gateway may route to Bedrock. It must expose a compatible API for the operation in question.

## Approaches

- A single key per provider makes setup short but cannot distinguish two Claude accounts or endpoints.
- **Chosen** · Named profiles with simple defaults keep the first setup short and allow multiple accounts with different models. Each profile owns one credential. Users can change the generated name under Advanced settings.
- A general gateway editor could support arbitrary headers and signing, at the cost of more setup and more places to expose credentials. Use only a custom HTTPS base and supported authentication choices.

Use the existing Settings page and cluster shortcuts with one source of assignment data. A separate page would add navigation to the common setup. An assignments table alone would require leaving the cluster list for a single change.

## Approved interaction

Keep the existing header, settings hierarchy, appearance controls, spacing, focus styles and light and dark tokens. Place AI Providers before Appearance. The [cluster access update](2026-12-15-cluster-access-design.md) moves all cluster controls to View clusters. Leave existing settings available. The preview's sample controls and conversation simulator are design aids only.

### Add and edit

1. Place **Add API Key** beside **AI Providers**. Explain that the first profile becomes the application default in the empty state. Show profile name, provider, selected model, default indicator, custom gateway indicator where applicable, Edit and Make default. Show the actual endpoint host when reviewing a custom profile. Never label a saved profile connected based on a catalog result.
2. Use one keyboard-accessible dialog with Provider, masked API key and a searchable, editable Model field with Refresh. Keep profile name, base URL and authentication in collapsed **Advanced settings**. Show existing custom settings on edit. Keep Cancel and Save visible. Support Escape, keyboard selection, inline errors and focus return. Preserve drafts on recoverable failure. Discard secrets on cancel, successful save and unmount.
3. Generate the provider name unless supplied. Append a number to avoid a collision. Reject blank or duplicate explicit names after trimming and case folding. Require a nonempty credential on create and an explicit model ID. On edit show that a key is stored with a Replace action. Never return its contents to the renderer. Preserve the stored key when changing only name or model.
4. Opening Model with a credential or pressing Refresh initiates discovery. Do not send a request on paste, load, navigation or each keystroke. Show provider and destination before first contact with a custom endpoint and require explicit confirmation for the exact destination and authentication choice. Declining leaves manual entry available. A changed destination, provider or authentication clears the key selection, model, results and consent. Require a newly entered credential. Never replay an existing key at a different destination.
5. Show loading, no results, truncated results, credential rejected, access denied, unavailable catalog, rate limit and offline/timeout states. Filter locally by ID and display name. Save the exact selected ID, including provider prefixes. Allow manual IDs even without discovery. Save validates locally without invoking a model. A manual ID remains unverified. A failed listing does not prove inference is denied. Never automatically substitute another model.
6. The first successful save sets the default. Later additions leave it unchanged. Make default affects only inheriting clusters. Show affected clusters before changing the default or editing the destination of an assigned profile. Provide Remove in Edit with a confirmation identifying the affected assignments. Require reassignment or disabling of explicit bindings before removing their profile. Require another default before deleting a default with alternatives. Removing the last profile clears the default and leaves inherited AI unavailable. Never delete another profile's key.

### Cluster assignments

Show each current context, enough source information to distinguish duplicate names, its effective profile and model or reason unavailable, and one selector. The choices are **Application default**, a specific named profile, or **Disable AI**. A missing default means unavailable. With many contexts keep assignments searchable and bounded so later settings remain reachable.

Open **Manage** on the cluster card to save its assignment and optional profile-specific model. The shortcut must be a sibling control that does not connect, switch contexts or nest buttons. Show the effective selection on the card and in Manage. A failed write retains the previous state and explains how to retry.

A disabled, unavailable or stale binding cannot use another credential. Display a review action for an identity change. Explicitly selecting a valid option against the current identity resolves it. No credentials, model requests or cluster calls are needed to display assignments.

Two lifecycle rules keep the common setup short and preserve explicit restrictions.

- Untouched contexts inherit without a stored assignment. Listing contexts and saving a first profile create no per-context records. Any deliberate selection, including returning to Application default, persists the reviewed fingerprint. A changed fingerprint on any recorded choice blocks routing until review. Use a separate Review action even when the desired choice is already selected. Later investigations must pin their actual target identity independently of these preferences.
- On the Clusters page, show a compact **Unavailable clusters** group only when saved bindings lack a current source or context. Identify them by saved context name and a nonsecret source identifier. Permit changing an unavailable pinned binding to Disable AI with confirmation so its profile can be removed. Retain the restriction and original identity. Require the current source and a fresh identity review to enable AI or choose another profile. Include these bindings in affected-cluster lists.

### Ask AI boundary

The approved conversation model picker belongs to the later live panel. In 2A.1 keep the existing availability message accurate and point users to AI Providers. No simulated conversation, target switcher or Send button ships. Expose the resolution contract for the panel. A later conversation can change model only within its pinned profile, without persisting that override. A provider change requires a deliberate configuration change and new binding. Navigation must not retarget an existing investigation.

## Local design

Use a Go domain service independent of Wails behind a narrow desktop bridge. The renderer owns transient form state. Native code owns profile validation, destination assembly, credential retrieval, catalog transport, source identity checks and durable writes. Reuse the existing settings, connection controller and source registry. Do not place secrets or assignments in the appearance preferences.

- Give each profile an opaque stable ID, revision, name, provider, canonical base URL, authentication mode, model ID and private credential reference. Keep reference and secret native. Store versioned metadata, default ID and assignments together in an owner-only, atomically replaced local file. Treat unreadable, incompatible or inconsistent data as unavailable. Do not silently overwrite it or reconstruct defaults. Serialize writes and reject stale revisions.
- Use macOS Keychain for non-synchronizing credentials. Bind the stored credential to profile ID, provider, authentication and canonical destination, and verify the binding before use. A metadata edit alone must never redirect a stored secret. No plaintext fallback, shell arguments, browser storage, environment import or shared key across profiles. Return only presence, availability and safe errors. A locked or missing item offers retry or replacement.
- Stage new keys under fresh references before committing metadata. On failure preserve the previous usable state and clean up the staged item. Retire superseded items only after commit. Keep a recoverable native cleanup record for interrupted rotations and removals. Retry only owned, unreferenced items. Surface cleanup failure. Prove isolation between test and everyday stores.
- Resolve a target from an explicit source ID, current source snapshot and context name in the registry. Persist source ID, context name and the native identity fingerprint used for environment label review. A refresh alone does not invalidate a matching fingerprint. Do not bind by display label, context name alone, mutable current context or temporary connection ID. Block stale snapshots, changed identities and unavailable sources. Retain explicit restrictions across temporary disappearance. Never transfer an assignment automatically to a newly added source.
- Resolve disabled first, then an exact pinned profile or the default for inheritance. Return a safe status, binding origin, profile ID and revision, provider, model, destination and configuration revision. No implicit fallback on missing credentials or invalid records. Recheck current binding before future use. Key retrieval is a separate native operation, never part of the public result.
- Keep metadata and key access scoped to the current installation. Verify both desktop distribution configurations independently. Do not assume that sandboxed and direct builds share a Keychain item or metadata.

## Model discovery contracts

Use a common native catalog interface with three provider-specific request and response mappings. Only contact the user-selected origin, directly from the desktop. Treat a base as the prefix **before** the suffix below. Show examples and the resolved URL, preserve gateway path prefixes and reject ambiguous full catalog paths. Trim trailing slashes. Do not silently rewrite a gateway prefix.

| Provider | Default base | Catalog suffix | Default credential |
| --- | --- | --- | --- |
| [Claude](https://platform.claude.com/docs/en/api/models/list) | `https://api.anthropic.com` | `/v1/models` | `x-api-key` and Anthropic version header |
| [OpenAI](https://developers.openai.com/api/reference/resources/models/methods/list) | `https://api.openai.com` | `/v1/models` | Bearer |
| [OpenRouter](https://openrouter.ai/docs/api/api-reference/models/list-models-filtered-by-user-provider-preferences-privacy-settings-and-guardrails) | `https://openrouter.ai/api` | `/v1/models/user` | Bearer |

Custom gateways can choose API key (`x-api-key`) or Bearer (`Authorization`). Set exactly one credential header. Keep provider-specific nonsecret headers. The corporate use case is Claude with a custom HTTPS prefix, Bearer and a manually entered model. Support credential entry without a header prefix.

Require HTTPS, a host, normal certificate verification and no userinfo, embedded secrets, query, fragment or ambiguous path traversal. Reject redirects. Never follow response-supplied URLs. Use only bounded provider cursors against the original endpoint. Send no prompt, cluster metadata, kubeconfig, profile name or extra headers containing local identity. Never include raw response bodies, request headers, credentials or provider error details in UI errors, diagnostics or logs. Render bounded catalog values as plain text. Do not echo the supplied key.

Cancel on dialog close, supersession, changed inputs and shutdown. Reject stale completions even if cancellation races. Bound total time, pages, decoded bytes and entries. Deduplicate IDs, reject malformed records, retain a clear manual entry path on partial results. Keep discovery results in memory only. No background retries.

## Proposed engineering defaults

These are implementation choices for review. Use a 15 second total deadline, at most 5 pages, 4 MiB decoded across pages and 1,000 distinct models per lookup. Limit profiles to 32, names to 80 characters, model IDs to 256 characters, endpoint URLs to 2,048 bytes and credentials to 8 KiB. Reject control characters, whitespace in model IDs and invalid header values. The implementation plan can choose internal filenames, Keychain bindings, layout breakpoints and helper types within these contracts.

## Acceptance evidence

- Synthetic provider tests prove the three paths, authentication headers, filtering, pagination bounds, error handling, cancellation, destination confirmation and no credential forwarding or accidental cluster data. No personal tokens or live billable requests.
- Native tests cover restart, Keychain denial and replacement, partial writes, deletion recovery, corrupt metadata, tampered endpoints, duplicate contexts, source replacement, disabled and stale overrides, concurrent edits and a changing default. Inspect bridge payloads and diagnostic output with synthetic sentinels.
- Mounted UI tests and packaged macOS walkthroughs cover first setup, manual gateway entry, editing, assignment changes from both locations, disconnected clusters, keyboard navigation, both appearances and the unchanged investigation boundary. Verify synthetic Keychain persistence and cleanup. Distinguish sandbox evidence from direct distribution evidence and report any unverified cases.
- Run repository checks, binding generation, production build, relevant race tests and a single independent implementation review per [Git workflow](../../engineering/gitworkflow.md). Record actual results in a phase validation report. A successful catalog lookup is evidence only for discovery. No live gateway, full model compatibility or App Store approval claim.
