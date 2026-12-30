# Changelog

Each change is recorded under the version it is released in, when the change is made.

## Unreleased

- Options follow the convention of POSIX and GNU: one dash for a letter, such as `-v`, and two for a word, such as `--version`. **This can break a script** that has one dash before a word, such as `credrun -env prod`, or a value for an option that has none, such as `--yes=true`. Both are now errors. The first names the option to use.
- `credrun edit` can be told which editor to use, as in `credrun edit code`.
- The variable `CREDRUN_CONFIG` names the configuration file, as `--config` does. `credrun config location` prints its path, and `credrun config show` prints the file.
- `--timeout`, such as `--timeout 30s`, stops credrun with exit status 124 if the secrets, or an answer, are not there in time.
- `credrun cookbook` shows the commands to add a secret, for each password manager. `credrun secret add --help` has an example for each.
- `credrun scan` finds what looks like a secret in scripts and `.env` files, without showing it, and can write a configuration to start from.
- `config`, `cookbook` and `scan` are now commands. For a program with one of these names, use `credrun run`.
- On Windows, the installer of a release replaces a release candidate of the same version. Before, both stayed installed.

## v0.1.1

- The macOS programs are signed with a certificate from Apple, and checked by Apple, so that macOS no longer blocks them.
- Each release has its Sigstore signature as a file, `credrun.sigstore.json`, which now covers `SHA256SUMS` too. Every file is checked against it before the release is published.

## v0.1.0

- First version: run programs with secrets from AWS Secrets Manager, Azure Key Vault, Google Cloud Secret Manager, Keeper, 1Password, and Vault or OpenBao.
- `credrun init` lists every password manager, turned off, and `credrun provider configure` sets one up.
- Completion for the Tab key in bash, fish, PowerShell and zsh: `credrun completion SHELL --install`.
- `credrun help COMMAND`, and a full reference of the commands and the configuration in `docs`.
- Secrets for Docker containers, by image or by Compose file.
- The Go package `github.com/nehemming/credrun`, for programs that read secrets themselves.
- macOS, Linux and Windows.
- Installers: a Homebrew cask, a package for Ubuntu and Debian, and an MSI for Windows.
- Programs of about 12 MB, without debug information or the parts of the 1Password SDK that credrun does not use.
- Released programs refuse to run unless they match their published checksum.
