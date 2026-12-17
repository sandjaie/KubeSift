# Git workflow

Branching, commits, pull requests, and publication for KubeSift. The engineering playbook and `AGENTS.md` point here. Following this file does not authorize a push or a release.

## Branches

- `develop` integrates. `main` is only what has been released.
- Never delete `main`, `master` or `develop`. Only merged task/phase source branches are eligible for cleanup.
- `main` moves through `release/*` or `hotfix/*`. Other work targets `develop` under the rules below.
- Implementation feature and fix work merges to `develop` through the pull-request workflow. Do not commit implementation work straight to `develop` or `main`.
- Planning-only changes from the planning session, including specifications, implementation plans, architecture, roadmap and related documentation, are committed and pushed directly to `develop`. No separate planning branch or pull request is required. Run the applicable documentation checks first.
- If an implementation agent is using another branch in the shared checkout, use an isolated checkout for planning updates; never switch, stash or modify its in-progress work. Implementation branches incorporate the latest reviewed planning changes from `develop` before dependent work.

This planning exception does not authorize application code changes, merges to `main`, releases or force pushes. Existing implementation branches continue through the normal review and phase-completion gates.

## Names

- Branch prefixes: `feature/*`, `fix/*`, `release/*`, `hotfix/*`. Kebab-case. A ticket id may prefix the description.
- These names are mandatory by repository convention. GitHub ruleset enforcement is planned, not yet verified; configure and verify a ruleset separately before claiming enforcement.

## Commits

- Conventional Commits: `feat:`, `fix:`, `chore:`, `refactor:`, `docs:`, `test:`, `perf:`, `style:`, `ci:`. The branch prefix and the commit type are independent.
- For phase implementation tasks, include the phase and task number in the subject, for example `feat: phase1c2-task1 add bounded workload inventory reads`. Use the actual phase identifier (such as `phase1c-task1` for Phase 1C task 1). When a commit contains several substantial updates, add a body with concise bullet points explaining the changes and relevant validation.
- Git does not reject a message that breaks that style. There is no `commit-msg` hook.
- Release notes come from commits since the last tag. `feat` → Added, `fix` → Fixed, `refactor` / `perf` / `style` → Changed, `docs` → Documentation. `chore`, `test`, and `ci` stay in the pull request commit list and stay out of the changelog body.

## Pull requests

