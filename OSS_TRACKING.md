# OSS contribution tracking

Upstream: https://github.com/meshery/meshery

Tracking only; never merge this branch or base contribution PRs on it.

## Rules
- Verify upstream contribution and AI policies, instructions, PR template, CI and historical rejected PRs. Disclose AI assistance truthfully; respect assignment and approval rules.
- Select open, unassigned issues regardless of author association, without active competing PRs or claimed work; check timelines, comments, linked PRs and current code. Recheck before submission.
- One active upstream PR per organization. Independently base fixes on current upstream target; no stacked PRs. Minimal cohesive change with regression tests, no unrelated refactoring.
- Reproduce, run relevant tests and check fork CI without adding secrets. Record exact SHAs, commands, results and limitations. Do not claim unrun checks passed or submit if validation cannot be established.
- Review diff for scope, compatibility, style, test quality and security. Leave approval/merge to maintainers. Monitor own PR comments and CI and address substantive feedback; do not spam.
- Record issue selection, exclusions, PR links, reviews, CI, blockers and next steps here; no secrets or private details. Pursue an interview through appropriate hiring channels after accepted work.

## Log
- 2026-12-04: Upstream parent verified; tracking initialized. No new contribution submitted.

## 2026-12-04 — initial screening
- Initial open unassigned issue search identified member-authored #24424 and #24423. Check issue discussions, assignment rules, AI policy and existing PRs before selecting.
- No implementation or PR submitted; initial scan only.

## 2026-12-04 — follow-up screening
- #24424 and #24423 are claimed; maintainers explicitly require local reproduction/build and qualification before assignment. Help-wanted search returned 116 unassigned issues, 45 member-authored among first 100. #18980 has multiple claimants and a reported solution, #18976 has PR #18999, #18602 has PR #18620, and #10369 has related #10490 and maintainer coordination. Exclude pending genuine availability. No local checkout (github.com DNS fails). Do not submit without required assignment and validation.

- Further timeline checks: #21453 explicitly assigned in maintainer discussion despite no assignee search result; #10924 and #10883 have claimants; #12522 reportedly no longer reproducible and underlying encoder removed (not independently verified). Exclude. No changes to source.

## 2026-12-04 — revised workflow
- User removed the maintainer-authorship eligibility restriction; all issue authors may qualify. Repository-specific approval, no duplicate/claimed work, independent PR base, tests and CI gates remain unchanged.
- The hourly schedule is read-only PR status notification; no repository writes, implementation, CI triggers, reviews or tracking updates from the schedule. Implementation, validation and PR creation are separate interactive work.

## 2026-12-04 — cycle 20: Meshery merge gate
- #24593 has PR #24600; #24608 #24610/#24676/#24812; #24695 #24696; #24947 #24948; #24153 #24154. First 100 open PRs also show extensive overlap for recent CLI/UI issues. #22630 #22631, #23163 #23164 pending maintainer handoff, #18545/#11028 other contributors requested work, #14742 maintainer put on hold.
- Current AGENTS.md lines 1–11 and 508–516 require functional PRs to be raised through no-mistakes with head-bound review/test/document attestation; docs-only and CI-only exemptions exist. DCO sign-off required. Local command -v no-mistakes returned nothing, git ls-remote failed DNS; Go installed. Do not bypass or fabricate attestation. Functional contributions blocked here until compliant toolchain is available. No source patch or upstream PR.

## 2026-12-04 — cycle 80
- Cycle 80: exact issue PR searches found existing PRs for #24593 (#24600), #24695 (#24696), #24608 (#24610/#24676/#24812), #24911 (#24912), #24947 (#24948), #24825 (#24826), #24650 (#24655), #24971 (#24972), #24969 (#24970), #24965 (#24964), #24916 (#24929), #24904 (#24906), #24882 (#24883/#24891), #24347 (#24351). Direct PR status confirmed #24972/#24970/#24964/#24929/#24906/#24891/#24351/#24948 all open. No duplicate submissions. Current AGENTS.md confirms no-mistakes head-bound review/test/document attestation and DCO, max three runs; docs/CI exceptions. Local command lookup found no no-mistakes, and git ls-remote failed DNS. No functional change.
