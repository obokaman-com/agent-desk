# Versions, releases and installing

Sources: `.github/workflows/ci.yml`, `.github/workflows/pull-request.yml`, `.github/workflows/release.yml`, `scripts/release.ts`, `scripts/release.sh`, `packaging/version`, `packaging/install.sh`, `packaging/macos/dmg.sh`, `packaging/linux/build.sh`, `packaging/linux/install.sh`, `packaging/install_test.go`, `test/release.test.ts`

How the version is decided, what is published and how it is installed or updated. The version comes from the commits and lives in the tags.

## On each pull request, and on each push to `main`

- `CI` runs what `AGENTS.md` asks for: the tests of the page, of the docs and of the commits, and `gofmt`, `go vet` and `go test`, all on Linux. It installs bubblewrap and socat, and with `AGENT_DESK_SANDBOX=1` a limit that cannot be checked is a failure. There is no Mac in it, as GitHub takes long to give one and often gives none: of what is only for macOS it sees that it compiles (`GOOS=darwin go vet`), and its tests run on the Mac of `scripts/release.sh`, before each release.
- `Pull request`, only there, checks that the title is valid as a commit message, because it will be one if everything is squashed into one, and writes in the summary of the run the version that would come out and its notes, if it is merged as a single commit. It runs again if the title changes.

The subject of a commit has 72 characters at most, not counting the ` (#12)` that GitHub adds when it merges a pull request.

## Which version comes next

`scripts/release.ts` looks at the commits since the last `vX.Y.Z` tag there is in the history, not counting merge commits or test tags (`v1.2.0-rc1`). The highest bump wins:

| Commit | Before 1.0 | From 1.0 on |
|---|---|---|
| Breaks something: `type!:` or a `BREAKING CHANGE:` footer | 0.9.3 → 0.10.0 | 1.4.2 → 2.0.0 |
| `feat` | 0.9.3 → 0.10.0 | 1.4.2 → 1.5.0 |
| Any other | 0.9.3 → 0.9.4 | 1.4.2 → 1.4.3 |
| Only touches what is not installed | nothing | nothing |

Not installed: `docs/`, `.github/`, `test/`, the Go tests and their `testdata`, the `.md` files of the root, `package.json`, `cmd/check-sandbox` and `scripts/` (except the one that draws the icons). The guide and the skill for writing on GitHub do count: they go inside the program.

**`packaging/version` is the lowest version that can come out.** With no tag at all, that one comes out. To reach 1.0, `1.0.0` is written there, in a pull request: no commit gets there on its own. It is also the one carried by the apps that are built by hand, unless `VERSION` says another. The board shows it under the name of the app.

## The release

`scripts/release.sh`, on a Mac with `gh` logged in:

1. stops if something has no commit, or if the commit is not the last of `main` on GitHub;
2. works out the version. If there is none, it says `Nothing to release.` and ends;
3. runs the checks of `AGENTS.md`, and builds the DMG (`packaging/macos/dmg.sh`) and the two `.tar.gz` (`packaging/linux/build.sh`);
4. writes in `install.sh` the address of the releases of the repository, and in `SHA256SUMS` the sum of each file;
5. creates the release and its tag, `Agent Desk X.Y.Z`.

The `Release` workflow does the same on GitHub, but it is paused: it only runs by hand, from the Actions page.

The notes are written from the same commits that decide the version, without those that are not installed: `Before you update` (what the `BREAKING CHANGE:` footer says), `New`, `Fixed` and `Other changes`, the link to all the commits and the command to install. The first release only says that it is the first.

The app comes out signed without a certificate and not notarized. By hand, with a certificate in the keychain, `dmg.sh` signs it, and notarizes it if it has the means (`APPLE_KEYCHAIN_PROFILE`).

## Installing and updating

`curl -fsSL https://github.com/<owner>/<repo>/releases/latest/download/install.sh | sh`. It does not ask for root, and does nothing until it has been read whole.

- It downloads `SHA256SUMS`, which has the name of the file for this computer, and then the file. If the sum does not match, it stops: `… is not the one of the release. Try again.`
- **On a Mac, the first time**, it opens the DMG with its window to drag the app. Also if the place of the existing one cannot be written to.
- **On a Mac with the app**, in `/Applications` or in `~/Applications`: if it is the same version it says so and ends. Otherwise, it checks the new one, stops the engine, swaps one for the other and opens it only if it was running.
- **On Linux** it unpacks and runs the `install.sh` inside. If the engine was running, it stops it first and starts the new one without opening the board.

The engine is asked to stop (`SIGTERM`) and is waited for up to 90 seconds. If it does not end, nothing is changed. The Claude sessions go on without it, and the new one picks them up (see [journal-and-recovery.md](journal-and-recovery.md)). Only the one that was started from that app and with no options is stopped.

## Why a command and not the DMG

macOS blocks an app that is not notarized only if it comes marked as downloaded, and that mark is put by the browser, not by `curl`. Checked on 2026-12-30 on macOS 26.3 with Gatekeeper on: through `curl`, the loose app and the one copied from the DMG start without a warning, and the same app with the mark does not start.

Whoever downloads it with the browser has to open it once and press `Open Anyway` in the privacy and security settings. The notes of each release say so.
