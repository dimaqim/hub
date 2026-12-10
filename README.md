# Hub — family media and support launcher

An existing macOS Monterey Intel installation is upgraded in place. The application UI is called Hub; the original path `/Applications/Family Hub.app`, bundle identifier, native Cocoa launcher and user data paths are deliberately preserved. No Apple ID is required. This repository contains no user data, Google credentials, Telegram token, films or private signing key.

## Release process

1. Update the source files and test (`go test ./...`).
2. Change `VERSION` **last**, to a new increasing semantic version. The GitHub Actions workflow builds macOS x86_64, tests, signs and creates a release. Commits without a version bump do not deploy to parents. Do not reuse release versions or replace assets.
3. The installed updater checks GitHub Releases every 20 minutes (every 10 seconds in test mode), retries after network failure and checks pending installs every 10 seconds through the LaunchAgent. It verifies the pinned RSA public key, version, SHA-256 and length before staging the engine. A release only replaces the engine and display metadata; the working native Cocoa wrapper is retained. The updater is independent. Starting with 1.2.7, a one-time migration installs the quiet updater binary from the pinned v1.2.7 release, verifying its signed manifest with the already trusted local public key and checking its SHA-256 before atomic replacement. No installer script is executed.
4. In normal mode the main screen must be idle for at least 5 minutes, or the app must be closed. Test mode skips the UI idle gate and can restart Hub from any screen. Both modes retain download/setup and built-in/external player guards. It stages and ad-hoc signs the app, checks its architecture and engine version, and keeps the previous app in `~/Library/Application Support/Family Hub/updater/Previous.app`. All macOS behavior requires testing on the target device.

## Fast testing

In Hub settings, enable test mode for 10-second release checks whether Hub is open or closed and installation without a UI idle delay. Hub restarts automatically after installation if it was open. The quiet updater stages and validates the replacement while Hub is visible, closes the window only for the final swap, then uses an explicit LaunchServices application-bundle launch. No Terminal or shell is launched by this mechanism. On the first transition to 1.2.7, the older updater still performs the application swap; the new service migrates when the new app opens. Disable test mode before handing the Mac to parents. Upgrading from versions before 1.2.5 requires running the signed release's Setup.command once to replace the independent updater and its LaunchAgent; later engine releases install automatically. A manual check is also available in settings.

## Google Drive authentication

Create a Google Cloud project, enable Google Drive API, configure Google Auth Platform (External / In production for a family-use app), and create an OAuth client of type Desktop app. In Hub settings, enter the folder URL, client ID and client secret. Hub requests drive.readonly and uses the existing local rclone configuration, never the default shared OAuth client. The Google account must have reader access to the shared folder. External clients in Testing have seven-day refresh-token expiry. Do not commit credentials, tokens or rclone configuration. Existing working remotes remain unchanged on failed reauthorization.

## Security

The initial bootstrap trusts the public key distributed by the repository owner. A private RSA key is generated on the publisher's Mac and added to the repository's encrypted Actions secret `HUB_SIGNING_KEY`; it must never be committed. A compromised GitHub account or workflow with write access could publish malicious signed code. Keep MFA enabled, restrict write access, review changes and protect the main branch. The signing key is not on the parents' computer. No shell scripts are downloaded or evaluated by the updater.

The `scripts/make-release.sh` helper packages the initial/bootstrap release. `scripts/Setup.command` requires a working Family Hub app installed at its original path. `native/launcher.m` is the reference source for the existing native wrapper, not rebuilt by standard engine releases.

## Native Edit shortcuts

Starting with 1.2.8, the signed release engine embeds an Intel macOS 12-compatible Cocoa launcher built by GitHub Actions. The updater extracts it only from an already verified signed engine, validates its Mach-O architecture, stages and signs the app bundle, and installs it atomically. The new launcher provides the standard AppKit Edit menu. Existing 1.2.7 installations migrate to the pinned 1.2.8 updater; if the 1.2.8 engine was installed by the older updater, the new updater repairs the launcher at the same version on its next check. No command file is run. Native shortcut behavior must be verified on Monterey.

## Desktop controls and movie storage (1.2.9)

The home screen shows running regular GUI applications, their icons and live Open/Quit controls for Safari and Telegram. Quit requests use AppKit's ordinary termination mechanism, preserving save prompts; Hub, Finder and background/system services are excluded. The system Trash is emptied only after an explicit confirmation, using Finder's standard command. macOS may request Automation or file-access permission.

New files are downloaded into `~/Downloads/Фильмы`. Existing Drive hierarchy and file names are preserved; individual root or category-level files get a title directory. Existing files in `~/Movies/Family Hub` are migrated locally without overwriting existing files, preserving playback progress and the original delivery journal. Deleting a movie sends the local file to the system Trash; remote Google Drive files remain untouched. If a collision prevents migration, the original is preserved and an error is shown.

## Library navigation and resume (1.2.14)

The library mirrors the local `~/Downloads/Фильмы` folder tree, including folders created manually. The tabs retain the same hierarchy while filtering video entries by watch status. Preview, title and Watch/Continue all open the video. Folder deletion moves exactly the chosen directory to the system Trash; the parent and sibling directories remain intact. Manual watched status and playback checkpoints are stored independently from the update gate. Playback reads the saved checkpoint from disk and seeks before starting, and navigation waits for the final save. The Download movies button is located in the library only.

## USB transfer (1.2.16)

While Hub is open, a mounted local USB volume triggers the transfer dialog. Select videos or folder descendants, then choose Copy and eject. Existing identical files are skipped, different files are never overwritten, and local originals and relative paths are preserved. Copying stages each file on the selected volume, syncs and closes it before publication, and requests normal macOS eject after the final file. Remove the drive only after the green confirmation. Read-only volumes, insufficient free space, and the FAT32 file-size limit are reported without formatting or changing the disk. If a film is playing, the dialog waits until the library or home screen is shown. Headless helpers run outside the application bundle; a per-user launcher lock prevents duplicate GUI instances.

## Stable local code signing (1.2.18)

The large Settings tile opens macOS System Preferences; the small top-right gear opens Hub's own settings. Apple's privacy subsystem recognizes a code-signing designated requirement. Ad-hoc signing changes this identity with each build, so existing folder permission grants may not survive. Hub supports an opt-in, locally created code-signing certificate without a paid Apple Developer account. In Keychain Access, create a certificate named `Hub Local Signing` with identity type Self Signed Root and certificate type Code Signing in the login keychain. If necessary, trust it for code signing only. In Hub's settings, choose Apply persistent signature. The verified 1.2.18 updater pins the exact certificate fingerprint and stages a signed reinstall of the current or latest release, retaining the existing bundle identifier, application path, and data. A certificate-anchored designated requirement is used for the app and nested engine. The certificate and private key stay on the Mac; the RSA release verification remains mandatory. If signing fails or the pinned certificate changes, the installed app is retained and the update is not silently downgraded to ad hoc. macOS may request folder consent once after the initial identity change. Actual permission continuity depends on macOS and the responsible process; the app does not edit TCC, reset privacy grants, request Full Disk Access, or disable Gatekeeper. If the keychain requests permission for codesign to use the chosen private key, the user must authorize it. A physical Monterey test across successive updates is required.
