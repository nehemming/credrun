# credrun

[![Build](https://github.com/nehemming/credrun/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/nehemming/credrun/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/nehemming/credrun.svg)](https://pkg.go.dev/github.com/nehemming/credrun) [![codecov](https://codecov.io/gh/nehemming/credrun/branch/main/graph/badge.svg)](https://codecov.io/gh/nehemming/credrun) [![License](https://img.shields.io/badge/license-MIT-blue)](https://github.com/nehemming/credrun/blob/main/LICENSE)

**Stop leaving passwords and API keys in files on your computer. Keep them in your password manager, and let credrun hand them to your programs when they run.**

Use it as a command in your terminal, with the tools you already have. Or use it as a [Go package](docs/go.md), so that a program you are writing can read its own secrets.

## Why you might want this

Many of the tools that developers use need a secret: a token for GitHub, a key for a cloud service, a password for a database. The easy way to provide one is to paste it into a file and forget about it:

```text
# ~/.zshrc
export GH_TOKEN=your-real-token
```

It works, but that token is now sitting on your disk as ordinary text. Every program you start from that terminal is given it, whether it needs it or not. It gets copied into your backups. If the file is a `.env` in a project, one careless commit can publish it. And when the token has to change, you have to remember everywhere you pasted it.

You probably have a safer place for it already: your password manager. The trouble is that your tools don't know how to look there.

**credrun is the missing link.** Put its name in front of the command you were going to run anyway:

```text
credrun gh pr list
```

credrun gets the GitHub token from your password manager, starts `gh` with it, and gets out of the way. `gh` works as it always has. The token was never saved in a file, and no other program was given it.

### What you get

- **Nothing to leak from your settings.** credrun's own file says *where* each secret is kept, never what it is.
- **Each program gets only what it needs.** Your GitHub token goes to `gh`, and not to everything else you run.
- **Change a secret once.** Update it in your password manager, and the next run uses the new value.
- **Your tools stay the same.** If a program can read an environment variable or a file, it works with credrun. So do Docker containers.
- **Use it in your own code.** credrun is also a Go package. Your program can read its secrets directly, with the same settings, and without the `credrun` command.
- **Use the password manager you have.** AWS Secrets Manager, Azure Key Vault, Google Cloud Secret Manager, Keeper, 1Password, HashiCorp Vault and OpenBao all work, and you can use several together.

credrun is free, open source, and runs on macOS, Linux and Windows. It is made for people working at their own computer, not for servers.

## Contents

1. [How it works](#how-it-works): the idea, in one minute
2. [Install](#install): get credrun onto your computer
3. [Your first secret](#your-first-secret): set up one program, from start to finish
4. [The settings file](#the-settings-file): what is in it, and how to change it later
5. [What else you can do](#what-else-you-can-do): shorter commands, several accounts, teams, Docker and Go
6. [Is it safe?](#is-it-safe): what credrun protects you from, and what it can't
7. [Find out more](#find-out-more): all the guides
8. [Help and contributing](#help-and-contributing)

## How it works

You tell credrun three things, once:

1. **Which password manager you use.** For example, "I use Vault, at this address."
2. **Where a secret is kept in it, and a short name for it.** For example, "`github` is the token in my GitHub entry."
3. **Which program needs it.** For example, "`gh` needs `github`, and looks for it in `GH_TOKEN`."

`GH_TOKEN` is an *environment variable*: a named value that a program is given when it starts. Many tools read their secrets this way, and their documentation tells you which names they look for.

From then on, this is what happens each time you type `credrun gh pr list`:

1. credrun looks up what `gh` needs.
2. It asks your password manager for it. Some password managers ask you to approve this.
3. It starts `gh` with the value in `GH_TOKEN`.

If you ever move a secret, or change to another password manager, you change where its name points. Your programs don't notice.

## Install

**On a Mac**, with [Homebrew](https://brew.sh):

```text
brew install --cask nehemming/tap/credrun
```

**On Ubuntu or Debian**, download the `.deb` file from the [releases page](https://github.com/nehemming/credrun/releases), and install it:

```text
sudo apt install ./credrun-linux-amd64.deb
```

**On Windows**, download `credrun-windows-amd64.msi` from the [releases page](https://github.com/nehemming/credrun/releases), and open it.

Windows may warn you the first time, because credrun does not have a paid certificate from Microsoft. macOS may block version 0.1.0, but not later ones. The [installation guide](docs/install.md) shows what to do about that. It also has other ways to install, how to check that a download is genuine, and how to update or remove credrun.

## Your first secret

This example sets up `gh`, GitHub's command-line tool, with a token that is kept in HashiCorp Vault. If you use another password manager, the steps are the same, and only steps 2 and 3 look different.

> **Just want a look?** The [practice run](docs/practice.md) uses a pretend password manager on your own computer. It needs Docker, but no account and no real secrets.

**1. Create the settings file.**

```bash
credrun init
```

**2. Connect your password manager.** For Vault, credrun needs the address of the server:

```bash
credrun provider configure vault --set address=https://vault.example.com:8200
```

Each password manager has its own page, which shows how to connect it and how to log in: [AWS Secrets Manager](docs/providers/aws.md) · [Azure Key Vault](docs/providers/azure.md) · [Google Cloud Secret Manager](docs/providers/google.md) · [Keeper](docs/providers/keeper.md) · [1Password](docs/providers/1password.md) · [Vault and OpenBao](docs/providers/vault.md)

**3. Give the secret a short name.** Here, `github` is the name. After `--ref` is the address, which says where the secret is kept: the field `token` of `kv/github`.

```bash
credrun secret add github --ref "kv/github#token"
```

**4. Say which program needs it.** This gives `gh` the secret called `github`, in the variable `GH_TOKEN`:

```bash
credrun add gh --secret GH_TOKEN=github
```

**5. Check it.** This tries to read the secret, and tells you whether it worked. It never shows the secret itself:

```bash
credrun check -v
```

**6. Use it.**

```bash
credrun gh pr list
```

That's it. If you had the token in a file before, delete it from there now. It's also wise to replace the token with a new one, because copies of the old one may still be in your backups.

### Add a second password manager

You can use more than one. Suppose that your database password is in AWS Secrets Manager. Connect that too, name the secret, and give it to `psql`, the PostgreSQL client:

```bash
credrun provider configure aws --set region=eu-west-2
```

```bash
credrun secret add database --provider aws --ref "myapp/database#password"
```

```bash
credrun add psql --secret PGPASSWORD=database
```

Now `credrun psql` gets its password from AWS, and `credrun gh` still gets its token from Vault.

## The settings file

Those commands wrote everything down in one text file, `~/.config/credrun/config.yaml`. Leaving out its comments, and the password managers that you haven't turned on, this is what it says:

```yaml
providers:  # the password managers you use
  vault:
    enabled: true
    address: https://vault.example.com:8200
  aws:
    enabled: true
    region: eu-west-2

default_provider: vault  # used if a secret doesn't say

secrets:  # a short name, and where it is kept
  github:
    ref: kv/github#token
  database:
    provider: aws
    ref: myapp/database#password

programs:  # which program gets which secret
  gh:
    secrets:
      GH_TOKEN: github
  psql:
    secrets:
      PGPASSWORD: database
```

There are no secrets in it, only where to find them. The [configuration guide](docs/configuration.md) explains every setting.

### Changing things later

**If a secret has a new value,** change it in your password manager. There is nothing to do in credrun.

**To change anything else,** such as which secret a program gets, or where a secret is kept, open the file:

```bash
credrun edit
```

Change a line, or delete one, then save the file and close your editor. credrun checks it, and tells you if something is wrong.

You can still use `credrun add` and `credrun secret add` to add new things. They never replace something that is already there, so you can't overwrite it by accident. To look before you change anything:

| Command | What it shows |
| --- | --- |
| `credrun ls` | Everything you have set up |
| `credrun show gh` | What `gh` is given |
| `credrun where github` | Every program that uses `github` |

## What else you can do

Start with what you need today. Each of these has a guide for when you want more.

**Leave out the word `credrun`.** Add this line to `~/.zshrc`, and `gh pr list` is enough. It works for [bash and fish](docs/common-tasks.md#leave-out-the-word-credrun) too:

```bash
eval "$(credrun aliases zsh)"
```

**Use one tool with two accounts.** Give each account a command of its own. Here, `credrun gh-work` runs `gh` with your work token. [More about several setups](docs/common-tasks.md#set-up-one-program-in-several-ways):

```bash
credrun secret add github-work --ref "kv/github-work#token"
```

```bash
credrun add gh-work --run gh --secret GH_TOKEN=github-work
```

**Get rid of a `.env` file.** credrun can move what is in it to 1Password, Vault or OpenBao, and set up your program to match. [How to move a `.env` file](docs/common-tasks.md#move-a-env-file).

**Share a setup with your team.** Commit a small file that says which secrets a project needs, by name. Everyone keeps the values in their own password manager. [How to share a project](docs/common-tasks.md#share-a-project-with-your-team).

**Give secrets to a Docker container**, without putting them in the image, or where `docker inspect` can show them. [How to use Docker](docs/docker.md).

**Read secrets from your own Go program**, with the same settings. [How to use the Go package](docs/go.md).

## Is it safe?

You are trusting credrun with your secrets, so it is fair to ask.

**What it does to protect them:**

- It never saves a secret in its settings, and never shows one in a message or a log. If a program needs a file, credrun makes a temporary one that only you can read, and deletes it when the program ends.
- It talks to your password manager itself. It never runs another command to get a secret, because that command could be a fake.
- Released programs check that they have not been damaged or changed, and refuse to run if they have.

**What it can't do:**

- A program that you give a secret to can do anything with it. Only give secrets to programs that you trust.
- Docker keeps a container's secrets on your disk until you remove the container.
- It can't protect a computer that already has harmful software running on it.
- For most password managers, you still have to log in with their own tool, and that tool may save your login on disk. Keeper is the one case where credrun saves a login itself, in a file that only you can read.

The [security guide](docs/security.md) explains all of this in detail, including the limits.

## Find out more

| If you want to | Read |
| --- | --- |
| Install, update or remove credrun, or check a download | [Installation](docs/install.md) |
| Try it safely, with a pretend password manager | [Practice run](docs/practice.md) |
| Connect your password manager, or fix a problem with it | The page for yours: [AWS](docs/providers/aws.md), [Azure](docs/providers/azure.md), [Google](docs/providers/google.md), [Keeper](docs/providers/keeper.md), [1Password](docs/providers/1password.md), [Vault and OpenBao](docs/providers/vault.md) |
| Use several password managers, or two accounts with one | [Password managers](docs/password-managers.md) |
| Do more with it from day to day | [Common tasks](docs/common-tasks.md) |
| Give secrets to containers | [Docker](docs/docker.md) |
| Read secrets in a Go program | [Go package](docs/go.md) |
| Know exactly how secrets are protected | [Security](docs/security.md) |
| Look up a command | [Commands](docs/commands.md) |
| Look up a setting in the file | [Configuration](docs/configuration.md) |

In the terminal, `credrun help` lists every command, and `credrun help add` explains one, here `add`.

## Help and contributing

Something not working, or not clear? [Open an issue](https://github.com/nehemming/credrun/issues). Please don't put a real secret in it. If you have found a security problem, [report it privately](SECURITY.md) instead.

Want to change something? [CONTRIBUTING.md](CONTRIBUTING.md) explains how the code is organized, how to test it, and how to add another password manager.

credrun is available under the [MIT license](LICENSE).
