# PR Introduction

First of all, thank you for considering to raise a pull request!

Don’t be afraid to ask for advice before working on a contribution. If you’re thinking about a bigger change, especially that might affect the core working or architecture, it’s almost essential to talk and ask about what you’re planning might affect things.  Some of the larger future plans may not be documented well so it’s difficult to understand how your change might affect the general direction and roadmap of this project without asking.

The preferred way to communicate is probably via Discord or GitHub issues.

Helpful information to understand the project can be found here: [CONTRIBUTING](https://github.com/OliveTin/OliveTin/blob/main/CONTRIBUTING.adoc)

^^^ please delete the lines above when raising a PR to keep the request to the bare essentials ^^^

# Checklist
Please put a X in the boxes as evidence of reading through the checklist.

- [ ] I have read the [CONTRIBUTING](https://github.com/OliveTin/OliveTin/blob/main/CONTRIBUTING.adoc) guide
  - [ ] I considered the "3 line" suggestion.
  - [ ] I followed the "1 logical change" rule.
- [ ] I have forked the project, and raised this PR on a feature branch.
- [ ] I ran the `pre-commit` hooks, and my commit message was validated.
- [ ] I installed the pre-push hook (`pre-commit install --hook-type pre-push`) and integration tests pass on push when relevant files changed.
- [ ] `make -wC service compile` runs without any issues.
- [ ] `make -wC service codestyle` runs without any issues.
- [ ] `make -wC service unittests` runs without any issues.
- [ ] `make -wC frontend codestyle` runs without any issues.
- [ ] `make -w frontend-unittests` runs without any issues.
- [ ] `make -w it` runs without any issues.
- [ ] If this change touches authentication, authorisation, command execution, templates, config loading, file access or unauthenticated code, I followed [SECURE_CODING.md](https://github.com/OliveTin/OliveTin/blob/main/SECURE_CODING.md).
- [ ] If this is a security fix or hardening, I added a test that fails without the change, and listed the variants I checked below.
- [ ] I understand and accept the [AGPL-3.0 license](LICENSE) and [code of conduct](CODE_OF_CONDUCT.md), and my contributions fall under these.

# Variants checked
For security fixes and hardening only: list each place the same rule applies (other entry points, outputs, credential types, and behaviour after reload, logout or removal), and whether it was affected, fixed in this PR, or already safe. Delete this section otherwise.
