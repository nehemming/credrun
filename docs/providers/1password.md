# 1Password

credrun can read secrets from the 1Password app on your computer. You approve each time, in the way that you unlock the app.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [Approving](#approving) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- The 1Password app, installed on this computer, and signed in

## Set it up

### 1. Let other apps connect

In the 1Password app, open **Settings > Developer** and turn on **Integrate with other apps**. To approve with Touch ID on a Mac, turn it on in
**Settings > Security**.

### 2. Tell credrun

Give it the name of your account, which is at the top left of the app:

```bash
credrun provider configure 1password --set "account=My Family"
```

### 3. Copy the secret's address

In the app, open the item. Click the arrow next to the field, and choose **Copy Secret Reference**. Then give the secret a short name:

```bash
credrun secret add 1password-database --provider 1password --ref "op://Private/Database/password"
```

### 4. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=1password-database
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
| `op://Private/Database/password` | A vault, an item and a field |
| `op://Private/Database/Admin/password` | A field in a section |

Names can have letters, digits, spaces, `-`, `_` and `.`. For any others, use the ID instead. One-time passwords are not supported.

## Settings

| Setting | When you need it |
| --- | --- |
| `account` | Always. It is the name at the top left of the app |

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off.
You can write it yourself, too:

```yaml
providers:
  1password:
    enabled: true
    account: My Family

default_provider: 1password

secrets:
  1password-database:
    provider: 1password
    ref: op://Private/Database/password

programs:
  psql:
    secrets:
      PGPASSWORD: 1password-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## Approving

1Password asks each time that credrun runs, once for each account that the program needs. If you have several accounts,
[add a provider for each](../password-managers.md#use-two-accounts).

An approval lets credrun read your whole account for a moment. The [security guide](../security.md#1password) explains how it limits that.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `the 1Password app is not installed` | Install it. On a Mac it has to be in `/Applications` |
| `cannot be sure that this is from 1Password` | credrun checks who signed the app. Install it again from 1Password's own website |
| `1Password did not answer in time` | Unlock the app, and approve within two minutes. Check step 1 |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.
