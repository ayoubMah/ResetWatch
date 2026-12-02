# ResetWatch roadmap

## Next milestone · Background watching on all three desktops

**Proposed release v0.4.0.** Sign in to Codex, save your preferences, and close
the terminal. On Windows, Linux, and macOS, the installed watcher should keep
running in your user session and try to redeem eligible free Codex resets in
their final **60 seconds**.

Today the CLI and TUI can be built for all three platforms. Windows has an
installed sign-in watcher and desktop notifications. The Linux and macOS CLIs
have sign-in watcher commands and both support foreground watching. Native
desktop qualification is part of this milestone.

| Platform | Release target | First environment to qualify |
| --- | --- | --- |
| Windows | Keep Task Scheduler, desktop notifications, and the same setup flow | Windows AMD64 |
| Linux | User-level systemd watcher and basic desktop alerts on a compatible session | Ubuntu 24.04 with GNOME on AMD64 |
| macOS | Per-user LaunchAgent and basic desktop alerts in the signed-in desktop session | Apple Silicon Mac |

Codex keeps the official browser sign-in, read-only grant check, and saved
auto-redemption choice. First-run setup preselects auto-redemption and applies
it when the user confirms. Claude keeps its manual expiry and the link to
Usage for redemption. [Codex App Server](https://developers.openai.com/codex/app-server#earned-rate-limit-resets-chatgpt) · [Claude limit resets](https://support.claude.com/en/articles/17007452-what-is-a-limit-reset)

## Delivery order

1. **Validate the foreground flow on Linux and macOS.** On each target desktop,
   exercise browser sign-in, local-time expiry display, a foreground watcher
   with the TUI closed, and sign-out. Use fixtures for auth lifecycle tests and
   a read-only live check to confirm grant detection on each platform.
   The [Foreground checks workflow](.github/workflows/ci.yml) runs the fixture
   suite on Windows AMD64, Linux AMD64, and macOS ARM64. Desktop browser sign-in
   and a real terminal session are separate smoke checks.
2. **Qualify Linux `watch install`, `watch status`, and `watch uninstall`.**
   The CLI implements a per-user systemd service. Verify repeat installation,
   sign-in startup, and clean removal on the target desktop. A Linux
   installation without a usable user service manager can use the foreground
   watcher.
   [systemctl user services](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html)
3. **Qualify the macOS watcher.** The CLI implements a per-user LaunchAgent.
   Verify startup after login, status, and removal from a normal signed-in
   desktop account. Document the background-item and notification settings
   users see during setup. [Apple LaunchAgents](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html)
4. **Add basic alerts on the tested Linux and macOS desktops.** The Linux CLI
   implements `notify test` through `notify-send`. Verify the sample on a
   graphical desktop, then connect it to Linux deadline reminders. Try
   an AppleScript notification for the macOS sample. Record blocked or
   unavailable delivery in Activity and keep the watcher running. Claude
   alerts can show the Usage URL as plain text.
   [Desktop Notifications Specification](https://specifications.freedesktop.org/notification/latest/) · [AppleScript notifications](https://developer.apple.com/library/archive/documentation/LanguagesUtilities/Conceptual/MacAutomationScriptingGuide/DisplayNotifications.html)
5. **Publish downloadable builds on GitHub Releases.** Build versioned
   Windows ZIPs and Linux/macOS tarballs with `SHA256SUMS`. Preserve the
   executable bit in the tarballs. Verify the download and installation
   from the release artifacts on each target desktop, then publish the
   tested OS versions and architectures in the release notes.
   Label additional cross-built assets as previews until they pass a native
   smoke test. [GitHub Releases](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)

## Release checks

- The installed watcher starts under the same user and opens the same
  ResetWatch profile and official Codex sign-in as the TUI. Test launch
  without the interactive shell's `PATH`, including a user-installed Codex
  CLI and custom `CODEX_HOME` and `RESETWATCH_HOME` paths. Keep authentication
  inside Codex.
- The TUI and `watch status` show whether the watcher is running and surface
  missing Codex or a failed startup. Reinstall and uninstall handle paths
  with spaces and preserve saved preferences and history.
- Offline fixtures verify a read-only check, dry-run, the final-minute
  boundary, same-key retries, and duplicate prevention. Test both a resume
  within the window and an outage that spans expiry. For a known grant, a
  missed deadline should appear in Activity. Use read-only methods with live
  accounts during testing.
- Run Forge gates and native smoke tests on the three named environments.
  The README explains how to start and stop each watcher and the need for
  an awake, online machine during the final minute.

## Follow-up milestones

- Rich Linux and macOS notifications with actions, plus macOS signing or
  notarization if distribution testing calls for it.
- Homebrew and other package-manager installs once release artifacts have
  a repeatable build and verification process.
- Expand support to more Linux desktops, init systems, and CPU architectures
  as they get native test coverage.
- Revisit Claude automation when a supported grant interface can be verified.
