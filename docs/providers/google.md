# Google Cloud Secret Manager

credrun can read secrets from Google Cloud Secret Manager. It uses the login that Google's own tool keeps.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [Which logins work](#which-logins-work) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- A project in Google Cloud
- [Google's command-line tool](https://cloud.google.com/sdk/docs/install), `gcloud`, to log in

## Set it up

### 1. Store a secret

In the [Google Cloud console](https://console.cloud.google.com/security/secret-manager), choose your project. If it
asks, enable the Secret Manager API. Then choose **Create secret**.

### 2. Allow yourself to read it

You need the role **Secret Manager Secret Accessor** (`roles/secretmanager.secretAccessor`). You can have it for one
secret, and not the whole project:

```text
gcloud secrets add-iam-policy-binding database-password --project my-project --member user:you@example.com --role roles/secretmanager.secretAccessor
```

### 3. Log in

```text
gcloud auth application-default login
```

This is a separate login from `gcloud auth login`, so you need it even if `gcloud` already works.

### 4. Tell credrun

Give it the ID of your project:

```bash
credrun provider configure google --set project=my-project
```

Then give the secret a short name:

```bash
credrun secret add google-database --provider google --ref "database-password"
```

### 5. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=google-database
```

```text
credrun check -v
```

```text
credrun psql
```

## Addresses

An address tells credrun where one secret is. You use it after `--ref`, or as `ref` in the settings file.

| Address | What it is |
| --- | --- |
| `database-password` | The latest version |
| `database-password/3` | Version 3 |
| `database#password` | One field, if the value is a JSON object |

## Settings

| Setting | When you need it |
| --- | --- |
| `project` | Always. It is the project's ID, and not its display name |

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off.
You can write it yourself, too:

```yaml
providers:
  google:
    enabled: true
    project: my-project

default_provider: google

secrets:
  google-database:
    provider: google
    ref: database-password

programs:
  psql:
    secrets:
      PGPASSWORD: google-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## Which logins work

**These work:** the login from step 3, and the key file of a service account. To use another file, set `GOOGLE_APPLICATION_CREDENTIALS` to its
path.

**These don't:** other kinds, such as workload identity, because those can get a login from another program or address.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `log in (if it has expired, ...)`, or `read login` | Do step 3 again |
| `Permission ... denied` | You need the role in step 2, in the right project |
| `... has not been used in project ... or it is disabled` | Enable the Secret Manager API, as in step 1 |
| A message about a quota project | `gcloud auth application-default set-quota-project my-project` |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.
