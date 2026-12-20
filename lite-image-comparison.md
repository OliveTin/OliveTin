# #1234 "Lite docker release": what Alpine gains and loses, and the options that keep Fedora

Issue: https://github.com/OliveTin/OliveTin/issues/1234
Proposed image: https://github.com/loorisr/olivetin-docker-lite (`ghcr.io/loorisr/olivetin-lite`)

## 1. What each image contains

| | Official (`Dockerfile.multiarches`) | Lite (loorisr, Alpine 3.25) |
|---|---|---|
| Base | `fedora-minimal:44` (glibc, microdnf) | `alpine:3.25` (musl, busybox, apk) |
| Size, linux/amd64, **compressed** (measured from registry manifests) | **155 MiB** | **13 MiB** |
| Size, uncompressed (from the issue / lite README) | ~445 MB | ~32–50 MB |
| Shell / userland | bash, GNU coreutils (from fedora-minimal) | bash, busybox |
| Bundled tools | docker CLI, docker compose plugin, kubectl, apprise (Python), git, jq, openssh-clients, ping (iputils), shadow-utils | openssh-client, ca-certificates, tzdata. Nothing else. |
| Timezone data | Not included (docs say `TZ` does not work) | Included, so `TZ=` works |
| Default `/config/config.yaml` and example entities | Yes | **No.** A fresh volume starts with no config. |
| Helper actions (`olivetin-get-theme`, `-get-dashboard-icons`, `-get-git-repo`, `-setup-easy-ssh`) | Yes | **No.** Three of the four also need git, which isn't installed. |
| `/opt/backupScript.sh` demo | Yes | No |
| Healthcheck | `curl … /readyz` | `wget … /readyz` (busybox) |
| Platforms | linux/amd64, linux/arm64 | linux/amd64, linux/arm64 (the Dockerfile also handles armv7) |
| How the OliveTin binary gets in | Built by GoReleaser in the release | Downloads the release tarball and checks it against `checksums.txt` |
| SBOM / provenance attestations | Yes (`dockers_v2 sbom: true`) | No |

### Where the official image's 155 MiB goes (compressed amd64 layers, in Dockerfile order)

| Layer | MiB |
|---|---|
| fedora-minimal:44 base | 54 |
| `microdnf install` iputils, openssh-clients, kubernetes-client, shadow-utils, apprise, jq, git | 71 |
| docker CLI | 11 |
| docker compose plugin | 11 |
| OliveTin binary + webui + small files | ~7 |

The bundled tools (~93 MiB) are **60%** of the image, and the base is 35%. About 90% of the gap between the two images comes from the tools, not from Fedora vs Alpine. The Fedora base costs about 50 MiB over Alpine, and that part is fixed.

## 2. What switching to Alpine gains

1. **Size.** 13 vs 155 MiB to pull, and ~10x less disk. This matters on SD-card Raspberry Pis, slow links, and registries with pull limits.
2. **Fewer scanner findings.** Fewer packages means fewer CVE hits in Trivy, Grype or Docker Scout. A lot of OliveTin's Fedora findings come from Python (apprise), git/perl and kubectl, none of which most users run.
3. **TZ works out of the box**, because tzdata is installed. The official image's docs currently tell users this doesn't work.
4. **32-bit ARM is possible.** Alpine still ships armv6/armv7 images. Fedora dropped armhfp in F37, so a Fedora image can never cover the `goarm` 5/6/7 binaries we already build. That said, the lite image's own build also only publishes amd64/arm64 today.
5. **Faster cold starts and Kubernetes rollouts.** Mostly a side effect of the smaller pull.
6. **It works well with a hardened setup.** The example compose uses `read_only`, `cap_drop: ALL` and `no-new-privileges`. That isn't really Alpine-specific, but a small image makes it easier to reason about.

## 3. What switching to Alpine loses (or changes)

