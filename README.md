# Hub — family media and support launcher

An existing macOS Monterey Intel installation is upgraded in place. The application UI is called Hub; the original path `/Applications/Family Hub.app`, bundle identifier, native Cocoa launcher and user data paths are deliberately preserved. No Apple ID is required. This repository contains no user data, Google credentials, Telegram token, films or private signing key.

## Release process

1. Update the source files and test (`go test ./...`).
2. Change `VERSION` **last**, to a new increasing semantic version. The GitHub Actions workflow builds macOS x86_64, tests, signs and creates a release. Commits without a version bump do not deploy to parents. Do not reuse release versions or replace assets.
3. The installed updater checks GitHub Releases every 20 minutes (every minute in test mode while the app is closed; every 10 seconds while it is open), retries after network failure and checks pending installs every minute. It verifies the pinned RSA public key, version, SHA-256 and length before staging the engine. A release only replaces the engine and display metadata; the working native Cocoa wrapper is retained. The updater itself is independent and is not automatically replaced by engine releases.
4. When the main screen has been idle for at least 5 minutes (5 seconds in test mode), or when the app is closed, the updater can install. It avoids active download/setup and external player processes. It stages and ad-hoc signs the app, checks its architecture and engine version, and keeps the previous app in `~/Library/Application Support/Family Hub/updater/Previous.app`. All macOS behavior requires testing on the target device.

## Fast testing

In Hub settings, enable test mode for a 10-second release check while Hub is open and faster idle installation. The GUI wakes the existing signed updater via launchctl without changing its installed binary or LaunchAgent. When Hub is closed the existing background schedule applies. Return to the home screen or quit Hub after publishing. Disable test mode before handing the Mac to parents. The upgrade from 1.2.0 requires running the signed release's Setup.command once to replace the independent updater and its LaunchAgent; later engine releases install automatically. A manual check is also available in settings.

## Google Drive authentication

Create a Google Cloud project, enable Google Drive API, configure Google Auth Platform (External / In production for a family-use app), and create an OAuth client of type Desktop app. In Hub settings, enter the folder URL, client ID and client secret. Hub requests drive.readonly and uses the existing local rclone configuration, never the default shared OAuth client. The Google account must have reader access to the shared folder. External clients in Testing have seven-day refresh-token expiry. Do not commit credentials, tokens or rclone configuration. Existing working remotes remain unchanged on failed reauthorization.

## Security

The initial bootstrap trusts the public key distributed by the repository owner. A private RSA key is generated on the publisher's Mac and added to the repository's encrypted Actions secret `HUB_SIGNING_KEY`; it must never be committed. A compromised GitHub account or workflow with write access could publish malicious signed code. Keep MFA enabled, restrict write access, review changes and protect the main branch. The signing key is not on the parents' computer. No shell scripts are downloaded or evaluated by the updater.

The `scripts/make-release.sh` helper packages the initial/bootstrap release. `scripts/Setup.command` requires a working Family Hub app installed at its original path. `native/launcher.m` is the reference source for the existing native wrapper, not rebuilt by standard engine releases.
