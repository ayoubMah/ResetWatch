# ResetWatch 🐦‍⬛

**You earned a free reset. You forgot it was there. Now it's gone.**

**ResetWatch catches expiring Codex resets for you.** Sign in once and save
setup with auto-redemption enabled. ResetWatch finds your banked grants through
the official Codex App Server, shows what they cover, and starts trying to redeem
each eligible free reset in its **final 60 seconds**. On Windows, the watcher can
keep going after you close PowerShell. [Codex App Server](https://developers.openai.com/codex/app-server#earned-rate-limit-resets-chatgpt)

**Why Claude is manual.** Anthropic puts the expiry and the redemption button
in Claude's Usage settings. We haven't verified a supported interface ResetWatch
can use to read or redeem those grants. Press **l** to open Claude Usage, enter
the expiry, and ResetWatch will remind you when it's time to redeem it there.
[Claude limit resets](https://support.claude.com/en/articles/17007452-what-is-a-limit-reset)

![Illustrated ResetWatch demo showing a sample deadline and its desktop reminder](docs/demo.gif)

| Provider | Find free resets | What ResetWatch can do |
| --- | --- | --- |
| **Codex** | Reads your banked grants through the official Codex CLI | Show countdowns, remind you, and redeem eligible free grants when enabled |
| **Claude** | You enter the expiry from Claude Usage | Show a countdown and remind you to redeem it on Claude's site |

## Get the crow on watch

Install Go 1.24.3 or later and put the Codex CLI on PATH if you use Codex.
ResetWatch can reuse your local Codex sign-in. [Official Codex CLI](https://developers.openai.com/codex/cli/) · [Codex App Server](https://developers.openai.com/codex/app-server)

Build and launch from PowerShell.

```powershell
git clone https://github.com/ayoubMah/ResetWatch.git
cd ResetWatch
go build -o resetwatch.exe ./cmd/resetwatch
.\resetwatch.exe
```

1. Press **c** to connect Codex through the official ChatGPT browser flow if
   prompted. Press **l** to open Claude Usage and add a manual deadline.
2. Automatic Codex redemption starts selected. Press **a** to turn it off if
   you prefer reminders.
3. Press **Enter** to save. On Windows, that also starts the background
   watcher. Press **Esc** to open the dashboard without saving.

Already set up? Use **3 Settings** to change your saved preferences.

**Just looking?** Press **s** for a two-minute countdown with sample data.
On Windows, press **t** in the sample to send a labeled test notification.
Press **s** again to return to the dashboard.

On Linux and macOS, build with `go build -o resetwatch ./cmd/resetwatch` and
launch `./resetwatch`. Run `./resetwatch run` in a separate terminal or
install the sign-in watcher on [Linux](#watch-in-the-background-on-linux)
or [macOS](#watch-in-the-background-on-macos).

## At the keyboard

- **1 Overview** shows both providers, banked Codex resets, and their countdowns.
- **2 Activity** shows what the watcher did and when.
- **3 Settings** lets you toggle providers and automatic Codex redemption, enter
  a Claude deadline, manage the Windows watcher, and send a test notification.

Use **Tab** to switch views, **↑/↓** to scroll or select a setting, **Enter** to
apply a setting, and **q** to quit. Press **r** to refresh.

To sign out, open **3 Settings**, select **Sign out of Codex**, and confirm.
This signs out the shared local Codex CLI and turns off Codex tracking and
auto-redemption in ResetWatch. Press **c** to reconnect. You can enable
auto-redemption again in Settings.

For a quick, read-only snapshot, run `.\resetwatch.exe check` in PowerShell.

## Close the terminal. Keep the watch.

```powershell
.\resetwatch.exe watch install
.\resetwatch.exe watch status
```

You can also start the watcher in the dashboard's **Settings** view. The
Windows task applies your saved settings now and at your next sign-in.
Use `watch uninstall` to stop and remove it. Rerun `watch install` after
upgrading ResetWatch or moving ResetWatch or the Codex CLI, so the task starts
the current executable. [Windows Task Scheduler](https://learn.microsoft.com/en-us/windows/win32/taskschd/starting-an-executable-when-a-user-logs-on)

Reminders appear under **ResetWatch** in Windows Notification Center, with the
deadline and reset name on separate lines. Claude reminders include an
**Open Claude Usage** button. Windows controls banner display through its
notification settings. [Windows app notifications](https://learn.microsoft.com/en-us/windows/apps/develop/notifications/app-notifications/app-notifications-content)

## Watch in the background on Linux

From a normal signed-in Linux account with a systemd user service manager,
build or install ResetWatch at a stable path and use these commands.

```sh
./resetwatch watch install
./resetwatch watch status
journalctl --user -u 'resetwatch-*.service'
```

The service starts now and at sign-in, using the same profile and Codex
sign-in as the CLI. Re-run `watch install` after moving ResetWatch, updating
Codex's path, or changing `CODEX_HOME`. Use `watch uninstall` to stop and
remove the service. Linux watcher events appear in Activity and the user
journal. If your session has no systemd user manager, use `./resetwatch run`
in a terminal. [systemctl user services](https://www.freedesktop.org/software/systemd/man/latest/systemctl.html)

To try a sample desktop alert, run `./resetwatch notify test` from a signed-in
graphical Linux session. The command uses `notify-send`, which is available
in the `libnotify-bin` package on Ubuntu and Debian. Linux deadline events
continue to appear in Activity and the user journal.
[Ubuntu libnotify tools](https://packages.ubuntu.com/noble/libnotify-bin) · [notify-send manual](https://manpages.debian.org/bookworm/libnotify-bin/notify-send.1.en.html)

## Watch in the background on macOS

From your signed-in macOS desktop account, build or install ResetWatch at a
stable path and use these commands.

```sh
./resetwatch watch install
./resetwatch watch status
./resetwatch watch uninstall
```

The LaunchAgent uses your saved ResetWatch profile and your local Codex
sign-in. It starts when installed and at login. Use `watch status` to find
the local watcher log. Re-run `watch install` after moving binaries or changing
your Codex profile path. [Apple LaunchAgents](https://support.apple.com/guide/terminal/script-management-with-launchd-apdc6c1077b-5d5d-4d35-9c19-60f2397b2369/mac)

## Add a Claude deadline

Press **l** in the TUI or enter the Claude expiry with
its timezone offset using the command below. Saving it enables Claude. Only one Claude
deadline is stored, so entering a new one replaces the previous one. Redeem
the reset on Claude's Usage page when the reminder arrives.
[Claude Usage](https://claude.ai/settings/usage) · [Claude limit resets](https://support.claude.com/en/articles/17007452-what-is-a-limit-reset)

```powershell
.\resetwatch.exe claude --expires '2026-12-15T20:00:00+01:00'
.\resetwatch.exe configure --codex=false    # Claude only
.\resetwatch.exe configure --codex=true --claude=false    # Codex only
.\resetwatch.exe claude --clear
```

## Run it in the foreground

Run the watcher in a separate terminal. Close the dashboard whenever you like
and press Ctrl+C in the watcher terminal to stop it. On Windows, add
`--notify` for desktop delivery.

```powershell
.\resetwatch.exe run                             # Apply saved settings
.\resetwatch.exe run --dry-run                   # Preview the saved policy
.\resetwatch.exe run --dry-run --auto-redeem-codex # Preview automatic redemption
.\resetwatch.exe run --auto-redeem-codex=false   # Reminders only for this run
```

## What happens in the final minute?

With auto-redemption enabled and the watcher running, ResetWatch asks Codex to
redeem the specific free grant during the last **60 seconds**. Codex decides
whether there is an eligible usage window. ResetWatch retries while the grant
is valid and records the result in **Activity**. It reuses the same
idempotency key and refreshes the grant list after a successful response.
Grants with unknown expiries or unsupported coverage need manual handling.
[Codex redemption protocol](https://developers.openai.com/codex/app-server#earned-rate-limit-resets-chatgpt)

Change the saved option under **3 Settings** or from PowerShell. A profile
without a saved preference uses reminders only.

```powershell
.\resetwatch.exe configure --auto-redeem-codex=false   # Turn it off
.\resetwatch.exe run --auto-redeem-codex               # Enable for one foreground run
```

One active watcher can use each local data directory. Dry runs can run beside
it. To switch from an installed sign-in watcher to an active foreground watcher,
run `watch uninstall` first. Run `watch install` again after stopping the
foreground watcher to resume the saved settings at sign-in.

Windows desktop delivery requires a signed-in user and an awake computer.
Reminders can appear up to 30 minutes before expiry, including for previously
seen Codex deadlines while offline. Live checks and redemption need a
connection. If your computer wakes or reconnects before expiry, the watcher
can still act. After expiry, it records known deadlines as passed.

## Local data and tests

Configuration, known deadlines, idempotency keys, and recent actions live under
`%LOCALAPPDATA%\resetwatch` on Windows and the user configuration directory on
Linux and macOS. Run `resetwatch configure` to display the active directory or
set `RESETWATCH_HOME` to choose one. The Codex CLI handles authentication.
`check` and the dashboard show expiries in local time.

Run `go test ./...` or `forge gates`. The tests use fixtures for first-run
consent, sign-out, the final-minute boundary, dry runs, retries, duplicate
prevention, and notification scheduling. The live read-only check has detected
real Codex grants. Redemption is verified with fixtures.

## Package a release

From the repository root in PowerShell, run `.\scripts\release.ps1`. The
script builds versioned ZIPs and SHA-256 checksums for Windows, Linux, and macOS
on AMD64 and ARM64. [Release notes](docs/RELEASE-v0.1.0.md)

ResetWatch is free and open source under the [MIT license](LICENSE).
