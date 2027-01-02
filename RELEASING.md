# Releasing Mogger Companion

Pushing a version tag builds the app, signs the update manifest and packages a per-user Windows installer with NSIS. A Windows runner tests the packaged installer before the publish job runs. The EXE and installer do not have Windows Authenticode signatures.

## One-time setup (about 10 minutes)

1. **Make a public GitHub repository and push this source to it.** It must be public: the app downloads releases without a GitHub login, and a private repository's release files need one.

2. **Make the signing key.** Put `moggersign.exe` in a folder of its own and double-click it. It creates two files there:
   - `mogger-update-public-key.txt`: safe to share.
   - `mogger-update-private-key.txt`: secret. Anyone who has it can push code to every officer's PC.

3. **Give GitHub the keys.** In the repository, open **Settings > Secrets and variables > Actions**.
   - **Secrets** tab, **New repository secret**: name `MOGGER_SIGNING_KEY`, value the line in the private key file.
   - **Variables** tab, **New repository variable**: name `MOGGER_UPDATE_PUBLIC_KEY`, value the line in the public key file.
   - **Variables** tab again: name `MOGGER_CLAVAI_URL`, value the Mogbot audit address, starting with `https://`. It is built into every release, so officers never type it. To move Mogbot later, change this variable and publish a new release.

4. **Put the private key file in your password manager, then delete it from the folder.** If you lose it, installed copies can't update themselves any more and every officer has to reinstall by hand once.

5. **Limit who can publish.** Anyone who can push a `v` tag gets a signed release onto every officer's PC. In **Settings > Rules > Rulesets**, add a tag ruleset for `v*` that only you (or your admins) can bypass. Keep repository admin rights to people you trust with the key: an admin can read the workflow's secret.

6. **Share the [installer download](https://github.com/nB3ar/mogger-audit/releases/latest/download/MoggerCompanion-Setup.exe)** once the first installer release is live. Update any guild links pointing directly at `MoggerAudit.exe`, including the add-on's download shortcut if needed.

## Test a release locally on Windows

Run the local release test from the repository root in 64-bit PowerShell.

```powershell
.\test-release.ps1
```

This needs Go, Git for Windows, MinGW `windres.exe` and NSIS 3 `makensis.exe`. Put the compilers on PATH. The script also recognizes the portable copies in `%TEMP%\mogger-windres\mingw64\bin` and `%TEMP%\mogger-nsis-tools\nsis-3.11`.

The script uses the version in `core.go`. To rehearse another version, use `.\test-release.ps1 -Version 2.7.10`. Add `-SkipInstall` to stop after verifying the package.

The test runs the Go suite, stamps a temporary copy of the Windows resources, builds the app, signs and verifies the update manifest with a disposable key, builds Setup and checks the ZIP contents. The installer checks run a separate test build with a unique folder, shortcut, mutex and registry keys. It never launches the app. The script removes the temporary build, leaving your working files and `dist` alone.

This rehearsal uses the local Windows toolchain. GitHub still runs the tag trigger, Ubuntu build, artifact transfers, installation with the actual release installer and publication. No GitHub credentials or production signing key are needed locally.

To check the GitHub Actions YAML separately, run `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.7 .github/workflows/release.yml`. Go downloads the tool on first use.

## Each release

1. Commit and push your changes.
2. Tag the version with a one-line note. Officers see the note in the "Updated" notification.
   ```
   git tag -a v2.7.9 -m "Adds a Windows installer with optional startup"
   git push origin v2.7.9
   ```
   You can also use the GitHub website: **Releases > Draft a new release**, type a new tag such as `v2.1.1`, and **Publish**. The workflow attaches the files a minute later. The officers' notification then has no note.
3. Watch the **Actions** tab. The release should contain `MoggerCompanion-Setup.exe` and a ZIP with Setup and the documentation. Keep `MoggerAudit.exe` and `latest.json` available for the existing signed updater. Only Setup registers the Start menu shortcut and Windows uninstaller.
4. Copies update within 6 hours. To see it at once on your own PC: right-click the icon, **Check for updates**.

## Good to know

- **Test first with a pre-release.** Tick "Set as a pre-release" on the GitHub release. Installed copies ignore pre-releases, so you can download the zip and try it yourself. Untick it to send it to everyone.
- **Never edit or replace a release's files by hand.** The app refuses any exe that doesn't match the signed `latest.json`, so a hand-replaced file just won't install.
- **There is no going back to an older number.** Installed copies never install a lower version, so a bad release can't be undone by re-publishing an old one. Fix it forward: revert the change and tag a higher version.
- **If a new version fails to start,** the app puts the previous one back within 30 seconds and won't install that version automatically again.
- **Local builds never update themselves.** Only the workflow builds in the repository name and public key. A build from your own PC says "Updates: off in this build".

## Test Setup

With the Windows app built at `dist/MoggerAudit.exe`, run `makensis -WX -DVERSION=2.7.9 installer/setup.nsi` from the repository root with NSIS 3. On Windows, use `makensis.exe /WX /DVERSION=2.7.9 installer\setup.nsi`. Match the version to the app. Use a disposable Windows account for installation tests so you don't replace your everyday copy.

The release workflow runs `installer/test.ps1` on a clean Windows runner to verify the installed EXE against the signed manifest, shortcut, registration, startup choice and preservation of queued records. For interactive testing also check that cancel leaves no new installation, that Setup refuses to replace a running app, that declining first sync leaves the app closed, and that uninstall only removes saved records when requested.

## What the app checks before installing

1. It reads `latest.json` from `https://github.com/OWNER/REPO/releases/latest/download/latest.json`, over HTTPS only.
2. The signature must verify against the public key built into the app. The signature covers the version number and the exe's SHA-256 together, so it can't be moved to another file or relabelled as a higher version.
3. The version must be higher than the running one.
4. The downloaded exe's size and SHA-256 must match. Otherwise it is deleted.
5. Only then does it swap itself, and it keeps the previous copy until the new one has completed a check.
