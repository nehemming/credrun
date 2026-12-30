# Installation

credrun runs on macOS, Linux and Windows. Choose your system below. You also need an account with one of the [password managers](password-managers.md) that credrun supports.

- [macOS](#macos)
- [Ubuntu and Debian](#ubuntu-and-debian)
- [Windows](#windows)
- [Any system, without an installer](#any-system-without-an-installer)
- [From source](#from-source)
- [Check a download](#check-a-download)

## macOS

You need macOS 13 or later, and [Homebrew](https://brew.sh):

```text
brew install --cask nehemming/tap/credrun
```

Apple checks every version after v0.1.0 for malware, so macOS does not block it. The first time, your Mac needs an internet connection to look up the result. macOS may block v0.1.0 itself. To allow it, open **System Settings > Privacy & Security** after that first try.

- **To update:** `brew upgrade`
- **To remove:** `brew uninstall --cask credrun`

## Ubuntu and Debian

You need Ubuntu 22.04, Debian 12, or later. Download the file for your computer from the [releases page](https://github.com/nehemming/credrun/releases). Most computers need `credrun-linux-amd64.deb`. One with an Arm processor needs `credrun-linux-arm64.deb`. Then install it:

```text
sudo apt install ./credrun-linux-amd64.deb
```

- **To update:** install a later file in the same way.
- **To remove:** `sudo apt remove credrun`

## Windows

Download `credrun-windows-amd64.msi` from the [releases page](https://github.com/nehemming/credrun/releases), and open it. Then open a new terminal, so that it can find credrun. This installer also works on computers with an Arm processor.

Windows warns you about the installer, because it does not have a publisher's signature. You can [check the download](#check-a-download) before you continue.

- **To update:** install a later file in the same way.
- **To remove:** use **Settings > Apps**.

## Any system, without an installer

credrun is a single program, so you can also put it in place yourself:

1. Download the program for your computer from the [releases page](https://github.com/nehemming/credrun/releases).
2. [Check the download](#check-a-download).
3. Name it `credrun`, or `credrun.exe` on Windows.
4. On macOS and Linux, make it executable with `chmod +x credrun`.
5. Move it to a directory in your `PATH`, which is the list of places where your terminal looks for programs.

## From source

You need Go 1.27 or later. On macOS and Linux you also need a C compiler: on macOS, `xcode-select --install` gives you one. From a copy of this repository:

```bash
make install
```

Build with Go 1.27.5 or newer if you can: earlier 1.27 releases have known vulnerabilities in the standard library.

This puts `credrun` in `$(go env GOPATH)/bin`, which must be in your `PATH`. On Windows, this makes `credrun.exe`, which you can put in a directory in your `PATH`:

```powershell
go run github.com/goreleaser/goreleaser/v2@v2.20.7 build --snapshot --clean --single-target --id windows --output credrun.exe
```

That copy works in the same way, but is about 30 MB instead of 12 MB. Only `make` leaves out a large part of the 1Password SDK that credrun does not use.

## Check a download

You don't have to do this, but it proves that a download came from this project and that nobody has changed it.

GitHub builds each release from its version tag. It then signs every file with [Sigstore](https://www.sigstore.dev), a free public service, to record which commit and workflow made it. This covers the programs, the installers and the packages, on every system. Check a download with the [GitHub CLI](https://cli.github.com) before you run it, using the version you downloaded:

```bash
gh attestation verify credrun-darwin-arm64 --repo nehemming/credrun --signer-workflow nehemming/credrun/.github/workflows/release.yml --source-ref refs/tags/v1.2.3
```

Releases after v0.1.0 also have the signature as a file, `credrun.sigstore.json`. With it, you can use Sigstore's own tool, [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/), and need no GitHub account. Download both files, and use your version in place of `v1.2.3`:

```bash
cosign verify-blob-attestation --bundle credrun.sigstore.json --type slsaprovenance1 --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity https://github.com/nehemming/credrun/.github/workflows/release.yml@refs/tags/v1.2.3 credrun-linux-amd64.deb
```

It prints `Verified OK`. Do not use a file that fails either check.

The release also has a `SHA256SUMS` file. A released program compares itself with that file, and refuses to run anything if it does not match. It downloads the file from GitHub the first time that a version runs, and records the result in `~/.local/state/credrun/checked.json`, so after that it works offline. `credrun version`, `credrun verify` and the Tab key always work. `verify` asks GitHub again.

This finds a damaged or altered copy, or one with the wrong version, but it is not proof: a fake credrun could leave the check out. Only a check made by another program, as above, can catch that. A copy you built yourself is not checked, because there is nothing to compare it with.
