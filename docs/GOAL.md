# Goal

Build ResetWatch, a portable Go CLI and Bubble Tea dashboard for earned Codex resets and manual Claude reminders. Verify safely using fixtures and read-only live checks.

## Acceptance criteria

- [ ] Unit tests pass (`go test ./...`)
- [ ] Coverage is at least 70%
- [ ] Lint passes
- [ ] Build passes
- [ ] No security findings above `medium` and no committed secrets
- [ ] Independent review approves with no blocking findings
- [ ] Release notes and changelog are generated

## Definition of done

Forge runs the configured commands, security scanners, benchmarks, and an independent review after every iteration. The goal is met only when all machine checks pass and the reviewer approves. The machine-readable source of truth is `forge.config.json`.
