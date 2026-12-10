# Security Advisory Duplicates — Maintainer Guide

This document lists known duplicate security advisory clusters for [OliveTin/OliveTin](https://github.com/OliveTin/OliveTin). When triaging new reports, check here and [open advisories](https://github.com/OliveTin/OliveTin/security/advisories) before accepting.

**Duplicate policy:** the earliest reporter on the canonical advisory receives primary credit. Later reporters are credited on the canonical advisory when closed as duplicates. See [SECURITY.md](../SECURITY.md).

## Triage checklist

1. Search open advisories for the same component and attack path.
2. Match against clusters below.
3. If duplicate: close the newer advisory, link to canonical, add reporter to canonical credits.
4. If unique: accept, patch on a private branch, reassess CVSS with OliveTin context (see SECURITY.md — OliveTin is intentional RCE by design).
5. Merge fix to `next`, publish advisory, credit reporters in advisory body (not commit message).

Keep each advisory's status tag up to date throughout (see below).

---

## Status tags

Every advisory in triage or draft has one `[status:...]` tag at the end of its summary, so maintainers and reporters can see where it is. Set it with `scripts/ghsa_status.py <GHSA-ID> <status>`, and check all advisories with `scripts/ghsa_status.py --list` (it exits non-zero if any tag is missing, unknown, or left on a published or closed advisory).

| Status | Advisory state | Set when |
|--------|----------------|----------|
| `pending-review` | triage | A new report arrives and has not been decided yet. |
| `awaiting-reporter` | triage or draft | Questions have been asked and the reporter's reply is needed. |
| `accepted` | draft | The report is accepted and a fix is not yet ready for review. |
| `feedback-on-fix` | draft | The fix PR is open in the private advisory fork, waiting for review or merge. |
| `pending-release` | draft | The fix is merged to `next` and is waiting for a release before publishing. |

Remove the tag with `scripts/ghsa_status.py <GHSA-ID> clear`:

- before publishing an advisory;
- before closing an advisory;
- before requesting a CVE, so the tag does not end up in the CVE record.

---

## shellAfterCompleted command injection

**Canonical:** [GHSA-vc6p-m6vx-6cwq](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-vc6p-m6vx-6cwq) — reporter **knight-yagami** (2026-03-04)

Untrusted command output or template variables interpolated into `shellAfterCompleted` and executed via `sh -c`.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-vc6p-m6vx-6cwq | knight-yagami | closed (canonical) | Original report |
| GHSA-v5gc-hqpq-227p | 0xkakash1 | closed (duplicate) | Output template variant |
| GHSA-m7wr-wj5j-7459 | Ryu7zz | duplicate | Webhook `exec` → output → `shellAfterCompleted` |
| GHSA-cjxm-x848-6vmc | Yesuhei | duplicate | Missing shell safety on after-completion |
| GHSA-j9p9-36jc-2v8w | anushkavirgaonkar | duplicate | Same root cause |

**Fix:** shell-quote `output`/`exitCode` before template render; block `shellAfterCompleted` for webhook-tagged actions.

**CVSS note:** requires admin-configured `shellAfterCompleted` and attacker influence on output — typically PR:H not PR:N.

---

## OAuth2 state map memory exhaustion (DoS)

**Canonical:** [GHSA-xpxj-f2fm-rqch](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-xpxj-f2fm-rqch) — reporter **knight-yagami** (2026-03-04)

Unauthenticated `/oauth/login` grows `registeredStates` without TTL or cap.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-xpxj-f2fm-rqch | knight-yagami | closed (canonical) | Original report |
| GHSA-cj96-c55v-2f3c | Dredsen | duplicate | Same unbounded map |

**Fix:** TTL sweep (match 15-minute cookie MaxAge), max map size, cleanup on failed callback.

**CVSS note:** unauthenticated DoS — reported 7.5 is appropriate.

---

## URL argument type — unrestricted URI schemes (SSRF / file read)

**Canonical:** [GHSA-45pc-w4ph-hrq4](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-45pc-w4ph-hrq4) — reporter **fg0x0** (2026-03-09)

`url` type accepts `file://`, `gopher://`, etc. Blocked in `shell:` mode but still validated weakly for `exec:` actions.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-45pc-w4ph-hrq4 | fg0x0 | closed (canonical) | Original report |
| GHSA-cchg-25m4-q6rj | anushkavirgaonkar | duplicate | Same scheme validation gap |

**Fix:** allowlist `http`/`https` in `typeSafetyCheckUrl`.

**CVSS note:** admin must configure `exec:` action passing URL to external tool — PR:H.

---

## Custom `regex:` argument type in shell actions

**Canonical:** [GHSA-xc5w-4v5w-7x65](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-xc5w-4v5w-7x65) — reporter **Ayantaker** (2026-05-06)

`regex:` types not in shell denylist; partial `MatchString` allows injection suffixes.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-xc5w-4v5w-7x65 | Ayantaker | canonical | Missing denylist entry |
| GHSA-gvxq-7gvp-4ggr | anushkavirgaonkar | duplicate | Unanchored partial match |

**Fix:** deny `regex:` in shell mode; enforce full-string match for custom regex types.

---

## Shell denylist incomplete (post CVE-2026-27626)

**Canonical:** [GHSA-c26w-h42g-jfp9](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-c26w-h42g-jfp9) — reporter **sec-reex** (2026-07-03)

CVE-2026-27626 added `password` to denylist only; `html`, `confirmation`, and choiceless `checkbox` still skip validation and are allowed in `shell:` actions.

**Fix:** extend `checkShellArgumentSafety` denylist.

---

## StartActionAndWait logs ACL bypass

**Canonical:** [GHSA-jm28-2wcr-qf3h](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-jm28-2wcr-qf3h) — reporter **offset** (2026-03-12)

`StartActionAndWait` / `StartActionByGetAndWait` return full log output without `logs` ACL check.

No known duplicates.

**Fix:** apply `isLogEntryAllowed` before returning `LogEntry`.

**CVSS note:** requires authenticated user with `exec` but not `logs` — typically 4.3–5.3 not 6.5.

---

## PasswordHash argon2 resource exhaustion / login lockout

**Canonical:** [GHSA-pc8g-78pf-4xrp](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-pc8g-78pf-4xrp) / CVE-2026-28342 — reporter **fg0x0** (2026-02-25)

Unauthenticated `PasswordHash` performs Argon2id hashing. Fixed in CVE-2026-28342 by a 10-slot semaphore shared with `LocalUserLogin`. Later reports argue that saturating the shared pool denies logins; this is the intended fail-fast trade-off and is not accepted as a separate vulnerability.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-pc8g-78pf-4xrp | fg0x0 | published (canonical) | Unbounded memory; fixed by semaphore |
| GHSA-j746-2pj2-p94h | 0xkakash1 | closed | CPU exhaustion, post-fix |
| GHSA-r2h8-8h64-fxx8 | offset | closed | Shared pool denies `LocalUserLogin` |
| GHSA-p7jx-32j2-jq49 | fg0x0 | closed | Shared pool denies `LocalUserLogin` |
| GHSA-8656-625g-3h52 | muzi5622 | closed | Shared pool denies `LocalUserLogin` |

**Why not accepted:** the endpoint is intentionally unauthenticated (documented hashing utility, needed before any user exists); worst case is bounded at ~640 MiB and 10 concurrent hashes; login refusal lasts only while the flood is sustained, with no bypass or C/I impact. Volumetric floods belong to reverse-proxy rate limiting.

---

## DoS triage

Public criteria are in [SECURITY.md](../SECURITY.md) under "Denial of service (DoS) reports". In short: accept **crash or hang**, **amplification**, and **unbounded growth**; reject load that is proportional to traffic, bounded, fails gracefully and recovers by itself. Fix with bounds (semaphores, caps, TTL or eviction, limits on evaluation cost), not in-service rate limiting.

Previous decisions, for reference:

| GHSA | Outcome | Rule |
|------|---------|------|
| GHSA-45m3-398w-m2m9 | published | Crash: concurrent map writes in OAuth2 state handling |
| GHSA-fwhj-785h-43hh | published | Crash: nil pointer from invalid bindings or log references |
| GHSA-pc8g-78pf-4xrp | published | Amplification: about 64 MB of Argon2id memory per `PasswordHash` request; fixed with a 10-slot semaphore |
| GHSA-xpxj-f2fm-rqch | published | Unbounded growth: OAuth2 state map; fixed with TTL and cap |
| GHSA-j746-2pj2-p94h, GHSA-p7jx-32j2-jq49, GHSA-r2h8-8h64-fxx8, GHSA-8656-625g-3h52 | closed | Proportional and bounded: `PasswordHash` floods are capped by the semaphore and fail fast with `ResourceExhausted` |
| GHSA-gc8x-fjw2-wghv | closed | Proportional and bounded: `ValidateArgumentType` regex uses Go's linear-time RE2 engine, so cost grows only with request size; hardened anyway |

**CVSS note:** push back on `A:H` when an attack needs a very large number of requests before it has an effect; operators will notice network and CPU load first.

---

## RestartAction reuses stale bindings after a config reload

**Canonical:** [GHSA-mgr4-8mh8-frw7](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-mgr4-8mh8-frw7) — reporter **0xRrudy** (2026-10-29)

`RestartAction` ran the binding saved in the old log entry, so after a hot reload it could restart a removed action, or run the old command and ACLs of an action whose ACLs were tightened.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-mgr4-8mh8-frw7 | 0xRrudy | canonical | Removed action and tightened ACL cases |
| GHSA-w8ph-8qcm-h74w | ITALICOder | duplicate | Same issue, removed action case |

**Fix:** look up the log entry's binding ID in the current action map, return NotFound if it is gone, and run the current binding.

**Not a duplicate:** GHSA-p443-p7w5-2f7f (RestartAction lost the caller's identity), and reports about hot reload keeping auth state such as API keys.

---

## Required justification skipped

**Canonical:** [GHSA-5jwv-37px-7hmc](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-5jwv-37px-7hmc) — reporter **Khattak761** (2026-09-04)

Ways to run an action that requires a justification without giving one. Not accepted as a vulnerability: the justification is a note in the logs, not an access control. The user already has `exec` on the action, and is still logged under their own username.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-5jwv-37px-7hmc | Khattak761 | closed (canonical) | `StartActionByGet` / `StartActionByGetAndWait` skip the check |
| GHSA-cwqr-6xvr-ch27 | joostgrunwald | closed | Same endpoints, plus a client-supplied `provider: system` header with trusted-header auth |

**Fix (public, as a bug):** the `StartActionByGet*` methods check the justification like `StartAction`, and trusted-header auth no longer reads a `provider` header.

**Why not accepted:** no change to who can run what; ACLs still match the real username and usergroup. Close new reports here unless they show a justification bypass that also grants a permission the user did not have.

---

## Theme installer clones into the served `custom-webui` directory

**Canonical:** [GHSA-88r5-pjqv-x97h](https://github.com/OliveTin/OliveTin/security/advisories/GHSA-88r5-pjqv-x97h) — reporter **ashish-bhangale** (2026-10-22)

Before 3000.23.0, the shipped example "Get OliveTin Theme" action was guest-runnable, and it clones a caller-chosen repository into `custom-webui/themes/`. Symlinks in the repository were followed when serving `/custom-webui/`. SSRF through the same clone is the same entry point.

| GHSA | Reporter | Status | Notes |
|------|----------|--------|-------|
| GHSA-88r5-pjqv-x97h | ashish-bhangale | canonical | Symlink file disclosure |
| GHSA-fj56-73f3-g6mx | ITALICOder | duplicate | Same symlink file disclosure |
| GHSA-g7cp-rmq4-7jp6 | ITALICOder | duplicate | SSRF via the same guest-reachable clone |

**Fix:** serve `custom-webui` and read theme CSS through an `os.Root`, so nothing outside `custom-webui` is served. Since 3000.23.0, the shipped example config no longer lets guests run actions like the theme installer.

**Out of scope:** inspecting or vetting theme repository contents. Administrators are responsible for what they clone.

---

## Easy to confuse (not duplicates)

| Topic | Advisories | Distinction |
|-------|------------|-------------|
| OAuth2 state DoS vs OAuth2 auth bypass | GHSA-xpxj vs GHSA-3v7p | DoS fills state map; bypass spoofs `authHttpHeaderUsername` |
| `shellAfterCompleted` vs direct `shell` injection | GHSA-vc6p vs GHSA-49gm | Second-order via output vs first-order argument injection |
| `ValidateArgumentType` enumeration | GHSA-f637 vs GHSA-x6q3 | Same issue; GHSA-f637 published |
