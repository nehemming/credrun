# credrun

[![Build](https://github.com/nehemming/credrun/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/nehemming/credrun/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/nehemming/credrun.svg)](https://pkg.go.dev/github.com/nehemming/credrun)
[![codecov](https://codecov.io/gh/nehemming/credrun/branch/main/graph/badge.svg)](https://codecov.io/gh/nehemming/credrun)
[![License](https://img.shields.io/github/license/nehemming/credrun)](https://github.com/nehemming/credrun/blob/main/LICENSE)

Run a program with secrets from your password manager, so that you do not have to keep them
on your machine.

```bash
credrun gh pr list
```

credrun looks up what `gh` needs, reads it from your password manager, and starts `gh` with the
values in its environment. Your configuration says where secrets are kept and never holds one.

- **Your password manager.** It works with [AWS Secrets Manager](#aws-secrets-manager),
  [Azure Key Vault](#azure-key-vault), [Google Cloud Secret Manager](#google-cloud-secret-manager),
  [Keeper](#keeper), [1Password](#1password), and [Vault and OpenBao](#vault-and-openbao). You can use
  several at once.
- **Readable configuration.** Say once where each secret is, and then use its name.
- **Any tool, set up more than once.** One program can have [several setups](#several-setups-for-one-program), and
  each [Docker container](#docker) can have secrets of its own.
- **No other tools.** Everything is compiled in. credrun never gets a secret from another command.
- **Command or library.** Go programs can [read secrets themselves](#use-in-a-go-program).

Contents: [Install](#install) · [Quick start](#quick-start) · [How it fits together](#how-it-fits-together) ·
[Password managers](#password-managers) · [Commands](#commands) · [A complete example](#a-complete-example) ·
[Configuration](#configuration) · [Docker](#docker) · [Use in a Go program](#use-in-a-go-program) ·
[Project files](#project-files) · [Security](#security) · [Development](#development)

Reference: [every command](docs/commands.md) · [every setting](docs/configuration.md) ·
[the Go package](https://pkg.go.dev/github.com/nehemming/credrun)

## Install

credrun runs on macOS, Linux and Windows, on amd64 and arm64 processors. It needs an account
with one of the [password managers](#password-managers) that it supports.

**macOS 13 or later,** with [Homebrew](https://brew.sh). `brew upgrade` updates it, and `brew uninstall --cask credrun` removes it:

```text
brew install --cask nehemming/tap/credrun
```

The macOS programs are not notarized by Apple, so macOS may block one that Homebrew or a browser downloaded. To allow it, open
**System Settings > Privacy & Security** after the first try.

**Ubuntu 22.04, Debian 12, or later.** Download `credrun-linux-amd64.deb` or `credrun-linux-arm64.deb` from the
[releases](https://github.com/nehemming/credrun/releases). To update, install a later one. `apt remove credrun` removes it:

```text
sudo apt install ./credrun-linux-amd64.deb
```

**Windows.** Download `credrun-windows-amd64.msi` from the [releases](https://github.com/nehemming/credrun/releases) and open it. It
puts credrun in `Program Files` and in the `PATH` of new terminals. To update, install a later one. To remove it, use
**Settings > Apps**. The installer has no publisher's signature, so Windows warns you about it. It also works on arm64.

**Only the program,** for any of these systems. Download the one for your computer from the
[releases](https://github.com/nehemming/credrun/releases), [check it](#checking-a-release), name it
`credrun` (`credrun.exe` on Windows), and put it in a directory in your `PATH`. On macOS and Linux,
also make it executable with `chmod +x`.

**From source.** You need Go 1.27 or later. On macOS and Linux you also need a C compiler: on
macOS, `xcode-select --install` gives you one. From a copy of this repository:

```bash
make install
```

Build with Go 1.27.5 or newer if you can: earlier 1.27 releases have known vulnerabilities in the
standard library.

This puts `credrun` in `$(go env GOPATH)/bin`, which must be in your `PATH`. On Windows, this makes
`credrun.exe`, which you can put in a directory in your `PATH`:

```powershell
go run github.com/goreleaser/goreleaser/v2@v2.20.7 build --snapshot --clean --single-target --id windows --output credrun.exe
```

### Checking a release

GitHub builds each release from its version tag, and signs a statement of which commit and workflow
made it. Check a download with the [GitHub CLI](https://cli.github.com) before you run it, using the
version you downloaded:

```bash
gh attestation verify credrun-darwin-arm64 --repo nehemming/credrun --signer-workflow nehemming/credrun/.github/workflows/release.yml --source-ref refs/tags/v1.2.3
```

The release also has a `SHA256SUMS` file. A released program compares itself with that file, and
refuses to run anything if it does not match. It downloads the file from GitHub the first time that
a version runs, and records the result in `~/.local/state/credrun/checked.json`, so after that it
works offline. `credrun version`, `credrun verify` and the Tab key always work. `verify` asks GitHub again.

This finds a damaged or altered copy, or one with the wrong version, but it is not proof: a fake
credrun could leave the check out. Only a check made by another program, as above, can catch that.
A copy you built yourself is not checked, because there is nothing to compare it with.

## Quick start

1. Create the configuration file:

   ```bash
   credrun init
   ```

   It lists every [password manager](#password-managers) that credrun supports, with all of them turned off.

2. Turn on the one that you use. This asks for its settings, and the first one that you set up becomes the default:

   ```text
   credrun provider configure NAME
   ```

   `credrun provider ls` lists the names. Each password manager has a [guide](#password-managers), and you can use several.

3. Name a secret, and say where it is kept. What an address looks like depends on the password manager,
   and its section shows that too:

   ```text
   credrun secret add github --ref ADDRESS
   ```

4. Say what a program needs. Use `--secret` for a secret, by its name, and `--var` for a value that is not
   secret:

   ```bash
   credrun add gh --secret GH_TOKEN=github --var GH_HOST=github.com
   ```

5. Check that credrun can read the secret. It prints nothing if all is well:

   ```bash
   credrun check
   ```

6. Run the program:

   ```bash
   credrun gh pr list
   ```

To change or remove something, use `credrun edit`. To try all this without an account, follow the
[complete example](#a-complete-example).

To leave out `credrun`, add aliases for all your configured programs to `~/.zshrc`:

```bash
eval "$(credrun aliases zsh)"
```

Now `gh pr list` is enough. `aliases` also supports `bash`, and `fish` with
`credrun aliases fish | source`. Aliases work only in an interactive shell, so scripts need to call
`credrun gh`.

To complete commands, options and the names in your configuration with the Tab key, install that for your shell, and open a new
terminal. It works for `zsh`, `bash` and `fish`, and [for PowerShell](docs/commands.md#credrun-completion) with one line of your own:

```bash
credrun completion zsh --install
```

## How it fits together

The configuration has three layers, and each uses only names from the one before it:

| Section | Says | Example |
| --- | --- | --- |
| `providers` | Which password managers are enabled, and their settings | `work` is a Vault server |
| `secrets` | Which provider keeps each secret, and its address there | `github` is at `kv/github#token` in `work` |
| `programs` and `containers` | Which secrets each one gets | `gh` gets `github` in the variable `GH_TOKEN` |

- **Only `secrets` has addresses.** A program cannot name an address, only a secret. So when a secret
  moves, or you change to another password manager, you change one line, and no program notices.
- **A secret without a `provider` is with the `default_provider`.** The first provider that you set up
  becomes the default. `credrun provider default NAME` changes it.
- **A shared project can ask only for secrets that you have named.** It cannot reach the rest of your
  password manager.

## Password managers

Every copy of credrun supports all of these, and prefers none. `credrun init` lists them all in the configuration, turned off,
and credrun uses only those that you turn on. Each guide below says what to set up, how to write an address, and what to do when
something goes wrong.

| Password manager | How you log in | Does credrun keep a login? |
| --- | --- | --- |
| [AWS Secrets Manager](#aws-secrets-manager) | `aws sso login`, or access keys | No. It uses the one that AWS's tools keep |
| [Azure Key Vault](#azure-key-vault) | Your browser opens each time | No |
| [Google Cloud Secret Manager](#google-cloud-secret-manager) | `gcloud auth application-default login` | No. It uses the one that Google's tools keep |
| [Keeper](#keeper) | A one-time token, once | Yes, in a private file |
| [1Password](#1password) | You approve in the app each time | No |
| [Vault and OpenBao](#vault-and-openbao) | `vault login` or `bao login` | No. It uses the one that those tools keep |

These are the same for all of them:

- **credrun reads secrets each time it runs.** After you change a secret in the password manager, the next run has the new
  value. A program that is already running keeps the old one.
- **Give credrun as little access as you can.** It only ever needs to read, except for
  [`credrun import`](#moving-a-env-file).
- **An address can end in `#` and the name of a field**, for a secret that is a JSON object, such as
  `myapp/database#password`. For Vault and OpenBao it always does. Keeper and 1Password have their own way to name a field.
- **`credrun check -v` says what is wrong**, for each secret. It never shows a value.

### Turning them on and off

```console
$ credrun provider ls
NAME       TYPE       ENABLED  DEFAULT
1password  1password  no       no
aws        aws        no       no
azure      azure      no       no
google     google     no       no
keeper     keeper     no       no
vault      vault      no       no
```

`credrun provider configure NAME` asks for each setting of that password manager, and turns it on. Press Enter to leave out a
setting that is optional, or to keep the answer from before. To answer in advance, such as in a script, use `--set`, as the
guides do. Then it asks nothing. None of the settings is secret.

`credrun provider disable NAME` turns one off, and keeps its settings for `credrun provider enable NAME`. credrun never connects to
one that is off, and a program that needs a secret from it does not start.

For a second account with the same password manager, choose another name, and say which type it is:

```bash
credrun provider configure aws-production --type aws --set region=us-east-1 --set profile=production
```

### AWS Secrets Manager

**1. Store a secret.** In the [Secrets Manager console](https://console.aws.amazon.com/secretsmanager/), choose **Store a new
secret** and **Other type of secret**. Each key that you add is a field for credrun. For one value without fields, use the
**Plaintext** tab.

**2. Get access.** You need the permission `secretsmanager:GetSecretValue` for the secret. This policy is for every secret
whose name starts with `myapp/`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "secretsmanager:GetSecretValue",
      "Resource": "arn:aws:secretsmanager:eu-west-2:123456789012:secret:myapp/*"
    }
  ]
}
```

If the secret is encrypted with a key of your own, you also need `kms:Decrypt` for that key.

**3. Log in** with AWS's own tool. credrun uses the same files. `aws configure sso` makes a profile, here called `dev`:

```bash
aws configure sso
```

From then on, this is enough when the login has expired:

```bash
aws sso login --profile dev
```

**4. Tell credrun.** Both settings are optional. Without them, credrun uses your usual profile and its region:

```bash
credrun provider configure aws --set region=eu-west-2 --set profile=dev
```

```bash
credrun secret add aws-database --provider aws --ref "myapp/database#password"
```

| Address | What it is |
| --- | --- |
| `myapp/database` | The whole secret |
| `myapp/database#password` | One field |
| `arn:aws:secretsmanager:eu-west-2:123456789012:secret:myapp/database-AbCdEf#password` | The same by its ARN, which you need for a secret in another account |

**Logins that work:** single sign-on, access keys, and a role (`role_arn`) that starts from either. The keys can be in the
variables `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. As with AWS's tools, `AWS_PROFILE` and `AWS_REGION` choose the profile
and the region, unless you set them here.

**Logins that do not work:** `aws login`, roles that need a code from a device (`mfa_serial`), and `credential_process`, because
that runs another program. credrun always connects to AWS itself, so it ignores `endpoint_url`.

| Message | What to do |
| --- | --- |
| `the AWS login has expired` | `aws sso login --profile dev` |
| `there is no AWS login` | Set up the profile, as in step 3. For keys in variables, set both of them |
| `set region` | Add `region` to the provider, or to the AWS profile |
| `AccessDeniedException` | You need the policy in step 2 |
| `ResourceNotFoundException` | Check the name and the region. Secrets in one region are not visible from another |

### Azure Key Vault

**1. Store a secret.** In the [Azure portal](https://portal.azure.com), open your key vault, choose **Objects > Secrets**, and then
**Generate/Import**.

**2. Get access.** You need the role **Key Vault Secrets User** for the vault. If the vault uses access policies instead of roles, you
need the secret permission **Get**.

**3. Tell credrun** the name of the vault:

```bash
credrun provider configure azure --set vault=my-vault
```

```bash
credrun secret add azure-database --provider azure --ref "database-password"
```

**4. Sign in.** There is nothing to do before you use it. Each time credrun reads a secret from Azure, your browser opens, and you choose
your account. credrun does not keep the login, so a program with several secrets asks once, and the next run asks again. It does
not use the login of the `az` command, because it would have to run `az` to get it.

| Address | What it is |
| --- | --- |
| `database-password` | The newest value |
| `database-password/0123456789abcdef0123456789abcdef` | An older version, by its ID |
| `database#password` | One field, if the value is a JSON object |

| Setting | When you need it |
| --- | --- |
| `vault` | Always. In Microsoft's clouds for China and the US government, use the whole address, such as `https://my-vault.vault.azure.cn` |
| `tenant` | If you belong to several organizations. It is the tenant's ID or domain, such as `example.com` |
| `client_id` | If your organization does not allow the app that Microsoft provides for developer tools, which is what credrun uses |

For a `client_id` of your own, an administrator registers an app. It needs the platform **Mobile and desktop applications** with the
redirect address `http://localhost`, and the delegated permission `user_impersonation` for Azure Key Vault.

| Message | What to do |
| --- | --- |
| `Forbidden` | You need the role in step 2, or the vault's firewall does not allow your network. A new role can take a few minutes to work |
| `SecretNotFound` | Check the name, and that `vault` is the right one |
| A message with `AADSTS` | Microsoft refused the sign-in, and says why. Often `tenant` or `client_id` helps |
| `no answer in time` | Sign in within two minutes. The browser has to be on the same computer as credrun |

### Google Cloud Secret Manager

**1. Store a secret.** In the [Google Cloud console](https://console.cloud.google.com/security/secret-manager), choose your project. If it
asks, enable the Secret Manager API. Then choose **Create secret**.

**2. Get access.** You need the role **Secret Manager Secret Accessor** (`roles/secretmanager.secretAccessor`). You can have it for one
secret, and not the whole project:

```bash
gcloud secrets add-iam-policy-binding database-password --project my-project --member user:you@example.com --role roles/secretmanager.secretAccessor
```

**3. Log in** with Google's own tool. This is not the same login as that of `gcloud auth login`:

```bash
gcloud auth application-default login
```

**4. Tell credrun** the ID of the project:

```bash
credrun provider configure google --set project=my-project
```

```bash
credrun secret add google-database --provider google --ref "database-password"
```

| Address | What it is |
| --- | --- |
| `database-password` | The latest version |
| `database-password/3` | Version 3 |
| `database#password` | One field, if the value is a JSON object |

**Logins that work:** the file from step 3, and the key file of a service account. For another file, set
`GOOGLE_APPLICATION_CREDENTIALS` to its path. credrun does not accept other kinds, such as workload identity, because those can get
a login from another program or address.

| Message | What to do |
| --- | --- |
| `log in (if it has expired, ...)`, or `read login` | Do step 3 again |
| `Permission ... denied` | You need the role in step 2, in the right project |
| `... has not been used in project ... or it is disabled` | Enable the Secret Manager API, as in step 1 |
| A message about a quota project | `gcloud auth application-default set-quota-project my-project` |

### Keeper

This uses Keeper Secrets Manager, which has to be part of your Keeper plan. An administrator turns it on for your role, in the
enforcement policies under **Privileged Access Manager**.

**1. Make an application.** Put the records that credrun needs in a shared folder. In the Keeper Vault, open **Secrets Manager** and
choose **Create Application**. Choose that folder, and let the application only view it. credrun cannot see anything else in
your vault.

**2. Copy the one-time token.** Keeper shows it once. It starts with your region, such as `US:` or `EU:`.

**3. Tell credrun**, and give it the token. It asks for that, so the token does not stay in your shell's history:

```bash
credrun provider configure keeper
```

```bash
credrun provider login keeper
```

```bash
credrun secret add keeper-database --provider keeper --ref "AbCdEfGhIjKlMnOpQrStUv/field/password"
```

**4. That is all.** credrun exchanges the token for a key, and does not ask again. The key is in
`~/.local/state/credrun/login-keeper.json`, which only you can read. Whoever has that file can read what you shared with the
application, so share only what credrun needs.

| Address | What it is |
| --- | --- |
| `AbCdEfGhIjKlMnOpQrStUv/field/password` | A standard field of a record. The first part is the **Record UID**, from the record's details |
| `Database/field/password` | The same by the record's title, which has to be the only one |
| `AbCdEfGhIjKlMnOpQrStUv/custom_field/API Key` | A field that you added, by its label |
| `AbCdEfGhIjKlMnOpQrStUv/field/url[0]` | The first value of a field that has several |

**To move to another computer**, or if the file is lost, add a device to the application in Keeper, and log in with its token. **To take
access away**, remove the device in Keeper, and delete the file.

| Message | What to do |
| --- | --- |
| `credrun has no access yet` | `credrun provider login keeper` |
| `KSM_HOSTNAME is set in the environment` | Something else on this computer uses Keeper too. Unset the variable for credrun. `KSM_TOKEN` is the same, but only when you log in |
| `the login was not accepted` | The token has been used or has expired. Add a device in Keeper to get another |
| `the field has several values` | End the address with `[0]` for the first |
| A message that no record was found | Check that the record is in a folder that you shared with the application |

### 1Password

**1. Turn on the connection.** In the 1Password app, open **Settings > Developer** and turn on **Integrate with other apps**. To approve with
Touch ID, turn it on in **Settings > Security**. The app has to be installed on this computer.

**2. Tell credrun** the name of your account, which is at the top left of the app:

```bash
credrun provider configure 1password --set "account=My Family"
```

```bash
credrun secret add 1password-database --provider 1password --ref "op://Private/Database/password"
```

To get an address, open the item in the app, click the arrow next to the field and choose **Copy Secret Reference**.

**3. Approve.** 1Password asks each time credrun runs, once for each account that the program needs. If you have several accounts, add
a provider for each.

| Address | What it is |
| --- | --- |
| `op://Private/Database/password` | A vault, an item and a field |
| `op://Private/Database/Admin/password` | A field in a section |

Names can have letters, digits, spaces, `-`, `_` and `.`. For any others, use the ID instead. One-time passwords are not supported.

| Message | What to do |
| --- | --- |
| `the 1Password app is not installed` | Install it. On a Mac it has to be in `/Applications` |
| `cannot be sure that this is from 1Password` | credrun checks who signed the app. Install it again from 1Password's own website |
| `1Password did not answer in time` | Unlock the app, and approve within two minutes. Check step 1 |

### Vault and OpenBao

HashiCorp Vault and OpenBao work in the same way. For OpenBao, write `bao` instead of `vault` in the commands.

**1. Store a secret** in the KV engine. This reads the value from the keyboard, so that it does not stay in your shell's history. End
it with Ctrl-D, twice, without a new line:

```bash
vault kv put kv/myapp/database password=-
```

**2. Get access.** This policy allows only reading, and only below `myapp`. The part `data/` is there for version 2 of the engine, and
not for version 1:

```text
path "kv/data/myapp/*" {
  capabilities = ["read"]
}
```

For `credrun import`, use `["create", "read"]`.

**3. Log in**, in the way that your organization uses:

```bash
vault login
```

credrun reads the token that this keeps in `~/.vault-token`. The variables `VAULT_TOKEN` and `BAO_TOKEN` replace it.

**4. Tell credrun** the address of the server:

```bash
credrun provider configure vault --set address=https://vault.example.com:8200
```

```bash
credrun secret add vault-database --provider vault --ref "kv/myapp/database#password"
```

| Address | What it is |
| --- | --- |
| `kv/myapp/database#password` | The mount, the path, and the field, which it always needs |

Write the path as `vault kv get` does, without the `data/` of version 2. credrun finds out which version it is. It reads only the KV
engine, and always the newest value.

| Setting | When you need it |
| --- | --- |
| `address` | Always. It has to start with `https://`, unless the server is on this computer. credrun does not use `VAULT_ADDR` |
| `namespace` | If your organization uses namespaces |

| Message | What to do |
| --- | --- |
| `you are not logged in` | `vault login` |
| `the login does not allow this, or has expired` | Log in again. If that does not help, you need the policy in step 2, or the mount's name is wrong |
| `there is no such secret` | Check the path with `vault kv get` |
| `credrun reads only the KV secrets engine` | The mount has another engine, such as `database` or `ssh` |

## Commands

`credrun NAME [ARGUMENTS]` runs a program. These are the other commands. Each has a page of its own in
[docs/commands.md](docs/commands.md), with its options, its details and examples. `credrun help COMMAND` has a short form.

| Command | What it does |
| --- | --- |
| [`credrun init`](docs/commands.md#credrun-init) | Create the configuration file, with every password manager turned off |
| [`credrun provider ls`](docs/commands.md#credrun-provider-ls) | List the password managers, and which are enabled |
| [`credrun provider configure NAME`](docs/commands.md#credrun-provider-configure) | Set one up, and enable it |
| [`credrun provider enable NAME`](docs/commands.md#credrun-provider-enable) | Turn one on, with the settings that it has |
| [`credrun provider disable NAME`](docs/commands.md#credrun-provider-disable) | Turn one off, and keep its settings |
| [`credrun provider default NAME`](docs/commands.md#credrun-provider-default) | Choose the provider of secrets that do not name one |
| [`credrun provider login NAME`](docs/commands.md#credrun-provider-login) | Give credrun access. Only [Keeper](#keeper) needs it |
| [`credrun provider types`](docs/commands.md#credrun-provider-types) | List the settings of each type, and the form of an address |
| [`credrun secret add NAME`](docs/commands.md#credrun-secret-add) | Name a secret, and say where it is kept |
| [`credrun add NAME`](docs/commands.md#credrun-add) | Give a program secrets, and values that are not secret |
| [`credrun container add NAME`](docs/commands.md#credrun-container-add) | Give a [Docker container](#docker) secrets |
| [`credrun run PROGRAM`](docs/commands.md#credrun-run) | Run a program whose name is also a credrun command |
| [`credrun ls`](docs/commands.md#credrun-ls) | List the programs and containers, and the secrets they use |
| [`credrun show NAME`](docs/commands.md#credrun-show) | Show what a program or container is given, without secret values |
| [`credrun check [NAME...]`](docs/commands.md#credrun-check) | Check that secrets can be read, without showing them |
| [`credrun where TEXT`](docs/commands.md#credrun-where) | List what uses a secret, before you replace it |
| [`credrun edit`](docs/commands.md#credrun-edit) | Open the configuration in your editor, then check it for mistakes |
| [`credrun import FILE`](docs/commands.md#credrun-import) | [Store the values of a `.env` file](#moving-a-env-file) as a new item |
| [`credrun trust`](docs/commands.md#credrun-trust) | Approve a [project file](#project-files) |
| [`credrun aliases SHELL`](docs/commands.md#credrun-aliases) | Print aliases for your programs |
| [`credrun completion SHELL`](docs/commands.md#credrun-completion) | Print or install completion for the Tab key |
| [`credrun version`](docs/commands.md#credrun-version) | Print the version, commit and checksum of this copy |
| [`credrun verify`](docs/commands.md#credrun-verify) | Compare this copy with its [release](#checking-a-release) |
| [`credrun help [COMMAND]`](docs/commands.md#credrun-help) | Describe a command, or list them all |

Put these options before the program's name. Everything after it goes to the program:

| Option | Meaning |
| --- | --- |
| `--env NAME` | The environment to use, for secrets that have several |
| `--profile NAME` | Use the settings of another program, as in `credrun --profile terraform ./deploy.sh`, or choose between containers |
| `--config FILE` | Use another configuration file |

Commands print nothing when they succeed, unless you asked to see something. Problems go to standard error.

credrun exits with the program's exit code. Its own errors give 1, and mistakes on its command line give 2. Ctrl-C stops it at any
time, even if a password manager does not respond, and gives 130.

## A complete example

You can follow this on a Mac or Linux computer with Docker, without an account. It uses a practice OpenBao server, which keeps
everything in memory. With another password manager, only steps 1 and 2, and the addresses, are different.

**1. Start the practice server**, and put a secret in it:

```bash
docker run -d --rm --name practice -p 127.0.0.1:8200:8200 -e BAO_DEV_ROOT_TOKEN_ID=practice openbao/openbao:2.7.4
```

```bash
docker exec -e BAO_ADDR=http://127.0.0.1:8200 -e BAO_TOKEN=practice practice bao kv put secret/demo token=open-sesame password=swordfish
```

**2. Tell credrun about it.** `BAO_TOKEN` is the login:

```bash
export BAO_TOKEN=practice
```

```bash
credrun init
```

```bash
credrun provider configure vault --set address=http://127.0.0.1:8200 --default
```

**3. Name the secrets:**

```bash
credrun secret add demo-token --ref "secret/demo#token"
```

```bash
credrun secret add demo-password --ref "secret/demo#password"
```

**4. Say what a program needs.** `printenv` prints one of its variables, so it shows what credrun does:

```bash
credrun add printenv --secret DEMO_TOKEN=demo-token --var DEMO_REGION=eu-west-2
```

The configuration file now has this, besides its comments and the providers that are off:

```yaml
providers:
  vault:
    enabled: true
    address: http://127.0.0.1:8200
    namespace:
default_provider: vault
secrets:
  demo-password:
    ref: secret/demo#password
  demo-token:
    ref: secret/demo#token
programs:
  printenv:
    secrets:
      DEMO_TOKEN: demo-token
    env:
      DEMO_REGION: eu-west-2
```

**5. Look at it.** Neither of these reads a secret:

```console
$ credrun show printenv
NAME         KIND    VALUE        KEPT IN
DEMO_REGION  value   "eu-west-2"  
DEMO_TOKEN   secret  demo-token   vault: secret/demo#token
```

```console
$ credrun where demo
NAME      SECRET      KEPT IN
printenv  demo-token  vault: secret/demo#token
```

**6. Check that the secret can be read**, and run the program:

```console
$ credrun check -v
ok      vault: secret/demo#token
```

```console
$ credrun printenv DEMO_TOKEN
open-sesame
```

The [Docker](#docker) and [Go](#use-in-a-go-program) examples continue from here. At the end, stop the server:

```bash
docker stop practice
```

## Configuration

The file is `~/.config/credrun/config.yaml`, or `$XDG_CONFIG_HOME/credrun/config.yaml`. credrun
refuses to use it, or your templates, if their permissions or owner let other users change them. Only on
Windows does it look at access control lists.

### Several setups for one program

A name does not have to be that of a program. `run` says which one to start, so you can set up the same tool as often
as you need:

```bash
credrun add tf-dev --run terraform --secret TF_VAR_database_password=vault-database --var TF_WORKSPACE=dev
```

```bash
credrun add tf-prod --run terraform --secret TF_VAR_database_password=aws-database --var TF_WORKSPACE=prod
```

Now `credrun tf-dev plan` and `credrun tf-prod plan` both run `terraform plan`, each with its own secrets, and
`credrun terraform` does not run at all, because nothing has that name. `run` can include the first arguments, as in
`--run "kubectl --context staging"`.

### Several environments for one secret

If the same secret has a different value in each environment, give it several addresses instead. `credrun edit` opens the
file to do that:

```yaml
providers:
  team:
    type: vault
    address: https://vault.example.com:8200
default_provider: team

secrets:
  api-key:
    environments:
      dev:
        ref: kv/dev/myapp#api-key
      prod:
        ref: kv/prod/myapp#api-key

programs:
  ./deploy.sh:
    secrets:
      API_KEY: api-key
```

`credrun --env prod ./deploy.sh` uses the address for `prod`. If you do not choose, credrun stops and lists them.

### Values that are not secret

`env`, or `--var` on the command line, sets a variable that is not secret, such as a region. Only that program gets it,
so it does not need to be in `~/.zshrc`, where every program can read it. Never put a secret there, because the
configuration file is ordinary text. `credrun add` refuses `--var` for a name like a secret, such as `MY_TOKEN`,
unless you use `--plain`.

### Programs that need a file

Some programs read secrets only from a file. Write a template, in Go's
[template language](https://pkg.go.dev/text/template) with one extra function, `secret`. The secret's
name has to be written out, not worked out by the template:

```ini
# ~/.config/credrun/app.ini.tmpl
password = {{ secret "database" }}
```

Then name the variable that tells the program where the file is:

```yaml
programs:
  app:
    files:
      APP_CONFIG:
        template: app.ini.tmpl
```

credrun writes the finished file to a private temporary directory, sets `APP_CONFIG` to its path,
and deletes it when the program ends. A template's path is relative to the configuration file.

### Moving a .env file

```text
credrun import --provider NAME --item ITEM --name myapp --program myapp .env
```

This stores every value of the file as a field of a new item, and adds the secrets and the program to your
configuration. The secrets' names begin with `--name`, such as `myapp-api-key` for `API_KEY`.

It works with Vault and OpenBao, where `ITEM` is a mount and a path, such as `kv/myapp`, and with 1Password, where
it is a vault and a title, such as `Private/MyApp`. Without `--provider`, it uses the default. `--program` is
optional.

It never replaces an item in Vault or OpenBao. It does not delete the file: check the result first, then delete it.
Replace any secret that has been on disk, because copies can remain in backups.

### Every setting

[docs/configuration.md](docs/configuration.md) describes every section and setting, with a complete file, the names that you can use, and what to do
about mistakes.

## Docker

`docker` runs many different things, so credrun does not give secrets to `docker` itself. It gives them to particular
containers: those made from an image, or by the Compose file in a directory. Any other `docker` command runs as if credrun
were not there, and reads no secrets.

A container finds each secret in a file in `/run/secrets`. credrun does not put them in the container's variables,
because `docker inspect` shows those. Many public images accept the path of such a file in a variable whose name ends in
`_FILE`.

These examples continue from the [complete example](#a-complete-example).

### One container

Say which image gets which secrets. `--var` sets a variable that is not secret, here the path of the file:

```bash
credrun container add demo-db --image postgres --secret password=demo-password --var POSTGRES_PASSWORD_FILE=/run/secrets/password
```

Now use `docker run` as usual, with any of its options:

```bash
credrun docker run -d --rm --name demo-db postgres:17-alpine
```

Connect with the password, to see that it works. The container has the secret, so this does not need credrun:

```bash
docker exec demo-db sh -c 'sleep 5; PGPASSWORD=$(cat /run/secrets/password) psql -h "$(hostname)" -U postgres -c "select 1"'
```

Stop the container. With `--rm`, that also deletes it, and its copy of the secret:

```bash
docker stop demo-db
```

credrun does this in the way that `docker run` does: it makes the container, copies the secrets into it through a pipe, and
turns into `docker start`. It does not support `--sig-proxy` and `--detach-keys`, or `--read-only`, because Docker cannot copy a
file into such a container.

If two entries are for the same image, choose one: `credrun --profile demo-db docker run postgres`.

### Your own Dockerfile

An image that you build yourself works in the same way. In a new directory, write a `Dockerfile`. This one prints how long the
password is, and does not run as root:

```dockerfile
FROM alpine:3.20
USER nobody
CMD ["sh", "-c", "wc -c < /run/secrets/password"]
```

```bash
docker build --tag demo-app .
```

The secret is not in the image. Say what containers made from it get, and run one:

```bash
credrun container add demo-app --image demo-app --secret password=demo-password
```

```console
$ credrun docker run --rm demo-app
9
```

If a step of the build itself needs a secret, such as a token to download packages, that is in
[Things to know](#things-to-know).

### Compose

In a new directory, write a `compose.yaml`. The first `secrets` gives the container the secret, and the last says which
variable Compose takes it from:

```yaml
# compose.yaml
services:
  db:
    image: postgres:17-alpine
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/db_password
    secrets:
      - db_password

secrets:
  db_password:
    environment: DB_PASSWORD
```

Tell credrun which secret that is, for the Compose file in this directory. It finds the variable's name itself:

```bash
credrun container add demo-compose --compose "$PWD" --secret db_password=demo-password
```

Start it:

```bash
credrun docker compose up -d --wait
```

```bash
docker compose exec db sh -c 'sleep 5; PGPASSWORD=$(cat /run/secrets/db_password) psql -h db -U postgres -c "select 1"'
```

Stop it, and delete the container with its copy of the secret:

```bash
docker compose down
```

credrun recognizes the directory, and not the project's name. Another project cannot get your secret by using the same
name.

To share this with others, put it in a [project file](#project-files) next to `compose.yaml`. Each person says for
themselves where `myapp-database` is kept:

```yaml
# .credrun.yaml
containers:
  myapp:
    compose: .
    secrets:
      db_password: myapp-database
```

### Things to know

- The container keeps the secret when it restarts. Docker stores it on disk with the container, until you remove the
  container.
- If a secret changes, make the container again. For Compose, that is `credrun docker compose up -d --force-recreate`,
  because it does not notice the change.
- Compose gets a secret in its environment, and only for `up`, `run`, `create` and `watch`.
- An approved image name is all that `docker run` needs. Give secrets only to images that you trust.
- To give `docker` itself a secret, set it up as a program with another name. For one step of a build, that is
  `credrun add build-app --run "docker build" --secret API_TOKEN=NAME`, and then
  `credrun build-app --secret id=token,env=API_TOKEN .`

## Use in a Go program

A program that you are developing can read its own secrets, without being started by the `credrun`
command. It uses the same configuration file. Add the package:

```bash
go get github.com/nehemming/credrun
```

Set up what your program needs, under a name of your choice. This continues from the
[complete example](#a-complete-example):

```bash
credrun add myservice --secret DATABASE_PASSWORD=demo-password --var REGION=eu-west-2
```

Then read it when the program starts. This is a complete program:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/nehemming/credrun"
)

func main() {
	credrun.Init() // has to come first

	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := credrun.Open(credrun.Options{})
	if err != nil {
		return err
	}

	secrets, err := client.Read(ctx, "myservice") // this contacts the password manager
	if err != nil {
		return err
	}

	region, err := secrets.Get(ctx, "REGION")
	if err != nil {
		return err
	}

	password, err := secrets.Get(ctx, "DATABASE_PASSWORD")
	if err != nil {
		return err
	}

	fmt.Println("region:", region.Reveal())
	fmt.Println("password:", password) // prints [secret]

	return connect(password.Reveal())
}

func connect(password string) error {
	// Use the value here.
	return nil
}
```

Run it as usual, without `credrun`:

```bash
go run .
```

The [package documentation](https://pkg.go.dev/github.com/nehemming/credrun) describes every type and function, as `go doc
github.com/nehemming/credrun` does. In short:

| Call | What it does |
| --- | --- |
| `Init()` | Lets credrun read secrets in a second, short-lived copy of the program, for a password manager that needs that. In that copy it never returns |
| `Open(options)` | Reads the configuration file |
| `client.Read(ctx, name)` | Reads everything that a program is given. You may have to approve every time it is called, so call it once and keep the result |
| `secrets.Get(ctx, name)` | Returns one value. `database-password` also finds `DATABASE_PASSWORD`. For a [template](#programs-that-need-a-file) it returns the text, and writes no file |
| `client.Program(name)` | Lists the variables that a program is given, without reading them |
| `client.Check(ctx, names...)` | Finds out whether secrets can be read, like `credrun check` |
| `Adapt(...)` | Fits another package's interface, as below |

A `Secret` prints as `[secret]`, even inside another value, so it does not end up in logs by accident.
`Reveal` returns it as a string, and `GetBytes` as bytes.

| Option | Meaning |
| --- | --- |
| `Config` | Use another configuration file, like `--config` |
| `Environment` | The environment to use, like `--env` |
| `Project` | Also use the [project file](#project-files) for the current directory. The command always does. You still have to approve it with `credrun trust` |

Test for these errors with `errors.Is`:

| Error | Meaning |
| --- | --- |
| `ErrNotReady` | `main` did not call `Init`, and the password manager needs it |
| `ErrNoProgram` | The configuration does not have a program with that name |
| `ErrUntrusted` | You have not approved the project file |
| `ErrProvider` | The configuration names a provider that is missing or not supported |
| `ErrNotFound` | The program is not given a variable with that name |

### As another package's provider

Many packages define an interface such as `Get(ctx, name) (Secret, error)`, with their own `Secret`
type. `Adapt` makes credrun fit, and neither package has to import the other. Say how to convert a
value, and which error means that there is none:

```go
values, err := client.Read(ctx, "myservice")
// ...
provider := credrun.Adapt(values, func(s credrun.Secret) secrets.Secret { return s }, secrets.ErrNotFound)
```

### What differs from the command

- Your program holds the secrets for as long as it keeps them, and Go cannot wipe them from memory. For every password
  manager except 1Password, it also holds the login.
- credrun does not check your program, or stop other code from being loaded into it.
- For 1Password on macOS and Linux, build with cgo. Without it, the program compiles, but can use only the other
  password managers. On macOS, a program with the hardened runtime also needs the entitlement
  `com.apple.security.cs.disable-library-validation`.
- Tests that call `Read` need `credrun.Init()` in `TestMain`, and may ask for approval. It is simpler
  to give your code an interface, and test it with values of your own.
- It is for development on your own computer, not for servers.

## Project files

A repository can hold a `.credrun.yaml` that says which secrets its programs need, by name:

```yaml
programs:
  terraform:
    secrets:
      TF_VAR_database_password: myapp-database
```

`credrun init --project` creates one to start from. It is safe to commit. It can have `programs`,
`shared` and `containers` sections, but no `providers` or `secrets`: each person's own configuration says where
`myapp-database` is kept. Its templates have to be inside the project.

credrun uses the nearest project file in the current directory or above it. For the programs it
lists, it replaces your own settings.

You have to approve a project file before credrun uses it, because it could ask for any secret you
have named:

```bash
credrun trust
```

This shows everything the file asks for, with the text of its templates, and marks variables that
commonly make a program run code. Approve only a project you trust: its settings can run its own code
with your secrets, or send them somewhere. Approval covers the exact content of the file and its
templates, so credrun asks again if either changes. It does not cover the programs: if the project lists its own
script, a later change to that script does not need approval. `credrun trust --revoke` withdraws it.

## Security

What credrun does:

- It passes secrets only in a program's environment, in files in a container, or in private files when you ask for
  those. It never puts them in command arguments, messages or logs.
- It does not store or cache secrets. It keeps a login of its own only for Keeper.
- It reaches password managers only with code that is compiled in. For Keeper and 1Password, that is their official SDK. For the
  others, it is their documented web API. It never gets a secret or a login from a command found in your `PATH`.
- It gets little code from others, because each piece is one more to trust: a program has 15 modules, and 10 of them are for
  1Password's SDK. `make deps-check` fails if there is a new one.
- It sends a login only over an encrypted connection, except to a Vault or OpenBao server on this computer. It sends the logins of
  AWS, Azure and Google Cloud only to addresses that belong to them, whatever a file says. It does not follow a server that sends
  it to another address.
- It holds secrets only for the moment between reading them and starting your program. Then credrun turns into your
  program, which discards everything credrun had in memory. If a program needs files, another credrun process waits to
  delete them, and that one never has the secrets.
  Windows cannot turn one process into another, so there credrun holds the secrets until your program
  ends.
- It gives secrets only to a program you name as it is configured. `credrun ./gh` does not get the
  secrets of `gh`.
- `make` and the releases build the macOS program with the hardened runtime, so variables such as `DYLD_INSERT_LIBRARIES`
  cannot load other code into it. A copy built in another way lacks this. One side effect
  is that macOS removes `DYLD_` variables before your program starts.
- It stops waiting if a password manager does not answer within two minutes.

1Password needs more care, because its SDK loads a library from the 1Password app, and because an approval lets a process read the
whole account:

- credrun reads the secrets in a helper process, which ends as soon as it has answered, before your program starts. If you stop
  credrun, or it is killed, the helper ends too. `credrun check` never takes secrets out of the helper.
- It first checks where the library came from, and stops if it is not sure:
  - On macOS it needs a valid Apple Developer ID signature from 1Password. The app has to be in
    `/Applications`.
  - On Windows it needs a valid signature with the identity that Microsoft gave to 1Password.
  - On Linux the library is not signed, so only root may be able to change it or the directories it
    is in. That is how packages install it.

What it cannot do:

- Go cannot reliably wipe a secret from memory. That is why credrun ends each process that has held
  one, instead of claiming to clear it.
- The program, and every program it starts, can read the secrets it is given. Other programs
  running as you may be able to as well. Give tokens as few permissions as you can.
- Logins that other tools keep, such as `~/.vault-token`, are files that every program you run can read. Use logins that
  expire soon.
- To sign in to Azure, it opens your browser with the system's own program, in `/usr/bin`. It cannot check which browser that is.
- On Linux, `LD_PRELOAD` can load other code into credrun. The 1Password helper removes it, but cannot protect the
  process that starts it.
- credrun does not hide secrets that the program itself prints.
- If credrun is killed with `kill -9`, crashes, or the machine loses power, files made from templates stay
  in the temporary directory, in a folder whose name starts with `credrun-`.
- It finds the program you name in your `PATH`, as a shell does, and does not check who made it. That includes `docker`.
- It cannot protect you from harmful software that already runs as you, which could replace credrun.

## Development

```bash
make check
```

This runs everything that CI runs. See [CONTRIBUTING.md](CONTRIBUTING.md), which also explains how
to add a password manager. To report a security problem, see [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
