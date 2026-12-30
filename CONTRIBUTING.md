# Contributing

Bug reports and pull requests are welcome. For anything larger than a small fix, open an issue first so the approach can be agreed.

## Making a change

1. Create a branch.
2. Make the change, with tests. Bug fixes need a test that fails without the fix.
3. Run `make check`. It runs everything CI runs. `make test` is enough while you work.
4. Open a pull request.

## Layout

| Package | Purpose |
| --- | --- |
| `credrun` | The library. The commands read secrets only through this |
| `cmd/credrun` | The program |
| `internal/cli` | The commands |
| `internal/settings` | Finds the configuration and project file that apply |
| `internal/drivers` | Lists the drivers, and checks their settings |
| `internal/lookup` | Asks each provider for its secrets |
| `internal/docker` | Reads `docker` command lines, and gives secrets to containers |
| `internal/paths` | Says where credrun keeps its own files |
| `internal/coredump` | Keeps secrets out of crash files |
| `internal/config` | Reads and checks configuration, project files and templates |
| `internal/provider` | What a driver must do, with one sub-package for each driver |
| `internal/provider/web` | What drivers share: web requests, logins, fields and time limits |
| `internal/provider/providertest` | Stands in for the web APIs of password managers, for tests |
| `integration` | Tests the finished program with real servers |
| `internal/launch` | Starts programs |
| `internal/trust` | Records approved project files |
| `internal/release` | Compares credrun with its published checksums |
| `internal/dotenv` | Reads `.env` files |
| `internal/scan` | Finds what looks like a secret in files |
| `internal/atomicfile` | Replaces files safely |
| `internal/privatefile` | Reads files that only their owner should be able to change |
| `internal/interrupt` | Cancels work on Ctrl-C |
| `internal/provider/onepassword/sdktest` | Stands in for the 1Password SDK, for tests |

## Tests

Tests use no mocking framework, and need no account, server or network. The package `providertest` stands in for the web API of each password manager, at its real address. A stand-in follows the vendor's documentation, which it links to. It refuses what the real API would refuse, such as a wrong signature, an expired login or a missing header. A test that connects to any other address fails.

Because the same person can write a driver and its stand-in, and make the same mistake in both, check a new stand-in with the vendor's own SDK, in a copy of the repository. That was done for AWS, Azure and Google Cloud. Vault's driver was run against real HashiCorp Vault and OpenBao servers. The Keeper and 1Password drivers use the official SDKs all the time.

The commands are tested with a stand-in for `docker`, and every `credrun` command in the guides that changes the configuration is run. Coverage does not count the stand-ins themselves.

1Password's SDK does not use the web, so it needs a stand-in of its own. Its client holds one Go interface for each kind of request, and `sdktest` implements those interfaces with items in a file. Everything above them is the real code, including the helper process. The fake can fail, and can hang in a way that ignores cancellation.

`make test-docker` uses the real Docker. It builds an image from a Dockerfile, with a secret for one step, and runs it with two configurations, and again with Compose. It checks that the app gets the right secrets, and that Docker does not show them. The secrets are from the stand-ins of two password managers. CI runs it on Linux.

