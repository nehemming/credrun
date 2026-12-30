# Configuration

This describes every setting in credrun's configuration file, and in a project file. [Common tasks](common-tasks.md) shows how to use them, and [Commands](commands.md) describes the commands that change the file.

Contents: [The file](#the-file) · [A complete file](#a-complete-file) · [`providers`](#providers) · [`default_provider`](#default_provider) · [`secrets`](#secrets) · [`programs`](#programs) · [`shared`](#shared) · [`containers`](#containers) · [Project files](#project-files) · [Names](#names) · [Mistakes](#mistakes)

## The file

The file is `~/.config/credrun/config.yaml`, or `$XDG_CONFIG_HOME/credrun/config.yaml`. The option `--config` uses another one, and so does the variable `CREDRUN_CONFIG`, for a build server where the file is not in anybody's home directory. [`credrun config location`](commands.md#credrun-config-location) prints which one it is. [`credrun init`](commands.md#credrun-init) creates it. You can change it with credrun's commands, or by hand with [`credrun edit`](commands.md#credrun-edit), which checks it for mistakes.

It says where secrets are kept, and **never holds one**. It is ordinary text, so do not put a secret in it.

- It is [YAML](https://yaml.org), with one document. The sections can be in any order, and all of them are optional.
- credrun stops at a setting that it does not know, so that it finds a misspelled one.
- credrun refuses the file, or a template, if its owner or permissions let another user change it. On Windows it does not look at access control lists.
- The commands that change the file need each entry on lines of its own. They refuse to change a section that is written on one line, such as `secrets: {github: {ref: x}}`.

These are the sections:

| Section | What it says |
| --- | --- |
| [`providers`](#providers) | Which password managers you use |
| [`default_provider`](#default_provider) | Which one has the secrets that do not say |
| [`secrets`](#secrets) | Where each secret is kept, under a name of your choice |
| [`programs`](#programs) | What each program is given |
| [`shared`](#shared) | Settings that several programs have in common |
| [`containers`](#containers) | What each Docker container is given |

`programs` and `containers` use the names in `secrets`, and `secrets` uses the names in `providers`. So if a secret moves, you change one line.

## A complete file

This uses every setting:

```yaml
providers:
  team:
    type: vault
    enabled: true
    address: https://vault.example.com:8200
    namespace: engineering
  production:
    type: aws
    region: eu-west-2
    profile: prod
  azure:
    vault: my-vault
    tenant: example.com
    client_id: 00000000-0000-0000-0000-000000000000
  google:
    project: my-project
  1password:
    account: My Family
  keeper:
    enabled: false

default_provider: team

secrets:
  github:
    ref: kv/github#token
  database:
    environments:
      dev:
        ref: kv/dev/database#password
      prod:
        provider: production
        ref: myapp/database#password
  signing-key:
    provider: production
    ref: myapp/signing-key

shared:
  common:
    secrets:
      GITHUB_TOKEN: github
    env:
      REGION: eu-west-2

programs:
  gh:
    include: [common]
  app:
    run: [./app, --verbose]
    include: [common]
    secrets:
      DATABASE_PASSWORD: database
    env:
      LOG_LEVEL: debug
      PORT: "8080"
    files:
      APP_CONFIG:
        template: app.ini.tmpl

containers:
  database:
    image: postgres
    secrets:
      password: database
    env:
      POSTGRES_PASSWORD_FILE: /run/secrets/password
  shop:
    compose: ~/src/shop
    secrets:
      signing_key: signing-key
```

## `providers`

Each entry is an account with a password manager. Its name is the type, such as `vault`, or one of your choice with a `type`. So you can have several of the same type. [`credrun provider configure`](commands.md#credrun-provider-configure) adds an entry or changes it.

```yaml
# Two accounts of the same type
providers:
  vault:
    address: https://vault.example.com:8200
  vault-staging:
    type: vault
    address: https://vault.staging.example.com:8200
```

| Setting | Needed | Meaning |
| --- | --- | --- |
| `type` | Only if the name is not the type | `1password`, `aws`, `azure`, `google`, `keeper` or `vault` |
| `enabled` | No. `true` if it is not there | `false` turns the provider off. credrun does not connect to it, and its other settings can be empty |

The other settings depend on the type. None of them is secret:

| Type | Setting | Needed | Meaning |
| --- | --- | --- | --- |
| [`1password`](providers/1password.md) | `account` | Yes | The account's name, at the top left of the app |
| [`aws`](providers/aws.md) | `region` | No | The region, if the profile does not say |
| | `profile` | No | The profile in your AWS configuration, if it is not the usual one |
| [`azure`](providers/azure.md) | `vault` | Yes | The vault's name, or its whole address |
| | `tenant` | No | The tenant to sign in to, by its ID or domain |
| | `client_id` | No | Your organization's own app registration |
| [`google`](providers/google.md) | `project` | Yes | The ID of the project |
| [`keeper`](providers/keeper.md) | | | It has no settings. Use [`credrun provider login`](commands.md#credrun-provider-login) |
| [`vault`](providers/vault.md) | `address` | Yes | The server's address. It starts with `https://`, unless the server is on this computer |
| | `namespace` | No | The namespace, if your organization uses them |

## `default_provider`

The name of the provider for each secret that does not name one. It has to be in `providers`. It can be empty if every secret has a `provider`. The first provider that you configure becomes the default, and [`credrun provider default`](commands.md#credrun-provider-default) changes it.

## `secrets`

Each entry is one secret, under a name of your choice. [`credrun secret add`](commands.md#credrun-secret-add) adds one.

| Setting | Needed | Meaning |
| --- | --- | --- |
| `ref` | Yes, unless there are `environments` | The address of the secret with its provider |
| `provider` | Only without a `default_provider` | The name of the provider that has it |
| `environments` | No | Different addresses, each under the name to use with `--env`. Use this or `ref`, not both |
| `environments.NAME.ref` | Yes | The address in that environment |
| `environments.NAME.provider` | No | A provider for that environment only |

The form of an address depends on the password manager:

| Type | `ref` |
| --- | --- |
| `1password` | `op://VAULT/ITEM/FIELD`, or `op://VAULT/ITEM/SECTION/FIELD` |
| `aws` | `NAME`, or `NAME#FIELD` for a field of a JSON secret. `NAME` can be an ARN |
| `azure`, `google` | `NAME`, `NAME/VERSION`, or either with `#FIELD` |
| `keeper` | `RECORD/field/NAME`, or `RECORD/custom_field/NAME` |
| `vault` | `MOUNT/PATH#FIELD` |

If an address has ` #` in it, with a space before, put quotes around it. YAML reads the rest of the line as a comment.

### Environments

Use `environments` if the same secret has a different value in, for example, development and production:

```yaml
# One secret in two environments
providers:
  vault:
    address: https://vault.example.com:8200
default_provider: vault
secrets:
  api-key:
    environments:
      dev:
        ref: kv/dev/myapp#api-key
      prod:
        ref: kv/prod/myapp#api-key
```

`credrun --env prod PROGRAM` uses the address for `prod`. If you do not choose, credrun stops and lists them. It never guesses. `--env` has no effect on secrets that have only a `ref`.

## `programs`

Each entry says what one program is given. The name is what you type after `credrun`. It has to match exactly, so `./deploy.sh` and `deploy.sh` are different entries. [`credrun add`](commands.md#credrun-add) adds an entry, or adds variables to one.

```yaml
# Two setups for one program
programs:
  tf-dev:
    run: terraform
    secrets:
      TF_VAR_password: dev-database
    env:
      TF_WORKSPACE: dev
  tf-staging:
    run: [terraform, -chdir=staging]
    secrets:
      TF_VAR_password: staging-database
```

| Setting | Needed | Meaning |
| --- | --- | --- |
| `run` | No | The program to start, or a list of the program and its first arguments. Without it, that is the name |
| `secrets` | No | Variables that hold a secret, as `VARIABLE: secret-name` |
| `env` | No | Variables that are not secret, as `VARIABLE: value` |
| `files` | No | Variables that hold the path of a [file with secrets](#files) |
| `files.VARIABLE.template` | Yes | The template for that file |
| `include` | No | A list of names from [`shared`](#shared) |

- A variable can be in only one of `secrets`, `env` and `files`.
- A value in `env` is used as it is written. credrun does not replace `$NAME` or `~` in it.
- Put quotes around a value that YAML could read as something else: one with `: ` or ` #` in it, or that starts with `*`, `&`, `{` or `[`.
- `run` is not a shell command, so it cannot have pipes or variables. For those, use a script.
- The program also gets your own environment. If a variable is in both, the one from here wins.

### Files

For a program that reads its secrets from a file, write a template in Go's [template language](https://pkg.go.dev/text/template), with one extra function, `secret`:

```ini
password = {{ secret "database" }}
```

```yaml
# A program that reads a file
programs:
  app:
    files:
      APP_CONFIG:
        template: app.ini.tmpl
```

credrun writes the finished text to a file that only you can read, in a new temporary directory. It sets `APP_CONFIG` to the path of that file, and deletes the file when the program ends.

- The template's path is relative to the directory of the configuration file.
- The finished file has the template's name, without `.tmpl`.
- The name of each secret has to be written out in quotes, not worked out by the template. The template has no other data.
- A template that several programs need can be in a [`shared`](#shared) block.

## `shared`

Each entry is a block of settings that several programs can `include`. It can have `secrets`, `env` and `files`, as a program does, but not `run` or `include`.

```yaml
# Settings for two programs
shared:
  aws:
    secrets:
      AWS_ACCESS_KEY_ID: aws-key-id
      AWS_SECRET_ACCESS_KEY: aws-key
    env:
      AWS_REGION: eu-west-2
programs:
  terraform:
    include: [aws]
  aws:
    include: [aws]
    env:
      AWS_REGION: us-east-1
```

If a variable is in several places, the program's own setting wins. After that, a later block in `include` wins over an earlier one. Here, `aws` gets `us-east-1`.

## `containers`

Each entry says what one Docker container is given, under a name of your choice. [`credrun container add`](commands.md#credrun-container-add) adds one, and [Docker](docker.md) has complete examples.

```yaml
# One container from an image, and one from a Compose file
containers:
  db:
    image: postgres:17
    secrets:
      password: database
    env:
      POSTGRES_PASSWORD_FILE: /run/secrets/password
  shop:
    compose: shop
    secrets:
      db_password: database
```

| Setting | Needed | Meaning |
| --- | --- | --- |
| `image` | This or `compose` | The image that `docker run` uses. `postgres` is for every tag, and `postgres:17` only for that one |
| `compose` | This or `image` | The directory of a Compose file. It can start with `~/`, or be relative to the directory of the configuration file |
| `secrets` | No | Files in `/run/secrets`, as `file: secret-name`. For Compose, `file` is the name of a secret in the Compose file, and that has to have an `environment` |
| `env` | No | Variables that are not secret. Only with `image`, because a Compose file has its own |

If several entries are for the same image or directory, choose one with `--profile NAME`. If none is, the container gets no secrets, and credrun says so.

## Project files

A project can have a file `.credrun.yaml`, which says what its programs need. It is safe to commit. credrun uses the nearest one, in the current directory or above it, once you have approved it with [`credrun trust`](commands.md#credrun-trust). [`credrun init --project`](commands.md#credrun-init) creates one.

```yaml
# .credrun.yaml
shared:
  common:
    env:
      REGION: eu-west-2
programs:
  terraform:
    include: [common]
    secrets:
      TF_VAR_database_password: myapp-database
containers:
  myapp:
    compose: .
    secrets:
      db_password: myapp-database
```

The settings mean the same as in your own file, with these differences:

- It can have only `programs`, `shared` and `containers`. It cannot say where a secret is kept: each person's own file does, under the same name, here `myapp-database`.
- The paths of templates and Compose files have to be inside the project.
- Its programs and containers replace your own of the same name. They do not add to them.
- The file and each of its templates can be up to 1 MiB.

## Names

| Name of | What it can have |
| --- | --- |
| A provider, secret, container or environment | Letters, digits, `-` and `_` |
| A program | Up to 100 characters. No spaces, and no `-` at the start |
| A variable | Letters, digits and `_`, and no digit at the start |
| A file in `/run/secrets` | Letters, digits, `.`, `_` and `-`, and no `.` or `-` at the start |

Capital and small letters are different.

## Mistakes

credrun reads the whole file each time, and stops at the first mistake, before it reads any secret. These are common ones:

| Message | What to do |
| --- | --- |
| `field ... not found` | The setting is misspelled, or in the wrong section |
| `needs a provider, because there is no default_provider` | Add `provider` to the secret, or choose a default |
| `is not in the providers section` | A secret or `default_provider` has the name of a provider that is not there |
| `is not in the secrets section` | A program or container uses a secret that has no entry in `secrets` |
| `is not enabled` | [`credrun provider configure NAME`](commands.md#credrun-provider-configure) |
| `needs --env, one of: ...` | The secret has several environments. Choose one |
| `use ref or environments, not both` | Remove one of them |
| `... is set more than once` | The variable is in two of `secrets`, `env` and `files` |
| `write run as a list` | `run: docker build` has to be `run: [docker, build]` |
| `other users can change this file` | `chmod go-w` the file |