- Acceptance evidence follows [agent verification](engineering.html#agent-verification). Agent-run desktop checks satisfy the normal UI verification requirement; a duplicate manual user UAT checklist is not a merge gate. Unresolved failures, material verification gaps and explicit authorization requirements still apply.

- Pull requests on [sandjaie/KubeSift](https://github.com/sandjaie/KubeSift) carry a summary and a test plan. Fill the template.
- When all implementation intended for a PR is complete, finish applicable automated tests and agent-run UI verification, then apply the [independent PR review gate](#independent-pr-review) once to the entire candidate. Do not trigger a review after each plan task. Resolve blocking findings, then update the owning status, plan, feature and validation documents to reflect verified implementation and outstanding limitations. Do not mark work merged until the merge is confirmed.
- Commit and push the completed changes, then create a ready-for-review pull request from the implementation branch targeting `develop`. Include the actual checks, review resolutions and remaining limitations. If a draft PR already exists, mark it ready when these gates pass. Use a draft only for genuinely unfinished work or an explicit user request; a completed, verified implementation must not stop at a draft.
- GitHub CI runs only for release-producing PRs targeting `main` from `release/*` or `hotfix/*`. Feature PRs targeting `develop` and push events do not trigger CI. Applicable local validation and independent review remain required for feature work.
- The maintainer has authorized squash-merging completed implementation pull requests into `develop` after the exact PR head has passed applicable checks and review. Continue through merge without asking for another instruction or presenting a merge-choice menu. Wait for any required remote checks or reviews; never bypass protections, failed checks or unresolved blocking findings. CI intentionally not configured for a feature PR is not a missing required check. After changes to the PR head, refresh the applicable validation and review evidence before merging.
- Verify that the PR actually merged, update any merge-dependent status, and delete the source branch only when it contains no unrelated or ongoing work. Report the PR URL, merge result and verification evidence. If blocked, name the specific failed or unrun gate and continue any work that can resolve it; do not describe a draft or merely enabled auto-merge as completion.
- This completion rule does not authorize merging unrelated work, merging to `main`, starting the next phase, force pushes or releases. An explicit user request to stop at review or keep a PR open overrides the default.

## Independent PR review

- The implementing agent dispatches one fresh reviewer using [.agents/skills/kubesift-code-review/SKILL.md](../../.agents/skills/kubesift-code-review/SKILL.md). Review the complete PR across all tasks, including interactions between changes. This repository cadence overrides generic skills that prescribe per-task reviews. Explicit user requests for an earlier review still apply.
- Supply the repository path, target branch/base SHA, merge-base SHA, committed candidate head SHA, approved specs/plans and actual validation evidence. The reviewer independently reads the diff and relevant callers in a fresh context; it does not inherit the coding conversation, edit code or operate clusters. A PR can be created after this review, provided it contains the reviewed candidate and any recorded follow-ups.
- Return actionable findings to the implementer with stable KSF IDs, severity, location, trigger, impact, evidence and smallest correction. The implementer fixes confirmed defects, reruns affected checks and records each finding's disposition. Resolve disputed blocking findings with evidence; do not silently dismiss or defer them.
- Use targeted follow-ups with the same reviewer for fixes and later changes, not repeated full reviews or reviews per task. Record the new head and the delta examined, including added scope or changed merge-base implications, so initial coverage plus follow-ups accounts for the final PR head. Any remaining required check, blocking finding or material review gap blocks merge.
- Record reviewer identity, reviewed SHAs, verdict, finding resolutions and follow-up coverage in the PR template and permanent phase validation report where applicable. Keep detailed transcripts in ignored .superpowers/sdd/. Do not claim an independent review based solely on self-review or passing tests. If a fresh reviewer is unavailable, report that specific gate as blocked; self-review may help preparation but does not satisfy it.
- After this gate and applicable checks pass, continue the ready-PR and merge workflow above without another user instruction. This is an agent workflow requirement; it does not install a GitHub review bot or replace any required GitHub approvals.

## Identity and publication

- Use the configured repository author and authorized GitHub account. Destination: [sandjaie/KubeSift](https://github.com/sandjaie/KubeSift).
- Before commits, verify repository-local author identity. Before remote operations, verify remote destination and authentication account separately.
- Do not infer identity from the OS username or change global Git identity. Confirm an ambiguous account before remote operations.
- The maintainer has authorized committing and pushing completed task changes by default. After appropriate verification, commit only the task’s changes and push `develop` for planning-only changes or the authorized feature branch for implementation; preserve unrelated work. Report the commit and push result.
- This standing authorization permits completed-implementation merges into `develop` only under the pull-request rule above. Other merges and releases require explicit authorization, including invocation of `release-this` as described below. Force pushes and publication outside the configured repository require separate explicit authorization.
- KubeSift is licensed under Apache-2.0; retain the root LICENSE and required third-party notices.
- The two macOS distribution tracks follow the release procedure below. The updater has its own roadmap gate.

## Releases and hotfixes

The canonical agent entry point is [.agents/skills/release-this/SKILL.md](../../.agents/skills/release-this/SKILL.md). Asking an agent to “release this” or invoking `/release-this` authorizes the release branch push, PR into `main`, merge after successful CI, annotated tag, tested artifact publication, back-merge and release-branch cleanup. Do not ask again for merge confirmation. Editing the skill or discussing a release does not invoke it. Existing acceptance and release-readiness requirements still apply.

### Before cutting a release

- Require a clean working tree before switching branches; never stash or discard someone else's work. Verify local author, remote destination and authenticated GitHub account independently under Identity and publication.
- Run `git checkout develop`, `git pull --ff-only origin develop`, and `git fetch origin main --tags`. Require local `develop` to match `origin/develop`; stop on divergence. Do not push unrelated local commits.
- Accept `X.Y.Z`, `patch`, `minor`, or `major`. Without an argument, ask “Is this a minor or patch release?” Never infer a bump from commit history. Require an explicit version to exceed the current version using semantic version comparison.
- The shipped macOS version is `CFBundleShortVersionString` in `build/darwin/Info.plist`; use it as the current version. The root `package.json` has no version. Keep both plist version keys, `build/config.yml` → `info.version`, and `frontend/package.json` plus its root `package-lock.json` workspace metadata aligned to the selected version. Do not change versions while merely updating this procedure.
- Read the engineering release gate and roadmap release-readiness requirements. Local packages use ad-hoc signing. Public releases use the channel-specific signing procedures below. Do not represent local validation as distribution readiness. Resolve missing required readiness evidence before merging/tagging.

### macOS distribution rehearsal

Record the source revision, bundle version, executable architecture and Mach-O minimum OS. Compare the minimum with Info.plist. Inventory the app, embedded renderer and frontend licenses and their required notices. Keep signing identity and notarization profile local to the maintainer’s personal Mac. The normal Wails package task produces the input to this procedure.

1. In an isolated staging directory copy the packaged app, then sign any nested Mach-O code inside out and the outer app last with Developer ID Application, hardened runtime and a secure timestamp. Verify with `codesign --verify --deep --strict` and inspect the signature type, runtime flag and timestamp locally.
2. Zip the signed bundle with `ditto -c -k --keepParent`. Submit that ZIP using `xcrun notarytool submit` with the local Keychain profile and `--wait`. Require Accepted, inspect the notarization log locally and staple and validate the ticket on the staged **app** with `xcrun stapler`.
3. Archive the stapled app in a new architecture-labelled ZIP. Record its SHA-256. Extract a fresh copy, verify the signature and ticket and run `spctl --assess --type execute` on that copy. Keep these exact final bytes through desktop testing and publication.
4. Launch the extracted app on the current Mac with normal Gatekeeper controls. Preserve the everyday installation and settings. Use a temporary home if useful. Verify the version, connect to one [approved local kind context](local-development.html) and view its sample workloads. In the app, review and perform one reversible operation such as scaling a sample Deployment up by one replica. Check the result with an explicitly targeted kubectl read. Restore the original count and verify readiness and identity, even when a later check fails. Stop on a target change or unexpected concurrent modification. Record the context, namespace, workload, before and after counts and cleanup.
5. Use the reviewed feature PRs for detailed journey coverage. The routine release smoke test needs no separate macOS user, previous-version install, connection migration or repeat of the full feature matrix. Record experimental features and unverified behavior in the release notes. Keep the automated checks, independent review, signing and notarization gates.
6. A rehearsal ends with a readiness record. For a release, run the procedure on the tagged source. After publication, download the public ZIP and compare its SHA-256 with the tested ZIP before back-merging. If a prerequisite fails, record the exact gate and resume from it.

See the [Phase 1G report](../superpowers/validation/phase-1g.html) and [Apple notarization workflow](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow).

### Phase A — cut the release

1. Find the last version tag with `git tag -l 'v*' --sort=-v:refname | head -1`. Verify it belongs to the integration history; stop on unrelated or ambiguous tag history. Read subjects with `git log <last-tag>..develop --pretty=format:'%s' --no-merges`. With no tag, use `git log develop --pretty=format:'%s' --no-merges`, including the root commit. Capture a separate complete commit list, including merges, for the PR.
2. Map Conventional Commit subjects as described under Commits. Strip the type, optional scope and breaking-change marker, preserving the remaining subject verbatim. Omit empty sections. Inspect unclassified subjects rather than silently dropping user-facing changes. Prepend a dated `X.Y.Z` entry to `CHANGELOG.md`, creating a Keep a Changelog header if missing. Use the user's current local date.
3. Create `release/vX.Y.Z` from `develop`. Run `npm version X.Y.Z --workspace frontend --no-git-tag-version` and synchronize the Wails/plist fields above. Verify the lockfile and exact diff. Do not create a tag yet.
4. Run `wails3 task bindings`, `npm run build`, and `scripts/check.sh` (source descriptions, documentation links, Go formatting/tests/vet, frontend tests/lint/typecheck). Also satisfy applicable acceptance gates. Generated changes outside release metadata must be investigated and handled separately, never silently staged or discarded.
5. Commit only the version files and `CHANGELOG.md` as `chore: release X.Y.Z`. Push the release branch to `origin`. Create the PR with `gh pr create --repo sandjaie/KubeSift --base main --head release/vX.Y.Z --title "chore: release X.Y.Z" --body-file <prepared-file>`. Fill `.github/pull_request_template.md` (there is currently no separate release template), adding release notes, every commit in the range, actual check results and artifact/readiness limitations.
6. Use `gh pr merge --auto --merge` for the release PR so integration ancestry is preserved. Require successful CI on its exact head and all repository review requirements; never use an administrative bypass. If auto-merge is unavailable, watch checks and merge normally only after they pass. Missing/pending checks are not success.
7. Poll PR state and checks about every 15 seconds for at most 30 minutes in a resumable long-running command, yielding output for progress updates. On failed CI, report its URL and stop for a fix on the release branch. Recheck the new head after a fix. On closure without merge or timeout, report the state and stop; do not start Phase B. Once merged, continue immediately.

### Phase B — tag, package, smoke, publish, back-merge

1. Check out `main` and pull with `--ff-only`. Verify its head is the intended PR merge commit; stop if another release has advanced it. Create annotated `vX.Y.Z` with this release's notes and push that tag to `origin`. On resume, verify any existing tag targets that exact commit; never move or replace a published tag.
2. Run the tagged GitHub signing command in [macOS delivery](#mac-app-store-delivery-for-every-release). It runs the Wails package task once, signs and notarizes the result, and prints the final ZIP digest. On failure retain the tag and resume from the failed gate.
3. Run the [current-Mac smoke test](#macos-distribution-rehearsal) on the signed app extracted from that exact ZIP. Record the tested desktop and integration versions and explicit kind contexts. A failed required smoke blocks publication.
4. Publish the exact ZIP used for acceptance, verifying its SHA-256 against the recorded digest. Keep the same bytes from smoke through publication. Publish with `gh release create vX.Y.Z <asset.zip> --verify-tag --title "KubeSift X.Y.Z" --notes-file <release-notes-file> --repo sandjaie/KubeSift`. Include actual signing/notarization limitations. If the release already exists, inspect it and upload a missing verified asset with `gh release upload`; do not overwrite a different existing asset or upload after failed smoke.
5. Check out `develop`, pull with `--ff-only`, merge `origin/main` and push `develop`. Preserve concurrent integration work; stop on conflicts needing product decisions. Verify `main` is an ancestor of `develop` and version/changelog content agrees. Report whether branch tips match exactly; do not claim equality when later integration work exists.
6. Only after successful publication and back-merge, delete the remote release branch and its merged local branch. Never delete `main` or `develop`.

Report the tag URL, release URL, asset name/checksum, validation results and branch synchronization status. On failure report the last completed step and remaining work; reruns inspect existing PR/tag/release state before creating anything.

An explicitly requested hotfix starts from `main`, uses `hotfix/*`, and follows the same validation, tag, package, smoke, publication and back-merge rules. Do not infer hotfix mode.

### Mac App Store delivery for every release

Use both tracks by default unless the maintainer requests GitHub only. For GitHub-only releases, complete step 1, verify the public GitHub download and refresh the GitHub links in the README and website. Skip Store submission and Store availability checks. When delivering both tracks, use the same clean annotated tag. The GitHub ZIP can ship while Apple reviews the Store build. Record the build number and submission URL alongside the GitHub release and checksum. An upload, submission or approval alone does not establish storefront availability.

1. For the GitHub track, set `KUBESIFT_DEVELOPER_ID` to the release team's Developer ID Application fingerprint and run `build/notarize-macos.sh`. The script uses the existing local Keychain profile `KubeSift-notary` (override with `KUBESIFT_NOTARY_PROFILE`), builds, signs, submits, staples and verifies the extracted ZIP with Gatekeeper. Use its output ZIP and digest for Phase B. Keep credentials in Keychain.
2. For the Store track, first inspect [KubeSift in App Store Connect](https://appstoreconnect.apple.com/apps/6845710403/distribution). Reuse the existing version, processed build or submission on retries. If the build has not been uploaded, use the signed-in release Mac. Set `KUBESIFT_STORE_PROFILE` to the matching Mac App Store provisioning profile, `KUBESIFT_STORE_APP_IDENTITY` to the team's Apple Distribution identity, and `KUBESIFT_STORE_INSTALLER_IDENTITY` to its **Mac Installer Distribution fingerprint** from `security find-identity -v`. Run `bash build/package-mac-app-store.sh --upload`. This produces a sandboxed app and signed installer, constructs an Xcode archive and uploads using Xcode's existing account. Running without the flag still only packages. On an interrupted upload, check processing status before retrying.
3. In App Store Connect, create or reuse the macOS version, enter the release notes and attach the processed build matching both version and build number. Preserve the published icon, light and dark screenshots, marketing/support/privacy URLs and review contact when still accurate. Check the sandboxed app's access to a user-selected kubeconfig and loopback port forwarding when those paths change. Retain free pricing and the current region exclusions (France and mainland China). KubeSift 0.5.0 uses standard TLS through Go in addition to OS encryption. Its approved privacy declaration is Data Not Collected. Reassess declarations if implementation, data practices or storefront coverage changes.
4. Select automatic release after approval, add the macOS version for review, then submit the draft. Verify **Waiting for Review** and retain the submission link. Check the submission once per day through review. Inspect any Apple messages if rejected and address the stated issue. If approved but pending developer release, release the authorized version. Allow for storefront propagation.
5. From the repository root run `python3 .github/scripts/prepare-pages.py X.Y.Z` to verify the exact version in Apple's public Mac catalog. Open the public product page on a Mac in an enabled storefront and verify its Get/download control (or install via the Mac App Store when available). Then run the same command with `--publish-links` to update README and landing page together. Review, merge and deploy the changes and verify both the public README and live website retain the GitHub download alongside the Store link. Refresh version-specific GitHub URLs for each release. Report the actual download verification and both public URLs.