`make test-integration` tests the finished program with real Vault and OpenBao servers, in containers that [Testcontainers](https://golang.testcontainers.org) starts and removes. It reads, imports, and checks what happens when a login is wrong, not allowed or revoked. CI runs it on Linux. It is in `integration`, which is a module of its own, so credrun does not depend on Testcontainers. The other password managers have no server that can run in a container.

All tests can run on a build server that others use at the same time. They ignore the logins in its environment. Containers have names and ports that nobody else has, and are removed even if the build is stopped, by the helper that Testcontainers starts. Two settings of Testcontainers can help there: `TESTCONTAINERS_HUB_IMAGE_NAME_PREFIX` gets images from your own registry, because Docker Hub limits downloads, and `TESTCONTAINERS_RYUK_DISABLED=true` does without the helper, if the server does not allow it. Do not run the tests as root, because some check that a file cannot be written.

To try any driver with a real account, set it up as [its page](docs/password-managers.md) says, and use `credrun check -v`. That never shows a value.

## Other systems

Code for one system is in files that end in `_darwin.go`, `_linux.go`, `_windows.go` or `_unix.go`. `make build-platforms` compiles all of it, and `make lint` checks all of it. CI runs the tests on Linux and Windows, so run `make check` on a Mac for the code that only macOS uses.

## Rules

- **Few dependencies.** Use a password manager's documented web API if you can, and its SDK only if there is no other safe way. Keeper needs its SDK for the encryption, and 1Password for the connection to its app. From AWS there is only the part that signs requests. The others are the YAML package, and Go's own `golang.org/x/oauth2` and `golang.org/x/sys`. Tests use nothing more. `make deps-check` fails if anything else is built in, so a new one is always a decision.
- **One build.** Every copy has every driver. Build tags would make each release several programs, with checksums and tests for each. Without its SDKs, a driver adds very little.
- **No favorite.** credrun treats all password managers alike. `credrun init` gets its list from `internal/drivers`, turns none of them on, and asks nothing. Only `credrun provider configure` knows what one needs, from its driver's settings. Examples that need no particular one say so, and lists are in alphabetical order.
- **No outside commands.** credrun must not get secrets through another program, such as a password manager's command-line tool, because it cannot be sure which program that is.
- **Never show a secret.** Errors and messages must not include values. Do not pass values as command arguments, because other processes can read them.
- **Do not keep a secret.** A process that has held one must end, or become the user's program, as soon as it can.
- **Everything can be cancelled.** Pass the context on. Work that ignores it, such as a call to the SDK, belongs in a process that can be killed.
- **Treat project files as hostile** until the user approves them.
- Exported names need doc comments. A change in behavior needs an update to its guide in `docs`, and a line in `CHANGELOG.md`.
- Commit messages and pull request titles follow [Conventional Commits](https://www.conventionalcommits.org).
- The golangci-lint version is set in both `Makefile` and `.github/workflows/ci.yml`. Change them together.

## Adding a password manager

1. Create a package in `internal/provider` with a `Driver` function. It returns a `provider.Driver`, which has the type, the form of an address, the settings, an example for `credrun cookbook`, and a function that makes the provider.
2. Use the password manager's documented web API, with `internal/provider/web` for what all of them share. Add a stand-in for it to `internal/provider/providertest`. If it has to be an SDK, turn off anything that runs another command. If the SDK loads code from outside credrun, check who signed that code first, as `onepassword` does.
3. Implement `provider.Provider`. `Resolve` gets all addresses at once so that the user approves only once. If an approval belongs to a process, ask from a helper process, as `onepassword` does. Return values exactly as they are stored.
4. A secret's `ref` in the configuration is the driver's own form of address. Nothing else reads it, so check it in `CheckReference`, and report mistakes with `provider.ErrReference`.
5. If it can store items, implement `provider.Creator` too. `credrun import` then works with it. If credrun has to log in first, implement `provider.Authenticator`.
6. Add it to `internal/drivers`, and write a page for it in `docs/providers`, with the same parts as the others. Tests check that it has every setting.

## Documentation

| Where | What belongs there |
| --- | --- |
| `README.md` | Why somebody would want credrun, how it works, and how to start. It is for people who have never heard of it, so keep it short, and put details in a guide |
| `docs/providers` | A page for each password manager, with everything about it |
| The other guides in `docs` | One subject each, for people who already use credrun |
| `docs/commands.md` | Every command, each with its synopsis, description, options and examples |
| `docs/configuration.md` | Every setting |
| Comments in the root package | The library. [pkg.go.dev](https://pkg.go.dev/github.com/nehemming/credrun) shows them |

Tests fail if a command, option or setting is missing, if an example does not work, or if a link leads nowhere. The help and the completion for the Tab key come from the list in `internal/cli/command.go`, so a new command has both.

The documents are plain Markdown with relative links, so that a tool such as MkDocs or Hugo could make a website from `docs` later. Keep them free of anything that only one such tool, or only GitHub, understands.

## What GitHub does

| When | What happens |
| --- | --- |
| A pull request is opened or changed | Every check runs. Nothing is published |
| A change reaches `main` | The same. This does not make a release |
| A version tag, such as `v1.2.3`, is pushed | The checks run again, and then the version is built and published |
| Every Monday | The checks run, to find new vulnerabilities in what credrun uses |

## Releasing

1. In `CHANGELOG.md`, move the entries under `Unreleased` to a heading for the version. Merge that.
2. Tag that commit on `main` with the version, and push the tag:

   ```bash
   git switch main && git pull
   ```

   ```bash
   git tag -a v1.2.3 -m v1.2.3
   ```

   ```bash
   git push origin v1.2.3
   ```

The release workflow does the rest, and stops at the first problem:

1. It runs every check. It also makes sure that CodeQL has scanned this exact commit without a problem, and that nothing CodeQL found is still open.
2. It makes sure that the tag is a version, and that its commit is on `main`.
3. On Linux, it builds every program and installer with [GoReleaser](https://goreleaser.com), signs the macOS programs and has Apple check them, calculates the SHA-256 checksum of each file, and uploads them as a draft with `SHA256SUMS`.
4. It signs every file, and `SHA256SUMS`, with [Sigstore](https://www.sigstore.dev), and adds the signature to the draft as `credrun.sigstore.json`. This needs no key or secret: GitHub vouches for the workflow, the tag and the commit. The signature is recorded in a public log.
5. It downloads the draft again, and `.github/verify-release.sh` checks every file in it. If they all pass, it publishes the draft.
6. It copies the new cask to [homebrew-tap](https://github.com/nehemming/homebrew-tap), unless this is a pre-release.

A version such as `v1.2.3-rc.1` is published as a pre-release. If the workflow fails before step 5, nothing is published: delete the draft if there is one, and run the workflow again. If the fix needs a new commit, use a new version. Never move a tag, because programs check themselves against their version's checksums.

GoReleaser makes every copy of credrun, and only `.goreleaser.yaml` says how. `make build` and `make install` build one for your own computer. `make snapshot` builds all of a release in `dist`, on Linux or on a Mac with Apple silicon, without publishing. These are snapshots, so they do not check themselves against a release.

No workflow uses a Mac, because GitHub has too few. A release is cross-compiled instead, and `installer` has what that needs:

| File | What it is for |
| --- | --- |
| `tools.sh` | Downloads [Zig](https://ziglang.org), whose C compiler can build for other systems, and `rcodesign`, which signs programs for macOS. It checks both against checksums. To update one, change its version and its checksums |
| `cc.sh`, `macos` | Run that compiler. For macOS, it needs a description of each function of Apple's that credrun uses. If the linker cannot find one, add it to the `.tbd` file |
| `sign-macos.sh` | Signs the macOS programs. For a release, it uses our certificate from Apple, and waits until Apple has checked each program for malware, which Apple calls notarizing. If Apple refuses one, the release stops, and the log says why |
| `trim-sdk.sh` | Copies the 1Password SDK, without the part for service accounts, which credrun does not use. That makes each program about 18 MB smaller. A new version of the SDK is handled in the same way, with nothing to do by hand. The build stops only if the SDK starts to use that part in more places |
| `check.sh` | Makes sure that a program has no debug information, nor that part of the SDK, and is not larger than 14 MB |
| `build-msi.sh`, `credrun.wxs` | Make the Windows installer, with Docker |

So that they run on older systems, the macOS programs are built for macOS 13, and the Linux ones for the C library in Ubuntu 22.04.

GitHub installs and removes the packages for Windows, Ubuntu and Debian. Nothing there can run the macOS programs, so before a release, run `make check` on a Mac, and then `make snapshot` and `dist/darwin_darwin_arm64_v8.0/credrun check`.

### Setting up the repository

Do this once, in the repository's settings on GitHub, before the first release:

- **Visibility:** public. The programs download their checksums without signing in, so those of a private repository would refuse to run.
- **A ruleset for the `main` branch:** require a pull request with all conversations resolved, a linear history, and the status check `All checks passed` from GitHub Actions. Block force pushes and deletion. Let nobody bypass it, administrators included.
- **A ruleset for tags that match `v*`:** restrict creation, updates and deletion, and let only repository admins bypass it. Whoever can push such a tag can publish a release.
- **Actions:** allow only those of GitHub, `golangci/golangci-lint-action` and `codecov/codecov-action`, and require a full commit SHA for each. Give workflows read access by default, and do not let them approve pull requests. Require approval to run the workflows of all outside contributors.
- **Releases:** turn on immutable releases, so that nobody can change a published program.
- **Homebrew:** make an environment named `homebrew-tap`, and let only tags that match `v*` use it. The workflow needs a key that can write to the repository `homebrew-tap` and nothing else. Add the public half there as a deploy key with write access, and store the private half in the environment as the secret `HOMEBREW_TAP_KEY`.
- **Apple:** store these secrets in the environment `homebrew-tap` as well, and not in the repository, where a workflow on any branch could read them:
  - `APPLE_CERTIFICATE_P12`: a certificate of the type **Developer ID Application**, exported with its private key as a `.p12` file, and encoded with `base64`. Apple refuses programs signed with any other type.
  - `APPLE_CERTIFICATE_PASSWORD`: the password of that file.
  - `APPLE_API_KEY`: the text of the `.p8` file of a team key from App Store Connect, with the role Developer. An individual key does not work.
  - `APPLE_API_KEY_ID` and `APPLE_API_ISSUER_ID`: the IDs that App Store Connect shows for that key.
- **Code coverage:** add the repository on [codecov.io](https://codecov.io), and store its token as the Actions secret `CODECOV_TOKEN`. Without it, `make cover` fails on `main`.
- **Security:** turn on private vulnerability reporting, which `SECURITY.md` links to, secret scanning, push protection, code scanning with CodeQL's extended queries, and Dependabot's alerts and security updates.

## Security problems

Do not open a public issue. See [SECURITY.md](SECURITY.md).
