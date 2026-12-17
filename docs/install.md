# Installing, updating and uninstalling

The install commands are in the [README](../README.md#install).

## Windows

Nothing needs installing first: `irm` and `iex` are built into PowerShell
(short for `Invoke-RestMethod` and `Invoke-Expression`), and both Windows
PowerShell 5.1 and PowerShell 7 work. The first part turns on TLS 1.2, which
GitHub requires and older Windows PowerShell does not use by default. No admin
rights or Git are needed.

Imperial's managed Windows computers block a downloaded, unsigned `lbf.exe`, so
the script builds lbf on the computer itself. It puts Go in `%LOCALAPPDATA%\go`
if it is not there already, ignoring any other Go on the computer, builds the
release's source into `%LOCALAPPDATA%\lbf\lbf.exe`, and adds that folder to your
PATH, so `lbf` works straight away in that window and in new ones, in PowerShell
and in Command Prompt. Run it again to reinstall, then run `lbf login`. If
Windows blocks the new `lbf.exe`, note the Defender rule its notice names.

Set `LBF_VERSION` to a release, branch or commit to build that instead. Anything
but a release reports itself as a development build, which does not check for
updates and which `lbf upgrade` refuses.

Up to v0.4.0, lbf on Windows was a PowerShell script. `lbf upgrade` moves such
an install to `lbf.exe` the next time lbf runs, and so does the install command.
Sign in again with `lbf login` afterwards.

## macOS and Linux

This puts `lbf` in `~/.local/bin` (override with `LBF_INSTALL_DIR`) and, if
that folder is not already on your PATH, adds it via `~/.profile` and your
bash, zsh and fish startup files, the same way uv and rustup do, sharing their
`env` script when they use the same folder. If the folder already holds an
`env` or `env.fish` that is not such a script, the startup files are left
alone. Open a new terminal afterwards. Set `LBF_NO_MODIFY_PATH=1` to leave
startup files alone.

## What the installers check

On macOS and Linux the installer and `lbf upgrade` check the download against the
release's `SHA256SUMS`, and fetch the build for the machine's own processor, even
from a terminal emulated on Arm. On Windows the installer checks Go against the
checksum go.dev publishes, and Go checks lbf's source and everything it is built
from against Go's public checksum database.

Binaries are also attached to each
[release](https://github.com/ImperialCollegeLondon/lbf-cli/releases).

## Update

```
lbf upgrade
```

On Windows this builds the new release with the Go the installer fetched.

lbf checks for a newer release at most once an hour and prints a warning after
any command when it is out of date. Set `LBF_NO_UPDATE_CHECK=1` to turn the
check off. Pre-releases (tags such as `v0.2.0-rc1`) are never offered; anyone
running one is offered the release that follows it.

## Uninstall

Run `lbf logout` first to delete saved sign-ins.

Windows: run `& "$env:LOCALAPPDATA\go\bin\go.exe" clean -cache -modcache` in
PowerShell to delete what Go downloaded and built, unless you use Go for
something else, then delete the `%LOCALAPPDATA%\lbf` and `%LOCALAPPDATA%\go`
folders and remove the first from your user PATH (Start menu, "Edit environment
variables for your account"). The PowerShell lbf's installer may have let your
account run local scripts; `Set-ExecutionPolicy -Scope CurrentUser Undefined` in
Windows PowerShell undoes that, if nothing else of yours needs it.

macOS / Linux: delete `~/.local/bin/lbf` (or the file in `LBF_INSTALL_DIR`).
The PATH line the installer added to your startup files can stay or be removed.
