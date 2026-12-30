# Keeper

credrun can read secrets from Keeper, through a part of it called Keeper Secrets Manager. You give credrun access once, and after that it
works without asking.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [Where the key is kept](#where-the-key-is-kept) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- A Keeper plan that includes Keeper Secrets Manager
- Permission to use it. An administrator turns it on for your role, in the enforcement policies under **Privileged Access Manager**

## Set it up

### 1. Choose what credrun can see

Put the records that it needs in a shared folder. In the Keeper Vault, open **Secrets Manager** and choose **Create Application**. Choose
that folder, and let the application only view it. credrun can't see anything else in your vault.

### 2. Copy the one-time token

Keeper shows it once. It starts with your region, such as `US:` or `EU:`.

### 3. Tell credrun

```bash
credrun provider configure keeper
```

Then log in. This asks for the token, so that the token doesn't stay in your terminal's history:

```text
credrun provider login keeper
```

credrun exchanges the token for a key, and does not ask again.

### 4. Give the secret a short name

This one is the password in a record. The long part is the **Record UID**, which is in the record's details:

```bash
credrun secret add keeper-database --provider keeper --ref "AbCdEfGhIjKlMnOpQrStUv/field/password"
```

### 5. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=keeper-database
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
| `AbCdEfGhIjKlMnOpQrStUv/field/password` | A standard field of a record. The first part is the **Record UID**, from the record's details |
| `Database/field/password` | The same by the record's title, which has to be the only one |
| `AbCdEfGhIjKlMnOpQrStUv/custom_field/API Key` | A field that you added, by its label |
| `AbCdEfGhIjKlMnOpQrStUv/field/url[0]` | The first value of a field that has several |

## Settings

Keeper has no settings. Everything that credrun needs comes from the one-time token.

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off.
You can write it yourself, too:

```yaml
providers:
  keeper:
    enabled: true

default_provider: keeper

secrets:
  keeper-database:
    provider: keeper
    ref: AbCdEfGhIjKlMnOpQrStUv/field/password

programs:
  psql:
    secrets:
      PGPASSWORD: keeper-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## Where the key is kept

The key is in `~/.local/state/credrun/login-keeper.json`, which only you can read. Whoever has that file can read what you shared with the
application, so share only what credrun needs.

- **To use another computer**, or if the file is lost, add a device to the application in Keeper, and log in with its token.
- **To take access away**, remove the device in Keeper, and delete the file.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `credrun has no access yet` | `credrun provider login keeper` |
| `KSM_HOSTNAME is set in the environment` | Something else on this computer uses Keeper too. Unset the variable for credrun. `KSM_TOKEN` is the same, but only when you log in |
| `the login was not accepted` | The token has been used or has expired. Add a device in Keeper to get another |
| `the field has several values` | End the address with `[0]` for the first |
| A message that no record was found | Check that the record is in a folder that you shared with the application |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.
