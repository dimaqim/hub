# Hub — family media and support launcher

An existing macOS Monterey Intel installation is upgraded in place. The application UI is called Hub; the original path `/Applications/Family Hub.app`, bundle identifier, native Cocoa launcher and user data paths are deliberately preserved. No Apple ID is required. This repository contains no user data, Google credentials, Telegram token, films or private signing key.

## Release process

1. Update the source files and test (`go test ./...`).
2. Change `VERSION` **last**, to a new increasing semantic version. The GitHub Actions workflow builds macOS x86_64, tests, signs and creates a release. Commits without a version bump do not deploy to parents. Do not reuse release versions or replace assets.
3. The installed updater checks GitHub Releases every 20 minutes (every 10 seconds in test mode), retries after network failure and checks pending installs every 10 seconds through the LaunchAgent. It verifies the pinned RSA public key, version, SHA-256 and length before staging the engine. A release only replaces the engine and display metadata; the working native Cocoa wrapper is retained. The updater itself is independent and is not automatically replaced by engine releases.
4. In normal mode the main screen must be idle for at least 5 minutes, or the app must be closed. Test mode skips the UI idle gate and can restart Hub from any screen. Both modes retain download/setup and built-in/external player guards. It stages and ad-hoc signs the app, checks its architecture and engine version, and keeps the previous app in `~/Library/Application Support/Family Hub/updater/Previous.app`. All macOS behavior requires testing on the target device.

## Fast testing

In Hub settings, enable test mode for 10-second release checks whether Hub is open or closed and installation without a UI idle delay. Hub restarts automatically after installation if it was open. Disable test mode before handing the Mac to parents. Upgrading from versions before 1.2.5 requires running the signed release's Setup.command once to replace the independent updater and its LaunchAgent; later engine releases install automatically. A manual check is also available in settings.

## Google Drive authentication

Create a Google Cloud project, enable Google Drive API, configure Google Auth Platform (External / In production for a family-use app), and create an OAuth client of type Desktop app. In Hub settings, enter the folder URL, client ID and client secret. Hub requests drive.readonly and uses the existing local rclone configuration, never the default shared OAuth client. The Google account must have reader access to the shared folder. External clients in Testing have seven-day refresh-token expiry. Do not commit credentials, tokens or rclone configuration. Existing working remotes remain unchanged on failed reauthorization.

## Security

The initial bootstrap trusts the public key distributed by the repository owner. A private RSA key is generated on the publisher's Mac and added to the repository's encrypted Actions secret `HUB_SIGNING_KEY`; it must never be committed. A compromised GitHub account or workflow with write access could publish malicious signed code. Keep MFA enabled, restrict write access, review changes and protect the main branch. The signing key is not on the parents' computer. No shell scripts are downloaded or evaluated by the updater.

The `scripts/make-release.sh` helper packages the initial/bootstrap release. `scripts/Setup.command` requires a working Family Hub app installed at its original path. `native/launcher.m` is the reference source for the existing native wrapper, not rebuilt by standard engine releases.
