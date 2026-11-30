# Releasing Mogger Audit

Pushing a version tag to GitHub builds, tests, signs and publishes a release. Every installed copy checks for it every 6 hours, verifies the signature, and installs it.

## One-time setup (about 10 minutes)

1. **Make a public GitHub repository and push this source to it.** It must be public: the app downloads releases without a GitHub login, and a private repository's release files need one.

2. **Make the signing key.** Put `moggersign.exe` in a folder of its own and double-click it. It creates two files there:
   - `mogger-update-public-key.txt`: safe to share.
   - `mogger-update-private-key.txt`: secret. Anyone who has it can push code to every officer's PC.

3. **Give GitHub the keys.** In the repository, open **Settings > Secrets and variables > Actions**.
   - **Secrets** tab, **New repository secret**: name `MOGGER_SIGNING_KEY`, value the line in the private key file.
   - **Variables** tab, **New repository variable**: name `MOGGER_UPDATE_PUBLIC_KEY`, value the line in the public key file.
   - **Variables** tab again: name `MOGGER_CLAVAI_URL`, value the ClavAI audit address, starting with `https://`. It is built into every release, so officers never type it. To move ClavAI later, change this variable and publish a new release.

4. **Put the private key file in your password manager, then delete it from the folder.** If you lose it, installed copies can't update themselves any more and every officer has to reinstall by hand once.

5. **Limit who can publish.** Anyone who can push a `v` tag gets a signed release onto every officer's PC. In **Settings > Rules > Rulesets**, add a tag ruleset for `v*` that only you (or your admins) can bypass. Keep repository admin rights to people you trust with the key: an admin can read the workflow's secret.

6. **Publish 2.1.0** (below). Officers on 2.0.0 install it by hand once: right-click the tray icon, **Quit**, then run the new `MoggerAudit.exe` from the release's zip. From then on, updates are automatic.

## Each release

1. Commit and push your changes.
2. Tag the version with a one-line note. Officers see the note in the "Updated" notification.
   ```
   git tag -a v2.1.1 -m "Uploads raid attendance"
   git push origin v2.1.1
   ```
   You can also use the GitHub website: **Releases > Draft a new release**, type a new tag such as `v2.1.1`, and **Publish**. The workflow attaches the files a minute later. The officers' notification then has no note.
3. Watch the **Actions** tab. When it finishes, the release has `MoggerAudit.exe`, `latest.json` and `MoggerAudit-2.1.1.zip`.
4. Copies update within 6 hours. To see it at once on your own PC: right-click the icon, **Check for updates**.

## Good to know

- **Test first with a pre-release.** Tick "Set as a pre-release" on the GitHub release. Installed copies ignore pre-releases, so you can download the zip and try it yourself. Untick it to send it to everyone.
- **Never edit or replace a release's files by hand.** The app refuses any exe that doesn't match the signed `latest.json`, so a hand-replaced file just won't install.
- **There is no going back to an older number.** Installed copies never install a lower version, so a bad release can't be undone by re-publishing an old one. Fix it forward: revert the change and tag a higher version.
- **If a new version fails to start,** the app puts the previous one back within 30 seconds and won't install that version automatically again.
- **Local builds never update themselves.** Only the workflow builds in the repository name and public key. A build from your own PC says "Updates: off in this build".

## What the app checks before installing

1. It reads `latest.json` from `https://github.com/OWNER/REPO/releases/latest/download/latest.json`, over HTTPS only.
2. The signature must verify against the public key built into the app. The signature covers the version number and the exe's SHA-256 together, so it can't be moved to another file or relabelled as a higher version.
3. The version must be higher than the running one.
4. The downloaded exe's size and SHA-256 must match. Otherwise it is deleted.
5. Only then does it swap itself, and it keeps the previous copy until the new one has completed a check.