1. **musl instead of glibc.** OliveTin itself is fine because it's built `CGO_ENABLED=0`. But any prebuilt glibc binary a user copies or bind-mounts in fails with a confusing `not found`. That includes vendor CLIs and many tarball installs.
2. **busybox instead of GNU userland.** User scripts behave subtly differently: `date -d` formats, `grep -P` (missing), `sed -i` edge cases, `ps` and `timeout` flags, `readlink -f`/`realpath` options. Action scripts written and tested on a normal Linux host can break quietly. This is the biggest support cost.
3. **Docs written for Fedora.** `reference/containerInstallPackages.adoc` teaches `microdnf install`. Package names differ too (`openssh-clients` vs `openssh-client`, `bind-utils` vs `bind-tools`, `iputils` vs busybox `ping`). Every "install X in the container" answer would need two versions.
4. **Packaging and security tracking.** Fedora RPMs are GPG-signed and backed by Fedora's security tracking, with errata from a large distro team. Alpine's apk is signed too, but its security team is smaller and community packages (Python, kubectl and so on) get patched less consistently. Fedora's ~13-month releases mean a base bump about twice a year. Alpine branches get ~2 years of main-repo support, so this point is roughly even.
5. **The lite image drops features, not just weight.** No docker, compose, kubectl, apprise, git, jq, ping. No default config, example entities, helper actions or demo backup script. Docs pages that assume these (`aftercompletion.adoc` apprise, `action_examples/docker-proxy.adoc`, `solutions/k8s-control-panel-hosted`, the theme and icon helpers) won't work on it. A fresh install shows an empty OliveTin instead of the example dashboard.
6. **musl's DNS resolver** has historically handled `search`/`ndots` and large responses differently from glibc. musl 1.2.4+ added TCP fallback, but edge cases still show up in Kubernetes clusters with many search domains.
7. **Two base distros to maintain**, if both images ship. Two Dockerfiles, two sets of package names, two sets of CVE triage, and Renovate tracking both bases.
8. **Supply-chain parity.** As written, the lite build fetches artifacts from a GitHub release after the fact, outside GoReleaser. If we adopt it, it should be built inside our GoReleaser `dockers_v2` run so it gets the same SBOM and provenance attestations.

## 4. Ways to stay on Fedora and still get most of the size win

Most of the bloat is the tools, so a lite image doesn't need Alpine. Options, roughly from least to most effort:

### A. Trim the existing image (no new tag)
- Replace `git` with `git-core`. The `git` package pulls in perl and perl-Git, while `git-core` is just the binary.
- Keep `--setopt=install_weak_deps=0` everywhere (already done).

This saves a little but doesn't change what kind of image it is. Worth doing regardless.

### B. `latest-lite` on `fedora-minimal:44`
Same Dockerfile, but the second `microdnf install` only adds `openssh-clients` and (optionally) `tzdata`, and the docker/compose stages are skipped. Expected size is about **~60 MiB compressed**: the 54 MiB base plus ~7 MiB of OliveTin. Not measured, but the numbers add up from the layer table above.

- Gains: ~60% smaller, one distro, the existing `microdnf` docs still apply, glibc, GNU coreutils.
- Loses: still ~4–5x bigger than Alpine, because fedora-minimal carries microdnf, libdnf, rpm and their dependencies.

### C. `latest-lite` as a Fedora "distroless" rootfs (`--installroot` into `scratch`)
Use a Fedora build stage to install only the runtime packages into an empty root, then copy that into `FROM scratch`:

```dockerfile
FROM registry.fedoraproject.org/fedora-minimal:44 AS rootfs
RUN microdnf install -y --installroot=/rootfs --releasever=44 --nodocs \
      --setopt=install_weak_deps=0 --noplugins \
      bash coreutils-single openssh-clients ca-certificates tzdata shadow-utils \
 && microdnf --installroot=/rootfs clean all

FROM scratch
COPY --from=rootfs /rootfs/ /
# ...then the same OliveTin COPY/USER/ENTRYPOINT lines as today
```

Expected size: roughly **15–25 MiB compressed** (an estimate: I couldn't build it here because the Fedora mirrors aren't reachable from this environment). That's within about 2x of Alpine.

- Gains: Fedora-signed RPMs, glibc, GNU coreutils, Fedora's security tracking, one ecosystem, the same package names as the full image, a far smaller scanner surface, and SBOM tools still see an rpmdb (if `/var/lib/rpm` is kept).
- Loses: no package manager inside the image, so the `microdnf install` docs don't apply to `-lite` (users extend it with a `FROM` instead). Slightly more Dockerfile complexity. Still no 32-bit ARM.

This option keeps nearly everything Alpine offers and loses almost none of what Fedora offers.

## 5. Recommendation

| Option | Compressed size | Distro count | Keeps Fedora strengths | 32-bit ARM | Effort |
|---|---|---|---|---|---|
| Status quo | 155 MiB | 1 | Yes | No | none |
| A. trim | ~145 MiB (est.) | 1 | Yes | No | trivial |
| B. fedora-minimal lite | ~60 MiB (est.) | 1 | Yes | No | low |
| **C. Fedora installroot lite** | **~15–25 MiB (est.)** | **1** | **Yes** | No | medium |
| Alpine lite (#1234) | 13 MiB (measured) | 2 | No | Possible | medium + ongoing |

Do **A** now. Ship **C** as `latest-lite` / `<tag>-lite` from the same GoReleaser `dockers_v2` run, with SBOM and attestations. Include the default `config.yaml`, entities and `tzdata` so a fresh lite install behaves like the full one apart from the missing tools. Document lite as "no docker, kubectl, apprise or git. Extend with `FROM` if you need them."

The only thing Alpine offers that C doesn't is 32-bit ARM. Those users already have the `OliveTin-linux-arm*.tar.gz` and `.deb` packages, so that alone doesn't seem worth a second distro.
