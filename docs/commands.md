# Commands

This describes every command of credrun in full. The [README](../README.md) shows how to use them together, and [Configuration](configuration.md) describes the file that they work with.

| Command | What it does |
| --- | --- |
| [`credrun PROGRAM`](#credrun) | Run a program with its secrets |
| [`credrun init`](#credrun-init) | Create the configuration file |
| [`credrun provider ls`](#credrun-provider-ls) | List the password managers, and which are enabled |
| [`credrun provider configure`](#credrun-provider-configure) | Set up a password manager, and enable it |
| [`credrun provider enable`](#credrun-provider-enable) | Turn a password manager on |
| [`credrun provider disable`](#credrun-provider-disable) | Turn a password manager off, and keep its settings |
| [`credrun provider default`](#credrun-provider-default) | Choose the provider of secrets that do not name one |
| [`credrun provider login`](#credrun-provider-login) | Give credrun access, for a password manager that needs it |
| [`credrun provider types`](#credrun-provider-types) | List the settings of each type, and the form of an address |
| [`credrun secret add`](#credrun-secret-add) | Name a secret, and say where it is kept |
| [`credrun add`](#credrun-add) | Give a program secrets, and values that are not secret |
| [`credrun container add`](#credrun-container-add) | Give a Docker container secrets |
| [`credrun run`](#credrun-run) | Run a program whose name is also a command |
| [`credrun ls`](#credrun-ls) | List the programs and containers, and the secrets they use |
| [`credrun show`](#credrun-show) | Show what a program or container is given |
| [`credrun check`](#credrun-check) | Check that secrets can be read |
| [`credrun where`](#credrun-where) | List what uses a secret |
| [`credrun edit`](#credrun-edit) | Open the configuration file in an editor |
| [`credrun config location`](#credrun-config-location) | Print the path of the configuration file |
| [`credrun config show`](#credrun-config-show) | Print the configuration file |
| [`credrun cookbook`](#credrun-cookbook) | Show the commands to add a secret, for each password manager |
| [`credrun scan`](#credrun-scan) | Find secrets in scripts and `.env` files |
| [`credrun import`](#credrun-import) | Store the values of a `.env` file |
| [`credrun trust`](#credrun-trust) | Approve a project file |
| [`credrun aliases`](#credrun-aliases) | Print aliases for your programs |
| [`credrun completion`](#credrun-completion) | Print or install completion for the Tab key |
| [`credrun version`](#credrun-version) | Print the version, commit and checksum |
| [`credrun verify`](#credrun-verify) | Compare this copy with its release |
| [`credrun help`](#credrun-help) | Describe a command |

What is the same for all of them:

- **Options can be before or after a command's arguments**, and as `--env prod` or `--env=prod`. One dash is for a single letter, such as `-v`, and two are for a word, so `-env` is a mistake. After `--`, everything is an argument. For the program that credrun runs, everything after its name belongs to the program.
- **A command that succeeds prints nothing**, unless you asked to see something. Problems go to standard error.
- **No command shows the value of a secret**, except that a program can print what it is given.
- **A command that changes the configuration** keeps your comments and the order of the file. It checks the result first, and changes nothing if that would not be valid.

## credrun

Run a program with the secrets that the configuration gives it.

```text
credrun [--env NAME] [--profile NAME] [--config FILE] [--timeout TIME] PROGRAM [ARGUMENTS]
credrun --version
credrun --help
```

**Description**

credrun finds `PROGRAM` in the configuration, by exactly that name. It reads the secrets that the entry lists, asking each password manager once. Then it starts the program with your own environment and those values. If a variable is in both, the one from the configuration wins.

- If the entry has [`run`](configuration.md#programs), that is what starts, with your arguments after its own.
- credrun looks for the program before it reads any secret, so a typing mistake does not make you approve anything.
- On macOS and Linux, credrun turns into the program, so it has the same process ID and nothing of credrun is left. If the program needs [files](configuration.md#files), a credrun process without secrets waits, to delete them. On Windows, credrun always waits.
- If any secret cannot be read, the program does not start.
- For `docker`, the secrets are for the container that the command makes, and not for `docker`. See [Docker](docker.md).
- In a directory with an approved [project file](common-tasks.md#share-a-project-with-your-team), the programs in it replace your own of the same name.

If a program has the name of one of credrun's commands, use [`credrun run`](#credrun-run).

**Options** go before the program's name.

| Option | Meaning |
| --- | --- |
| `--env NAME` | The environment to use, for secrets that have [several](configuration.md#environments). Secrets with only one address ignore it |
| `--profile NAME` | Use the settings of another program, and start `PROGRAM` as you wrote it. For `docker`, choose between containers |
| `--config FILE` | Use another configuration file. It also works before a command, as in `credrun --config FILE ls`. For a whole session or build, set the variable `CREDRUN_CONFIG` instead |
| `--timeout TIME` | Stop if the secrets are not there after this time, such as `30s` or `2m`. A number alone is in seconds. See [below](#time-limits) |
| `--version` | Print the version, and nothing else |
| `-h`, `--help` | List the commands. After a command, describe it |

### Time limits

Some password managers ask you to approve, or to sign in. If nobody is there, such as in a build or a scheduled job, `--timeout` makes credrun stop with exit status 124, and the program does not start:

```text
credrun --timeout 30s ./nightly.sh
```

- The time is for reading secrets. Once the program has started, it can run for as long as it likes.
- Before a command that asks something, such as `credrun --timeout 30s trust`, it limits how long that waits for an answer.
- For Docker, it does not count the time that Docker needs to fetch an image.
- Without it, credrun waits up to two minutes for each password manager. A longer time does not change that.

**Examples**

```text
credrun gh pr list
credrun --env prod ./deploy.sh
credrun --profile terraform ./plan.sh
```

**Exit status**

| Status | Meaning |
| --- | --- |
| The program's own | The program ran |
| 1 | credrun failed: a secret could not be read, or the program could not be found |
| 2 | There is a mistake on the command line |
| 124 | The time that `--timeout` allows was over before the program started |
| 130 | You pressed Ctrl-C before the program started. Other signals also give 128 and their number, such as 143 for `SIGTERM` |

**Environment**

| Variable | Meaning |
| --- | --- |
| `CREDRUN_CONFIG` | The configuration file to use. The option `--config` wins |
| `XDG_CONFIG_HOME` | Where the configuration directory `credrun` is, instead of `~/.config` |
| `XDG_STATE_HOME` | Where credrun keeps its own files, instead of `~/.local/state` |
| `PATH` | Where credrun looks for programs |
| `VISUAL`, `EDITOR` | The editor for [`credrun edit`](#credrun-edit), if you do not name one |
| `COMPOSE_FILE` | The Compose file, as `docker compose` uses it |

Password managers have variables of their own, such as `VAULT_TOKEN` or `AWS_PROFILE`. The [guides](password-managers.md) list them.

**Files**

| File | What it is |
| --- | --- |
| `~/.config/credrun/config.yaml` | Your [configuration](configuration.md) |
| `.credrun.yaml` | A [project file](configuration.md#project-files), in the current directory or above it |
| `~/.local/state/credrun/trusted.json` | The project files that you have approved |
| `~/.local/state/credrun/checked.json` | The released versions that credrun has [checked](#credrun-verify) |
| `~/.local/state/credrun/login-NAME.json` | A login that credrun keeps, only for [Keeper](providers/keeper.md) |

## credrun init

Create the configuration file, with no password manager enabled.

```text
credrun init [--project]
```

**Description**

The new file lists every password manager that credrun supports, each with `enabled: false` and its settings empty. It has comments that say what each section is for. It asks nothing, and connects to nothing.

It never changes a file that exists: that is an error.

| Option | Meaning |
| --- | --- |
| `--project` | Create a [project file](configuration.md#project-files), `.credrun.yaml`, in the current directory instead. It is safe to commit |

**Examples**

```bash
credrun init
```

See also: [`credrun provider configure`](#credrun-provider-configure), which is the next step.

## credrun provider ls

List the password managers in the configuration, and which are enabled.

```text
credrun provider ls
```

**Description**

The columns are the name, the type, whether it is enabled, and whether it is the default. A name can be of your own choice, so several can have the same type.

**Examples**

```console
$ credrun provider ls
NAME       TYPE       ENABLED  DEFAULT
1password  1password  no       no
aws        aws        no       no
azure      azure      no       no
google     google     no       no
keeper     keeper     no       no
vault      vault      yes      yes
```

## credrun provider configure

Set up a password manager, and enable it.

```text
credrun provider configure NAME [--type TYPE] [--set SETTING=VALUE]... [--default]
```

**Description**

`NAME` is one of the names that [`credrun provider ls`](#credrun-provider-ls) shows, or a new one of your own with `--type`.

Without `--set`, it asks for each setting. Press Enter to keep the value that is there, or to leave out an optional setting. With `--set`, it asks nothing, and changes only the settings that you give. It does not connect to the password manager.

The first provider that you set up becomes the default. That also happens if the default one is turned off.

None of the settings is secret. If a value looks like it has a secret in it, nothing is changed.

| Option | Meaning |
| --- | --- |
| `--set SETTING=VALUE` | Give a setting. Use it as often as you need. [`credrun provider types`](#credrun-provider-types) lists them |
| `--type TYPE` | Which password manager it is, for a name of your own. You cannot change the type of a provider that exists |
| `--default` | Make it the default provider |

**Examples**

Set one up without questions:

```bash
credrun provider configure vault --set address=https://vault.example.com:8200
```

Add a second account of another kind, under a name of your own:

```bash
credrun provider configure production --type aws --set region=eu-west-2 --set profile=prod
```

See also: the [guide](password-managers.md) for your password manager.

## credrun provider enable

Turn a password manager on, with the settings that it has.

```text
credrun provider enable NAME
```

**Description**

It fails, and changes nothing, if a setting that the provider needs is empty. If there is no default provider, or that is turned off, this one becomes the default.

**Examples**

```text
credrun provider enable aws
```

## credrun provider disable

Turn a password manager off, and keep its settings.

```text
credrun provider disable NAME
```

**Description**

credrun does not connect to a provider that is off. Its secrets stay in the configuration, but a program that needs one does not start.

**Examples**

```text
credrun provider disable aws
```

## credrun provider default

Choose the provider of secrets that do not name one.

```text
credrun provider default NAME
```

**Description**

This changes [`default_provider`](configuration.md#default_provider). It has to be a provider that is enabled. Each secret without a `provider` of its own is then looked for there, including the ones that you added before.

**Examples**

```text
credrun provider default vault
```

## credrun provider login

Give credrun access, for a password manager that needs it.

```text
credrun provider login NAME
```

**Description**

Only [Keeper](providers/keeper.md) needs this. The others use the login of their own tools, or ask you each time. It asks for the one-time token that Keeper shows, exchanges it for a key, and keeps the key in a file that only you can read. The token is not an option, so that it does not stay in your shell's history.

**Examples**

```text
credrun provider login keeper
```

## credrun provider types

List the password managers that credrun supports, with their settings and the form of an address.

```text
credrun provider types
```

**Description**

It works without a configuration file. A setting without `(optional)` is needed.

**Examples**

```console
$ credrun provider types
aws  (AWS Secrets Manager)
  address: NAME, or NAME#FIELD for a field of a JSON secret
  region: the region, if the profile does not say (optional)
  profile: the profile in your AWS configuration, if it is not the usual one (optional)
...
```

## credrun secret add

Name a secret, and say where it is kept.

```text
credrun secret add NAME --ref ADDRESS [--provider NAME]
```

**Description**

This adds an entry to [`secrets`](configuration.md#secrets). The secret itself stays in the password manager, and this does not read it: use [`credrun check`](#credrun-check) for that. The name can have letters, digits, `-` and `_`.

It checks the form of the address. If that looks like the secret itself, nothing is added. A name that exists is not changed: use [`credrun edit`](#credrun-edit).

| Option | Meaning |
| --- | --- |
| `--ref ADDRESS` | Where the secret is. Its form [depends on the password manager](password-managers.md). Needed |
| `--provider NAME` | The provider that has it, if that is not the default one. It has to be enabled |

**Examples**

```bash
credrun secret add github --ref "kv/github#token"
```

```bash
credrun secret add database --provider production --ref "myapp/database#password"
```

[`credrun cookbook`](#credrun-cookbook) shows an example for each password manager, with the steps before and after it.

To give a secret several addresses, one for each environment, use `credrun edit`, and see [Environments](configuration.md#environments).

## credrun add

Give a program secrets, and values that are not secret.

```text
credrun add NAME [--run PROGRAM] [--secret VARIABLE=SECRET]... [--var VARIABLE=VALUE]...
```

**Description**

This adds an entry to [`programs`](configuration.md#programs), or adds variables to one that exists. It does not change a variable that is there already. `NAME` is what you will type after `credrun`. It needs at least one of `--secret`, `--var` and `--run`.

| Option | Meaning |
| --- | --- |
| `--secret VARIABLE=SECRET` | Set a variable to a secret, by its name in the configuration. Use it as often as you need |
| `--var VARIABLE=VALUE` | Set a variable to a value that is not secret. Use it as often as you need |
| `--run PROGRAM` | The program to start, and its first arguments, if `NAME` does not say it. credrun splits it at spaces |
| `--plain` | Allow a `--var` with a name or a value like that of a secret. Without it, credrun refuses, because the file is ordinary text |

**Examples**

```bash
credrun add gh --secret GH_TOKEN=github --var GH_HOST=github.com
```

Set up one program twice, for two databases:

```bash
credrun add tf-prod --run terraform --secret TF_VAR_password=database --var TF_WORKSPACE=prod
```

```bash
credrun add tf-dev --run "terraform -chdir=dev" --secret TF_VAR_password=database --var TF_WORKSPACE=dev
```

For a program that reads its secrets from a file, see [Files](configuration.md#files).

## credrun container add

Give a Docker container secrets.

```text
credrun container add NAME (--image IMAGE | --compose DIRECTORY) --secret FILE=SECRET... [--var VARIABLE=VALUE]...
```

**Description**

This adds an entry to [`containers`](configuration.md#containers). Each secret is a file in `/run/secrets` in the container. After this, `credrun docker run` or `credrun docker compose up` gives the container its secrets. The name is only for you, and for `--profile`. An entry that exists is not changed.

| Option | Meaning |
| --- | --- |
| `--image IMAGE` | The image that `docker run` uses. `postgres` is for every tag, and `postgres:17` only for that one |
| `--compose DIRECTORY` | The directory of a Compose file. Use this or `--image` |
| `--secret FILE=SECRET` | Put a secret in `/run/secrets/FILE`. For Compose, `FILE` is the name of a secret in the Compose file. Needed, and you can use it several times |
| `--var VARIABLE=VALUE` | Set a variable that is not secret. Only with `--image`, because a Compose file has its own |
| `--plain` | Allow a `--var` that looks like a secret |

**Examples**

```bash
credrun container add db --image postgres --secret password=database --var POSTGRES_PASSWORD_FILE=/run/secrets/password
```

```bash
credrun container add shop --compose "$PWD" --secret db_password=database
```

See also: [Docker](docker.md), which has complete examples.

## credrun run

Run a program, even if its name is also one of credrun's commands.

```text
credrun run [--env NAME] [--profile NAME] [--timeout TIME] PROGRAM [ARGUMENTS]
```

**Description**

This does the same as [`credrun PROGRAM`](#credrun). Use it for a program that is called, for example, `add` or `help`, and in scripts, where a later version of credrun could have a new command with your program's name.

| Option | Meaning |
| --- | --- |
| `--env NAME` | The environment to use, for secrets that have several |
| `--profile NAME` | Use the settings of another program |
| `--timeout TIME` | Stop if the secrets are not there [in time](#time-limits) |

**Examples**

```text
credrun run --env prod ./deploy.sh
```

## credrun ls

List the programs and containers, and the secrets they use.

```text
credrun ls
```

**Description**

The columns are the name, what it is for, whether it is from your file or a project's, the variables and files that it gets, and the names of its secrets. It reads no secrets. It includes the entries of a [project file](configuration.md#project-files) for the current directory, and marks them if you have not approved it.

**Examples**

```text
credrun ls
```

## credrun show

Show what a program or a container is given, without secret values.

```text
credrun show [--env NAME] NAME
```

**Description**

There is one line for each variable or file, with its kind and value. For a secret, that is its name and address. It reads no secrets. If a secret has several environments, choose one with `--env`.

| Option | Meaning |
| --- | --- |
| `--env NAME` | The environment to use, for secrets that have several |

**Examples**

```text
credrun show gh
```

## credrun check

Check that secrets can be read, without showing them.

```text
credrun check [-v] [--env NAME] [--timeout TIME] [NAME...]
```

**Description**

This asks the password managers for the secrets of these programs and containers, or of all of them if you name none. You may have to approve. It prints each secret that cannot be read, with the reason, and nothing if all can. It checks every environment, unless you choose one.

| Option | Meaning |
| --- | --- |
| `-v` | Also list the secrets that can be read |
| `--env NAME` | Check only this environment |
| `--timeout TIME` | Stop if there is no answer [in time](#time-limits) |

**Examples**

```text
credrun check
credrun check -v gh
```

**Exit status:** 1 if any secret cannot be read, and 124 if the time was over.

## credrun where

List what uses a secret, before you replace or remove it.

```text
credrun where TEXT
```

**Description**

This finds each secret whose name or address contains `TEXT`, in capital or small letters. It lists the programs and containers that use it. It reads no secrets.

**Examples**

```text
credrun where github
```

## credrun edit

Open the configuration file in an editor.

```text
credrun edit [EDITOR]
```

**Description**

`EDITOR` is the program to use. Without it, that is `$VISUAL`, then `$EDITOR`, then `vi`. It can have arguments, in quotes, such as `"code --wait"`.

When the editor ends, credrun checks the file, and reports a mistake. Your changes are saved in any case. `code` alone ends at once and leaves its window open, so then credrun checks the file before you have changed it. With `--wait`, it checks when you close the file. If there is no configuration file, it creates one first, as [`credrun init`](#credrun-init) does.

**Examples**

```text
credrun edit code
credrun edit "code --wait"
```

## credrun config location

Print the path of the configuration file.

```text
credrun config location
```

**Description**

It is the full path of the file that credrun would use: the one in `--config`, then in the variable `CREDRUN_CONFIG`, and then [the usual one](configuration.md#the-file). It prints that even if there is no such file yet. The quotes in the example are for a path with a space in it.

**Examples**

```text
code "$(credrun config location)"
```

## credrun config show

Print the configuration file.

```text
credrun config show
```

**Description**

It prints the file exactly as it is, with its comments, even if there is a mistake in it. The file has the addresses of secrets, and not their values.

**Examples**

```text
credrun config show
```

## credrun cookbook

Show the commands to add a secret, for each password manager.

```text
credrun cookbook [PROVIDER]
```

**Description**

This is for when you know what you want, and not how to write it. It shows how to store a secret, set up the password manager, log in, name the secret and give it to a program, as commands to copy and change. It runs none of them.

`PROVIDER` is the name of one in your configuration, or a [type](#credrun-provider-types). Without it, you get those that you have enabled, or all of them if there are none.

**Examples**

```text
credrun cookbook vault
```

## credrun scan

Find secrets in scripts and `.env` files, without showing them.

```text
credrun scan [--provider NAME] PATH...
```

**Description**

This helps you to find the secrets that you could move to a password manager. It lists the file and line of each value that looks like a secret, and the variable that it is given to. It never shows the value, changes nothing, and connects to nothing.

`PATH` is a file, or a directory. In a directory it reads every `.env` file, script (`.sh`, `.bash`, `.zsh`, `.ksh`, `.fish`, `.bat`, `.cmd`, `.ps1`, `.psm1`) and startup file of a shell, such as `.zshrc`, also in the directories below. It leaves out `.git`, `node_modules`, `vendor` and `.venv`. A file that you name yourself can be of any kind.

It looks for names such as `API_TOKEN` or `DB_PASSWORD`, for values that begin like a well-known token, for web addresses with a password, and for private keys. It includes comments. It leaves out values that come from somewhere else, such as `$OTHER`. **It only guesses**, so it can miss a secret, and some of what it finds is harmless.

| Option | Meaning |
| --- | --- |
| `--provider NAME` | Print a configuration to start from, instead of the list. `NAME` is a provider in your configuration, or a [type](#credrun-provider-types) |

With `--provider`, each value that it found has an entry with a suggested address, and each file has an entry under `programs`. The comments at the top say what to do with it. For a whole `.env` file with Vault, OpenBao or 1Password, [`credrun import`](#credrun-import) does more of the work.

**Examples**

```text
credrun scan ~/.zshrc
credrun scan --provider vault . > found.yaml
```

**Exit status:** 0 whether it finds something or not, and 1 if there was a file that it could not read. The rest is then still in the list.

## credrun import

Store the values of a `.env` file in a password manager, as a new item.

```text
credrun import [--provider NAME] --item ITEM --name NAME [--program NAME] FILE
```

**Description**

Each value becomes a field of the new item, and a secret in your configuration. `FILE` can be `-`, for standard input. This works with Vault and OpenBao, and with 1Password.

It reads lines of the form `NAME=value`, with or without `export` before them, and with or without quotes. It skips comments and empty values. It does not replace `$NAME` in a value.

It checks that the configuration can be changed before it stores anything. It does not delete `FILE`: check the result, and then do that yourself.

| Option | Meaning |
| --- | --- |
| `--item ITEM` | The new item, in the form that its provider uses: a mount and a path, such as `kv/myapp`, or a vault and a title, such as `Private/MyApp`. Needed |
| `--name NAME` | What the names of the secrets begin with. With `myapp`, `API_KEY` becomes `myapp-api-key`. Needed |
| `--provider NAME` | The provider to store it with, if that is not the default one |
| `--program NAME` | Also set up this program, with a variable for each value |

**Examples**

```text
credrun import --item kv/myapp --name myapp --program myapp .env
```

## credrun trust

Approve the project file for the current directory.

```text
credrun trust [--yes | --revoke]
```

**Description**

A [project file](configuration.md#project-files) could ask for any secret that you have named, so credrun does not use one that you have not approved. This shows everything in it, with the text of its templates, and asks. It marks variables that commonly make a program run code.

The approval is for the exact content of the file and its templates. If one changes, approve it again. If there is nothing to approve, this does nothing.

| Option | Meaning |
| --- | --- |
| `--yes` | Approve without asking, and without showing it. Read the file first |
| `--revoke` | Withdraw the approval. This also works if the file is gone |

**Examples**

```text
credrun trust
```

**Exit status:** 1 if you do not approve.

## credrun aliases

Print aliases, so that you can leave out `credrun`.

```text
credrun aliases bash|fish|zsh
```

**Description**

There is an alias for each program in your own configuration, such as `alias gh='credrun run gh'`. If you have containers, there is one for `docker`. Programs from a project file have none, because the alias would stay after you leave the project. Aliases work only in an interactive shell, and not in scripts.

**Examples**

For zsh, add this to `~/.zshrc`. For bash it is the same, with `bash`:

```text
eval "$(credrun aliases zsh)"
```

For fish, add this to `~/.config/fish/config.fish`:

```text
credrun aliases fish | source
```

## credrun completion

Print or install completion for the Tab key.

```text
credrun completion bash|fish|powershell|zsh [--install]
```

**Description**

With this, the Tab key completes credrun's commands and options, and the names in your configuration: programs, containers, secrets, providers and environments. After the name of a program, it completes what that program would, as in `credrun git sta`. In bash, that needs the package `bash-completion`.

It only reads your configuration. It never asks a password manager. It leaves out project files that you have not approved.

With `--install`, credrun adds one line to the file that your shell reads when it starts. Open a new terminal to use it. If the line is there already, nothing changes. The line asks the installed credrun for its script, so there is nothing to do after an update.

| Shell | The file |
| --- | --- |
| `zsh` | `~/.zshrc`, or the same in `$ZDOTDIR` |
| `bash` | `~/.bashrc`. On macOS, the first of `~/.bash_profile`, `~/.bash_login` and `~/.profile` that exists |
| `fish` | `~/.config/fish/completions/credrun.fish`, or the same in `$XDG_CONFIG_HOME` |

| Option | Meaning |
| --- | --- |
| `--install` | Add the line, instead of printing the script. Not for PowerShell |

**Examples**

```text
credrun completion zsh --install
```

For PowerShell, add this to the file that `$PROFILE` names:

```powershell
credrun completion powershell | Out-String | Invoke-Expression
```

To remove it, delete the line with `credrun completion` from the file.

The package for Ubuntu and Debian comes with completion for `bash`, `fish` and `zsh`, so it does not need this.

## credrun version

Print the version, commit and checksum of this copy.

```text
credrun version
```

**Description**

The checksum is the SHA-256 of the program file. You can compare it with `SHA256SUMS` in the release. `credrun --version` prints only the version. This works even in a copy that does not match its release.

**Examples**

```text
credrun version
```

## credrun verify

Compare this copy with its release on GitHub.

```text
credrun verify
```

**Description**

This downloads the checksums of the release with the same version, and compares. It prints nothing if they match. A released copy does the same by itself, the first time that it runs. A copy that you built yourself has nothing to compare with, so this fails.

It finds a damaged copy, but a fake one could leave the check out. [Checking a release](install.md#check-a-download) shows how to be sure.

**Examples**

```text
credrun verify
```

**Exit status:** 1 if the copy does not match, or if that cannot be checked.

## credrun help

Describe a command, or list them all.

```text
credrun help [COMMAND]
```

**Description**

`credrun help add` is the same as `credrun add --help`. For a group, such as `credrun help provider`, it lists the commands in it.

**Examples**

```text
credrun help
credrun help secret add
```
