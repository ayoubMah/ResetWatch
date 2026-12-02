# ResetWatch v0.1.0

- Check your Codex sign-in, free usage resets, coverage, and local expiry times.
- See Codex and Claude deadlines and watcher history in the terminal dashboard.
- Enable Windows desktop reminders at sign-in with `resetwatch watch install`.
- Use `resetwatch notify test` to try a desktop reminder with any grant count.
- Opt in to Codex auto-redemption from a foreground watcher when you want it.

The six ZIP archives cover Windows, Linux, and macOS on AMD64 and ARM64.
Choose your platform and compare the archive's SHA-256 hash with `SHA256SUMS`
before extracting it. Linux and macOS users can run `chmod +x ./resetwatch`
if the ZIP extractor leaves the executable bit unset.

## Before publishing

- Run `forge gates` and check all six archives against `SHA256SUMS`.
- Exercise Windows sign-in task installation, status, notification, and removal
  with an isolated profile.
- Ask three first-time users to try the release and confirm that they can see
  a test notification within two minutes.
- Attach the ZIPs and `SHA256SUMS` to the GitHub release when publishing.

If a Windows installation needs to be removed or replaced, run
`resetwatch watch uninstall` before deleting the executable. Install the
replacement and rerun `resetwatch watch install` if you want reminders.
