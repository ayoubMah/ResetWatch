# Agent instructions

This repository is managed by Forge, an autonomous goal-driven harness.

## Goal

Build ResetWatch, a portable Go CLI and Bubble Tea dashboard for earned Codex resets and manual Claude reminders. Verify safely using fixtures and read-only live checks.

## Project profile

go

## Commands

- install: `go mod download`
- test: `go test ./...`
- coverage: `go test -coverpkg resetwatch/... -coverprofile coverage.out ./... && go tool cover -func coverage.out`
- lint: `go vet ./...`
- build: `go build ./...`
- benchmark: `go test -bench . -run "^$" ./...`

## Rules

- Use the repository's existing language, build system, package manager, and conventions.
- Prefer the project's native toolchain and a minimal dependency set.
- Every behavior change needs a test at the appropriate level: unit, integration, or end-to-end.
- Tests and benchmarks must be deterministic and offline.
- Do not weaken tests, benchmarks, or acceptance criteria to make a gate pass.
- Never commit secrets or machine-specific paths.
